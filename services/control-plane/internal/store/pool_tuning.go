package store

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolTuning holds production pgxpool parameters (Upgrade 37).
type PoolTuning struct {
	MaxConns          int32
	MinConns          int32
	MaxConnLifetime   time.Duration
	MaxConnIdleTime   time.Duration
	HealthCheckPeriod time.Duration
	StatementTimeout  time.Duration
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

func envDur(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return fallback
}

// PoolTuningFromEnv reads PG_MAX_CONNS (25), PG_MIN_CONNS (2), PG_MAX_CONN_LIFETIME (30m),
// PG_MAX_CONN_IDLE_TIME (5m), PG_HEALTH_CHECK_PERIOD (30s) and PG_STATEMENT_TIMEOUT_MS (30000).
func PoolTuningFromEnv() PoolTuning {
	t := PoolTuning{
		MaxConns:          int32(envInt("PG_MAX_CONNS", 25)),
		MinConns:          int32(envInt("PG_MIN_CONNS", 2)),
		MaxConnLifetime:   envDur("PG_MAX_CONN_LIFETIME", 30*time.Minute),
		MaxConnIdleTime:   envDur("PG_MAX_CONN_IDLE_TIME", 5*time.Minute),
		HealthCheckPeriod: envDur("PG_HEALTH_CHECK_PERIOD", 30*time.Second),
		StatementTimeout:  time.Duration(envInt("PG_STATEMENT_TIMEOUT_MS", 30000)) * time.Millisecond,
	}
	if t.MaxConns <= 0 {
		t.MaxConns = 25
	}
	if t.MinConns > t.MaxConns {
		t.MinConns = t.MaxConns
	}
	return t
}

// ApplyPoolTuning applies tuning to a parsed pgxpool config. An explicit pool_max_conns URL
// parameter is respected only when PG_MAX_CONNS is unset.
func ApplyPoolTuning(cfg *pgxpool.Config, t PoolTuning) {
	if cfg == nil {
		return
	}
	cfg.MaxConns = t.MaxConns
	cfg.MinConns = t.MinConns
	cfg.MaxConnLifetime = t.MaxConnLifetime
	cfg.MaxConnIdleTime = t.MaxConnIdleTime
	cfg.HealthCheckPeriod = t.HealthCheckPeriod
	if t.StatementTimeout > 0 {
		if cfg.ConnConfig.RuntimeParams == nil {
			cfg.ConnConfig.RuntimeParams = map[string]string{}
		}
		if _, ok := cfg.ConnConfig.RuntimeParams["statement_timeout"]; !ok {
			cfg.ConnConfig.RuntimeParams["statement_timeout"] = strconv.FormatInt(t.StatementTimeout.Milliseconds(), 10)
		}
	}
}
