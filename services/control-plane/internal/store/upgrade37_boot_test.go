package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestUpgrade37_ProductionBootFailsFastWithoutPostgres(t *testing.T) {
	ctx := context.Background()
	if _, err := OpenStoreWithRetry(ctx, "", true, 3, 10*time.Millisecond); !errors.Is(err, ErrDatabaseRequired) {
		t.Fatalf("production with empty DATABASE_URL: want ErrDatabaseRequired, got %v", err)
	}
	start := time.Now()
	res, err := OpenStoreWithRetry(ctx, "postgres://eco:bad@127.0.0.1:1/none?sslmode=disable&connect_timeout=1", true, 3, 10*time.Millisecond)
	if !errors.Is(err, ErrDatabaseRequired) || res.Store != nil {
		t.Fatalf("production with unreachable Postgres: want error and no store, got (%v, %v)", res.Store, err)
	}
	if res.Attempts != 3 {
		t.Fatalf("expected 3 attempts, got %d", res.Attempts)
	}
	_ = start

	dev, err := OpenStoreWithRetry(ctx, "", false, 3, 10*time.Millisecond)
	if err != nil || dev.Store == nil || dev.Store.BackendName() != "memory" {
		t.Fatalf("dev without DATABASE_URL should use memory, got %v %v", dev.Store, err)
	}
	dev2, err := OpenStoreWithRetry(ctx, "postgres://eco:bad@127.0.0.1:1/none?sslmode=disable&connect_timeout=1", false, 2, 10*time.Millisecond)
	if err != nil || dev2.Store == nil || dev2.Store.BackendName() != "memory" || dev2.Fallback == nil {
		t.Fatalf("dev with unreachable Postgres should fall back to memory, got %+v %v", dev2, err)
	}
}

func TestUpgrade37_PoolTuningDefaults(t *testing.T) {
	tn := PoolTuningFromEnv()
	if tn.MaxConns != 25 || tn.MinConns != 2 || tn.MaxConnLifetime != 30*time.Minute || tn.MaxConnIdleTime != 5*time.Minute || tn.HealthCheckPeriod != 30*time.Second || tn.StatementTimeout != 30*time.Second {
		t.Fatalf("unexpected defaults: %+v", tn)
	}
	t.Setenv("PG_MAX_CONNS", "40")
	t.Setenv("PG_STATEMENT_TIMEOUT_MS", "5000")
	tn = PoolTuningFromEnv()
	if tn.MaxConns != 40 || tn.StatementTimeout != 5*time.Second {
		t.Fatalf("env override failed: %+v", tn)
	}
}
