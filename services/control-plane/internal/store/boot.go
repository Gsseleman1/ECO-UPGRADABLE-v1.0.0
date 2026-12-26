package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrDatabaseRequired is returned when production boot cannot reach Postgres.
var ErrDatabaseRequired = errors.New("production requires a reachable Postgres DATABASE_URL")

// OpenResult describes the store selected at boot.
type OpenResult struct {
	Store    Store
	Postgres *PostgresStore
	Attempts int
	Fallback error // non-nil when dev mode fell back to memory because Postgres was unreachable
}

// OpenStoreWithRetry opens the control-plane store (Upgrade 37 fail-fast production boot).
//
//   - DATABASE_URL set and reachable (after up to attempts tries with linear backoff): Postgres.
//   - production && (DATABASE_URL empty or unreachable): error, never volatile memory.
//   - dev/test && DATABASE_URL empty: in-memory store.
//   - dev/test && Postgres unreachable: in-memory store, Fallback set for logging.
func OpenStoreWithRetry(ctx context.Context, databaseURL string, production bool, attempts int, backoff time.Duration) (OpenResult, error) {
	if attempts <= 0 {
		attempts = 3
	}
	if backoff <= 0 {
		backoff = time.Second
	}
	if databaseURL == "" {
		if production {
			return OpenResult{}, fmt.Errorf("%w: DATABASE_URL is empty", ErrDatabaseRequired)
		}
		return OpenResult{Store: NewMemoryStore()}, nil
	}
	var lastErr error
	for i := 1; i <= attempts; i++ {
		pg, err := NewPostgresStore(ctx, databaseURL)
		if err == nil {
			return OpenResult{Store: pg, Postgres: pg, Attempts: i}, nil
		}
		lastErr = err
		if i < attempts {
			select {
			case <-ctx.Done():
				lastErr = ctx.Err()
				i = attempts
			case <-time.After(time.Duration(i) * backoff):
			}
		}
	}
	if production {
		return OpenResult{Attempts: attempts}, fmt.Errorf("%w: postgres unreachable after %d attempts: %v", ErrDatabaseRequired, attempts, lastErr)
	}
	return OpenResult{Store: NewMemoryStore(), Attempts: attempts, Fallback: lastErr}, nil
}
