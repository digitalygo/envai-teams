package clienttools

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/singleflight"
)

// DefaultCacheTTL is how long a user registry stays cached before the next
// ForUser reloads it from Postgres (directive: 60s per user turn cycle). The
// control plane has no cross-plane invalidation signal, so registration
// updates and deletes take up to 60 seconds to affect running turns.
const DefaultCacheTTL = 60 * time.Second

// DefaultMaxEntries is the default cap on the number of cached user
// registries. When the cap is exceeded the least recently used entries are
// evicted, so a large number of distinct users cannot grow the cache without
// bound.
const DefaultMaxEntries = 1024

// userToolsSQL selects the resolvable metadata of the client tools
// registered by a user, in deterministic name order.
const userToolsSQL = `SELECT name, description, parameters, timeout_seconds FROM user_tools WHERE user_id=$1 ORDER BY name`

// DB is the pgx surface used by the db Registry, satisfied by
// *pgxpool.Pool and by pgxmock in tests.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Registry resolves the client tools registered by a user, shared across all
// the user's workspaces. The db implementation caches per user with a TTL and
// coalesces concurrent loads of the same user with single-flight. Database
// errors are propagated, never masked (fail-closed).
type Registry interface {
	ForUser(ctx context.Context, userID string) ([]Definition, error)
}

// Option tunes a db Registry.
type Option func(*dbRegistry)

// WithCacheTTL overrides the cache TTL; a non-positive value disables
// caching so every ForUser loads from Postgres.
func WithCacheTTL(ttl time.Duration) Option {
	return func(r *dbRegistry) { r.ttl = ttl }
}

// WithClock overrides the time source used for cache expiry.
func WithClock(now func() time.Time) Option {
	return func(r *dbRegistry) { r.now = now }
}

// WithMaxEntries caps the number of cached user registries. On every insert
// the cache first sweeps the TTL-expired entries; when the cap is still
// exceeded, the least recently used entries are evicted (last-access is
// refreshed on every ForUser hit). A non-positive value disables the cap.
func WithMaxEntries(max int) Option {
	return func(r *dbRegistry) { r.maxEntries = max }
}

// WithLoader overrides the Postgres loader, used by tests to count and
// block loads without a database.
func WithLoader(load loadFunc) Option {
	return func(r *dbRegistry) { r.load = load }
}

// loadFunc loads the registered tools of a user.
type loadFunc func(ctx context.Context, userID string) ([]Definition, error)

// NewRegistry returns a user-scoped client tool Registry backed by db with a
// per-user cache (TTL DefaultCacheTTL) and single-flight for concurrent loads
// of the same user.
func NewRegistry(db DB, opts ...Option) Registry {
	r := &dbRegistry{
		db:         db,
		ttl:        DefaultCacheTTL,
		now:        time.Now,
		maxEntries: DefaultMaxEntries,
		entries:    make(map[cacheKey]cacheEntry),
	}
	r.load = r.loadFromDB
	for _, opt := range opts {
		opt(r)
	}
	return r
}

type cacheKey struct {
	userID string
}

type cacheEntry struct {
	at   time.Time // when the entry was loaded (TTL base)
	last time.Time // last access, LRU ordering base
	defs []Definition
}

type dbRegistry struct {
	db  DB
	ttl time.Duration
	now func() time.Time
	// load is the query path; overridden in tests via WithLoader.
	load loadFunc
	// maxEntries caps the cached registries; non-positive means unbounded.
	maxEntries int

	mu      sync.Mutex
	entries map[cacheKey]cacheEntry
	group   singleflight.Group
}

// loadFromDB reads user_tools through the pgx surface and maps each row to a
// Definition. parameters is NOT NULL jsonb, so a NULL description is the only
// nullable column.
func (r *dbRegistry) loadFromDB(ctx context.Context, userID string) ([]Definition, error) {
	rows, err := r.db.Query(ctx, userToolsSQL, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	defs := make([]Definition, 0)
	for rows.Next() {
		var (
			name        string
			description sql.NullString
			parameters  []byte
			timeoutSecs int
		)
		if err := rows.Scan(&name, &description, &parameters, &timeoutSecs); err != nil {
			return nil, err
		}
		defs = append(defs, Definition{
			Name:        name,
			Description: description.String,
			Parameters:  json.RawMessage(parameters),
			Timeout:     TimeoutFromSeconds(timeoutSecs),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return defs, nil
}

// ForUser returns the client tools registered by userID, cached for the
// configured TTL. Concurrent callers of the same user share one load; a
// cancelled context returns ctx.Err() without poisoning the cache.
func (r *dbRegistry) ForUser(ctx context.Context, userID string) ([]Definition, error) {
	key := cacheKey{userID: userID}
	if defs, ok := r.cached(key); ok {
		return defs, nil
	}

	ch := r.group.DoChan(userID, func() (any, error) {
		// Another caller may have filled the cache while we waited.
		if defs, ok := r.cached(key); ok {
			return defs, nil
		}
		defs, err := r.load(ctx, userID)
		if err != nil {
			return nil, err
		}
		r.store(key, defs)
		return defs, nil
	})

	select {
	case <-ctx.Done():
		r.group.Forget(userID)
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		return res.Val.([]Definition), nil
	}
}

// cached returns the fresh entry for key, or false. An expired entry is
// deleted so a later failed reload cannot serve it. A cache hit refreshes
// the entry's last-access timestamp, keeping the LRU ordering accurate.
func (r *dbRegistry) cached(key cacheKey) ([]Definition, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[key]
	if !ok {
		return nil, false
	}
	if r.ttl <= 0 {
		// Caching disabled: drop the entry and always reload.
		delete(r.entries, key)
		return nil, false
	}
	if r.now().Sub(entry.at) < r.ttl {
		entry.last = r.now()
		r.entries[key] = entry
		return entry.defs, true
	}
	delete(r.entries, key)
	return nil, false
}

func (r *dbRegistry) store(key cacheKey, defs []Definition) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	r.entries[key] = cacheEntry{at: now, last: now, defs: defs}
	// Bound the cardinality: first sweep the TTL-expired entries, then evict
	// the least recently used ones until the cache fits within maxEntries.
	r.sweepLocked(now)
	r.evictLRULocked()
}

// sweepLocked removes the TTL-expired entries; callers hold r.mu. With a
// non-positive TTL every entry counts as expired, which keeps the
// caching-disabled mode from accumulating stale entries.
func (r *dbRegistry) sweepLocked(now time.Time) {
	for key, entry := range r.entries {
		if now.Sub(entry.at) >= r.ttl {
			delete(r.entries, key)
		}
	}
}

// evictLRULocked evicts the least recently used entries until the cache
// fits within maxEntries; callers hold r.mu. A non-positive maxEntries
// disables the cap.
func (r *dbRegistry) evictLRULocked() {
	if r.maxEntries <= 0 {
		return
	}
	for len(r.entries) > r.maxEntries {
		var (
			victim cacheKey
			oldest time.Time
			first  = true
		)
		for key, entry := range r.entries {
			if first || entry.last.Before(oldest) {
				victim = key
				oldest = entry.last
				first = false
			}
		}
		delete(r.entries, victim)
	}
}
