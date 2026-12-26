package baas

import (
	"context"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Upgrade 38: bounded, thread-safe per-project BaaS Postgres connection pooling.
//
// Previously every Auto-REST query and RLS DDL statement opened a fresh pgx connection
// (TCP + TLS + auth handshake per request). TenantPoolManager keeps one pgxpool per tenant
// target (project + URI), bounded by:
//   - BAAS_TENANT_MAX_CONNS  (per-tenant MaxConns, default 4)
//   - BAAS_MAX_TENANT_POOLS  (max cached pools, default 64; LRU eviction)
//   - BAAS_TENANT_POOL_IDLE  (idle eviction, default 10m)
// Close() is wired into cmd/server graceful shutdown.

// tenantConn is the minimal connection surface used by BaaS query paths.
type tenantConn interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Close(ctx context.Context) error
}

type tenantPoolEntry struct {
	pool     *pgxpool.Pool
	lastUsed time.Time
	refs     int
}

// TenantPoolManager manages bounded per-tenant pgx pools.
type TenantPoolManager struct {
	mu       sync.Mutex
	pools    map[string]*tenantPoolEntry
	maxConns int32
	maxPools int
	idleTTL  time.Duration
	closed   bool
	stop     chan struct{}
	stopOnce sync.Once
	now      func() time.Time

	created int64
	evicted int64
}

func envInt(key string, def int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return def
}

func envDur(key string, def time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return def
}

// NewTenantPoolManager builds a manager from env configuration.
func NewTenantPoolManager() *TenantPoolManager {
	m := &TenantPoolManager{
		pools:    make(map[string]*tenantPoolEntry),
		maxConns: int32(envInt("BAAS_TENANT_MAX_CONNS", 4)),
		maxPools: envInt("BAAS_MAX_TENANT_POOLS", 64),
		idleTTL:  envDur("BAAS_TENANT_POOL_IDLE", 10*time.Minute),
		stop:     make(chan struct{}),
		now:      func() time.Time { return time.Now() },
	}
	go m.idleLoop()
	return m
}

var (
	defaultTenantPoolsOnce sync.Once
	defaultTenantPools     *TenantPoolManager
)

// DefaultTenantPoolManager returns the process-wide tenant pool manager.
func DefaultTenantPoolManager() *TenantPoolManager {
	defaultTenantPoolsOnce.Do(func() { defaultTenantPools = NewTenantPoolManager() })
	return defaultTenantPools
}

// CloseTenantPools closes all cached tenant pools (graceful shutdown).
func CloseTenantPools() {
	if defaultTenantPools != nil {
		defaultTenantPools.Close()
	}
}

func tenantPoolKey(projectID, uri string) string { return projectID + "\x00" + uri }

func (m *TenantPoolManager) idleLoop() {
	interval := m.idleTTL / 2
	if interval < 30*time.Second {
		interval = 30 * time.Second
	}
	if interval > 5*time.Minute {
		interval = 5 * time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-t.C:
			m.evictIdle()
		}
	}
}

func (m *TenantPoolManager) evictIdle() {
	m.mu.Lock()
	defer m.mu.Unlock()
	cutoff := m.now().Add(-m.idleTTL)
	for k, e := range m.pools {
		if e.refs == 0 && e.lastUsed.Before(cutoff) {
			delete(m.pools, k)
			m.evicted++
			go e.pool.Close()
		}
	}
}

// acquire returns a pooled connection for (projectID, uri).
func (m *TenantPoolManager) acquire(ctx context.Context, projectID, uri string) (tenantConn, error) {
	key := tenantPoolKey(projectID, uri)
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, errors.New("tenant pool manager closed")
	}
	e, ok := m.pools[key]
	if !ok {
		cfg, err := pgxpool.ParseConfig(uri)
		if err != nil {
			m.mu.Unlock()
			return nil, errors.New("invalid database connection url")
		}
		cfg.MaxConns = m.maxConns
		cfg.MinConns = 0
		cfg.MaxConnIdleTime = m.idleTTL
		cfg.MaxConnLifetime = 30 * time.Minute
		cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
		pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
		if err != nil {
			m.mu.Unlock()
			return nil, err
		}
		m.evictForCapacityLocked()
		e = &tenantPoolEntry{pool: pool}
		m.pools[key] = e
		m.created++
	}
	e.refs++
	e.lastUsed = m.now()
	m.mu.Unlock()

	actx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	c, err := e.pool.Acquire(actx)
	m.mu.Lock()
	e.refs--
	e.lastUsed = m.now()
	m.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return pooledTenantConn{c}, nil
}

// evictForCapacityLocked evicts least-recently-used pools until there is room for one more.
func (m *TenantPoolManager) evictForCapacityLocked() {
	for len(m.pools) >= m.maxPools {
		var oldestKey string
		var oldest *tenantPoolEntry
		for k, e := range m.pools {
			if e.refs != 0 {
				continue
			}
			if oldest == nil || e.lastUsed.Before(oldest.lastUsed) {
				oldestKey, oldest = k, e
			}
		}
		if oldest == nil {
			// Everything is in use; allow temporary overflow rather than closing active pools.
			return
		}
		delete(m.pools, oldestKey)
		m.evicted++
		go oldest.pool.Close()
	}
}

type pooledTenantConn struct{ c *pgxpool.Conn }

func (p pooledTenantConn) Begin(ctx context.Context) (pgx.Tx, error) { return p.c.Begin(ctx) }
func (p pooledTenantConn) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return p.c.Exec(ctx, sql, args...)
}
func (p pooledTenantConn) Close(context.Context) error {
	p.c.Release()
	return nil
}

// PoolCount returns the number of cached tenant pools.
func (m *TenantPoolManager) PoolCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.pools)
}

// Stats returns pool manager counters.
func (m *TenantPoolManager) Stats() map[string]int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return map[string]int64{"pools": int64(len(m.pools)), "created": m.created, "evicted": m.evicted, "max_pools": int64(m.maxPools), "max_conns_per_tenant": int64(m.maxConns)}
}

// Close closes every cached pool and stops idle eviction.
func (m *TenantPoolManager) Close() {
	if m == nil {
		return
	}
	m.stopOnce.Do(func() { close(m.stop) })
	m.mu.Lock()
	m.closed = true
	pools := make([]*pgxpool.Pool, 0, len(m.pools))
	for k, e := range m.pools {
		pools = append(pools, e.pool)
		delete(m.pools, k)
	}
	m.mu.Unlock()
	for _, p := range pools {
		p.Close()
	}
}

// AcquireForTest exposes pooled acquisition for integration tests.
func (m *TenantPoolManager) AcquireForTest(ctx context.Context, projectID, uri string) (io.Closer, error) {
	c, err := m.acquire(ctx, projectID, uri)
	if err != nil {
		return nil, err
	}
	return tenantConnCloser{c}, nil
}

type tenantConnCloser struct{ c tenantConn }

func (t tenantConnCloser) Close() error { return t.c.Close(context.Background()) }
