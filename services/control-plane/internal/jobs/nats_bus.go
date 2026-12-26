package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// NATSJetStreamBus publishes and consumes job envelopes on the ECO_JOBS stream.
type NATSJetStreamBus struct {
	nc     *nats.Conn
	js     jetstream.JetStream
	stream jetstream.Stream
	dlq    jetstream.Stream

	dlqMu  sync.Mutex
	dlqLog []DeadLetter
}

// ConnectNATS connects to NATS and ensures the ECO_JOBS stream exists.
func ConnectNATS(ctx context.Context, url string) (*NATSJetStreamBus, error) {
	nc, err := nats.Connect(url, nats.Timeout(3*time.Second), nats.MaxReconnects(5))
	if err != nil {
		return nil, fmt.Errorf("connect nats: %w", err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("jetstream context: %w", err)
	}
	stream, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name: StreamName,
		// Explicit subjects (not "eco.jobs.>") keep the DLQ subject on its own stream.
		Subjects:   append([]string{}, Subjects...),
		Retention:  jetstream.WorkQueuePolicy,
		Storage:    jetstream.FileStorage,
		Duplicates: 2 * time.Minute,
		MaxAge:     24 * time.Hour,
	})
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("ensure stream %s: %w", StreamName, err)
	}
	dlq, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:      DLQStream,
		Subjects:  []string{SubjectDLQ},
		Retention: jetstream.LimitsPolicy,
		Storage:   jetstream.FileStorage,
		MaxAge:    7 * 24 * time.Hour,
	})
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("ensure stream %s: %w", DLQStream, err)
	}
	return &NATSJetStreamBus{nc: nc, js: js, stream: stream, dlq: dlq}, nil
}

// PublishDeadLetter publishes a failed job envelope to eco.dlq.jobs on ECO_JOBS_DLQ.
func (b *NATSJetStreamBus) PublishDeadLetter(ctx context.Context, dl DeadLetter) error {
	raw, err := json.Marshal(dl)
	if err != nil {
		return err
	}
	if _, err := b.js.Publish(ctx, SubjectDLQ, raw, jetstream.WithMsgID(fmt.Sprintf("dlq-%s", dl.Envelope.JobID))); err != nil {
		return err
	}
	b.dlqMu.Lock()
	b.dlqLog = append(b.dlqLog, dl)
	b.dlqMu.Unlock()
	return nil
}

// DeadLetters reads dead-lettered envelopes from the ECO_JOBS_DLQ stream.
func (b *NATSJetStreamBus) DeadLetters() []DeadLetter {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out := []DeadLetter{}
	if b.dlq == nil {
		return out
	}
	info, err := b.dlq.Info(ctx)
	if err != nil || info.State.Msgs == 0 {
		return out
	}
	for seq := info.State.FirstSeq; seq <= info.State.LastSeq; seq++ {
		msg, err := b.dlq.GetMsg(ctx, seq)
		if err != nil {
			continue
		}
		var dl DeadLetter
		if json.Unmarshal(msg.Data, &dl) == nil {
			out = append(out, dl)
		}
	}
	return out
}

// DLQStreamInfo returns dead-letter stream stats (used by integration tests).
func (b *NATSJetStreamBus) DLQStreamInfo(ctx context.Context) (name string, msgs uint64, err error) {
	info, err := b.dlq.Info(ctx)
	if err != nil {
		return "", 0, err
	}
	return info.Config.Name, info.State.Msgs, nil
}

func (b *NATSJetStreamBus) Name() string { return "nats-jetstream" }

// StreamInfo returns basic stream stats (used by integration tests).
func (b *NATSJetStreamBus) StreamInfo(ctx context.Context) (name string, msgs uint64, err error) {
	info, err := b.stream.Info(ctx)
	if err != nil {
		return "", 0, err
	}
	return info.Config.Name, info.State.Msgs, nil
}

func (b *NATSJetStreamBus) Publish(ctx context.Context, env Envelope) error {
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	msgID := env.JobID
	if env.Attempt > 0 {
		msgID = fmt.Sprintf("%s-a%d", env.JobID, env.Attempt)
	}
	_, err = b.js.Publish(ctx, env.Subject, raw, jetstream.WithMsgID(msgID))
	return err
}

type natsDelivery struct {
	env Envelope
	msg jetstream.Msg
}

func (d *natsDelivery) Envelope() Envelope { return d.env }
func (d *natsDelivery) Ack() error         { return d.msg.Ack() }
func (d *natsDelivery) Nak(delay time.Duration) error {
	return d.msg.NakWithDelay(delay)
}
func (d *natsDelivery) Term() error { return d.msg.Term() }

// InProgress resets the JetStream ack-wait timer while a long build is still executing.
func (d *natsDelivery) InProgress() error { return d.msg.InProgress() }

func (b *NATSJetStreamBus) Subscribe(ctx context.Context, subject string, handler Handler) error {
	durable := "eco_" + sanitizeDurable(subject)
	cons, err := b.stream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Durable:       durable,
		FilterSubject: subject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       60 * time.Second,
		MaxDeliver:    5,
	})
	if err != nil {
		return fmt.Errorf("create consumer %s: %w", durable, err)
	}
	_, err = cons.Consume(func(msg jetstream.Msg) {
		var env Envelope
		if err := json.Unmarshal(msg.Data(), &env); err != nil {
			_ = msg.Term()
			return
		}
		if md, err := msg.Metadata(); err == nil && md.NumDelivered > 0 {
			env.Attempt = int(md.NumDelivered) - 1
		}
		handler(ctx, &natsDelivery{env: env, msg: msg})
	})
	return err
}

func sanitizeDurable(s string) string {
	out := []rune{}
	for _, r := range s {
		if r == '.' || r == ' ' {
			out = append(out, '_')
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

func (b *NATSJetStreamBus) Close() error {
	if b.nc != nil {
		b.nc.Drain()
	}
	return nil
}

var _ = errors.New
