package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/config"
	"github.com/eco-upgradable/control-plane/internal/deployments"
	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/eco-upgradable/control-plane/internal/envvars"
	"github.com/eco-upgradable/control-plane/internal/jobs"
	"github.com/eco-upgradable/control-plane/internal/server"
	"github.com/eco-upgradable/control-plane/internal/store"
	"github.com/eco-upgradable/control-plane/internal/upgrades"
)

// TestBatch6JobDurabilityAndKeyRotationPersistInPostgres verifies migration 010 columns,
// dead-letter persistence through the JetStream worker, and key rotation persistence.
func TestBatch6JobDurabilityAndKeyRotationPersistInPostgres(t *testing.T) {
	requireIntegration(t)
	st, dsn := setupPostgres(t)
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	var cols int
	_ = conn.QueryRow(ctx, "SELECT count(*) FROM information_schema.columns WHERE table_name='jobs' AND column_name IN ('attempts','last_error','next_retry_at','dead_lettered_at','dlq_reason')").Scan(&cols)
	if cols != 5 {
		t.Fatalf("expected job durability columns, got %d", cols)
	}

	// Persist retry + dead-letter fields directly through the store.
	next := time.Now().UTC().Add(time.Second).Truncate(time.Microsecond)
	created, err := st.CreateJob(ctx, domain.Job{ProjectID: "prj_edge_01", Subject: jobs.SubjectDeployments, Type: "deployment.build", ResourceID: "dep_x", Status: "queued", MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	created.Status = "queued"
	created.Attempts = 2
	created.LastError = "simulated failure"
	created.NextRetryAt = &next
	if _, err := st.UpdateJob(ctx, created); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetJob(ctx, created.ID)
	if got.Attempts != 2 || got.LastError != "simulated failure" || got.NextRetryAt == nil {
		t.Fatalf("retry fields not persisted: %+v", got)
	}

	// Dead-letter through the real JetStream bus: unknown deployment resource is a permanent failure.
	bus, err := jobs.ConnectNATS(ctx, natsURL())
	if err != nil {
		t.Fatalf("connect nats: %v", err)
	}
	defer bus.Close()
	mgr := jobs.NewManager(bus, st, upgrades.NewEngine(st, time.Millisecond), time.Millisecond, logger)
	mgr.Deployer = deployments.NewDeployAdapter("stub", "", "")
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if err := mgr.Start(wctx); err != nil {
		t.Fatal(err)
	}
	jobID, _ := mgr.Enqueue(ctx, "prj_edge_01", jobs.SubjectDeployments, "deployment.build", "dep_missing_batch6", nil)
	deadline := time.Now().Add(10 * time.Second)
	var dj domain.Job
	for time.Now().Before(deadline) {
		dj, _ = st.GetJob(ctx, jobID)
		if dj.Status == jobs.StatusDead {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if dj.Status != jobs.StatusDead || dj.DeadLetteredAt == nil || dj.DLQReason == "" || dj.Attempts < 1 {
		t.Fatalf("job not dead-lettered in postgres: %+v", dj)
	}
	var status, reason string
	var dlAt *time.Time
	if err := conn.QueryRow(ctx, "SELECT status, dlq_reason, dead_lettered_at FROM jobs WHERE id=$1", jobID).Scan(&status, &reason, &dlAt); err != nil {
		t.Fatal(err)
	}
	if status != "dead_letter" || reason == "" || dlAt == nil {
		t.Fatalf("raw jobs row: %s %q %v", status, reason, dlAt)
	}
	foundDLQ := false
	for _, dl := range bus.DeadLetters() {
		foundDLQ = foundDLQ || dl.Envelope.JobID == jobID
	}
	if !foundDLQ {
		t.Fatal("dead-lettered job not found on ECO_JOBS_DLQ stream")
	}

	// Key rotation persistence: write with env-v1, rotate onto v2, restart store.
	oldRing, _ := envvars.NewKeyRingFromEnv("", "batch6-it-old")
	cfg := config.Config{JWTSecret: "integration-secret", CORSAllowedOrigins: []string{"http://localhost:3000"}}
	srv := httptest.NewServer(server.New(cfg, st, logger, server.Deps{Cipher: oldRing}))
	d := httpDoer{t, srv}
	_, login := d.do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	owner, _ := login["token"].(string)
	code, ev := d.do(http.MethodPost, "/api/v1/projects/prj_pay_02/env-vars", owner, map[string]any{"key": "ROTATE_ME", "value": "rotate-secret", "is_secret": true})
	if code != http.StatusCreated {
		t.Fatalf("create env: %d %v", code, ev)
	}
	id, _ := ev["id"].(string)
	srv.Close()

	newRing, _ := envvars.NewKeyRingFromEnv("v2:batch6-it-new,env-v1:batch6-it-old", "")
	srv = httptest.NewServer(server.New(cfg, st, logger, server.Deps{Cipher: newRing}))
	d = httpDoer{t, srv}
	code, rot := d.do(http.MethodPost, "/api/v1/projects/prj_pay_02/env-vars/rotate", owner, nil)
	if code != http.StatusOK || rot["primary_key_version"] != "v2" || rot["rotated_count"].(float64) < 1 {
		t.Fatalf("rotate: %d %v", code, rot)
	}
	var kv, enc string
	if err := conn.QueryRow(ctx, "SELECT key_version, encrypted_value FROM project_env_vars WHERE id=$1", id).Scan(&kv, &enc); err != nil {
		t.Fatal(err)
	}
	if kv != "v2" || len(enc) < 6 || enc[:6] != "v1.v2." {
		t.Fatalf("rotated row key_version=%q enc prefix=%q", kv, enc)
	}
	srv.Close()
	st.Close()
	conn.Close(ctx)

	st2, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	onlyV2, _ := envvars.NewKeyRingFromEnv("v2:batch6-it-new", "")
	srv2 := httptest.NewServer(server.New(cfg, st2, logger, server.Deps{Cipher: onlyV2}))
	defer srv2.Close()
	d = httpDoer{t, srv2}
	_, login = d.do(http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": "gidion@acmecloud.dev"})
	owner, _ = login["token"].(string)
	code, rev := d.do(http.MethodPost, "/api/v1/projects/prj_pay_02/env-vars/"+id+"/reveal", owner, nil)
	if code != http.StatusOK || rev["value"] != "rotate-secret" {
		t.Fatalf("reveal rotated after restart: %d %v", code, rev)
	}
	after, _ := st2.GetJob(ctx, jobID)
	if after.Status != "dead_letter" || after.DeadLetteredAt == nil {
		t.Fatalf("dead-letter state lost after restart: %+v", after)
	}
}
