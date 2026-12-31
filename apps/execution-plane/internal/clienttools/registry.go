package clienttools

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/singleflight"
)

const DefaultCacheTTL = 60 * time.Second

const DefaultMaxEntries = 1024

const projectToolsSQL = `SELECT name, description, parameters, timeout_seconds, pii FROM project_tools WHERE project_id=$1 AND deleted_at IS NULL ORDER BY name`

// DB is the pgx surface used by the db Registry, satisfied by
// *pgxpool.Pool and by pgxmock in tests.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

type Registry interface {
	ForProject(ctx context.Context, projectID string) ([]Definition, error)
}

// Option tunes a db Registry.
type Option func(*dbRegistry)

func WithCacheTTL(ttl time.Duration) Option {
	return func(r *dbRegistry) { r.ttl = ttl }
}

// WithClock overrides the time source used for cache expiry.
func WithClock(now func() time.Time) Option {
	return func(r *dbRegistry) { r.now = now }
}

func WithMaxEntries(max int) Option {
	return func(r *dbRegistry) { r.maxEntries = max }
}

// WithLoader overrides the Postgres loader, used by tests to count and
// block loads without a database.
func WithLoader(load loadFunc) Option {
	return func(r *dbRegistry) { r.load = load }
}

type loadFunc func(ctx context.Context, projectID string) ([]Definition, error)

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
	projectID string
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

func (r *dbRegistry) loadFromDB(ctx context.Context, projectID string) ([]Definition, error) {
	rows, err := r.db.Query(ctx, projectToolsSQL, projectID)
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
			policyRaw   []byte
		)
		if err := rows.Scan(&name, &description, &parameters, &timeoutSecs, &policyRaw); err != nil {
			return nil, err
		}
		policy, err := decodeStoredPIIPolicy(policyRaw)
		if err != nil {
			return nil, err
		}
		defs = append(defs, Definition{
			PII:         policy,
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

// decodeStoredPIIPolicy is deliberately confined to persisted JSONB. Older PHP
// writers converted empty object maps to [] when encoding associative arrays.
// Only exact empty lists are equivalent to an empty field map; malformed,
// unknown, null or non-empty list declarations remain fail-closed.
func decodeStoredPIIPolicy(raw []byte) (PIIPolicy, error) {
	if !utf8.Valid(raw) {
		return PIIPolicy{}, ErrInvalidPIIPolicy
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	value, err := decodeUnique(d, 0)
	if err != nil {
		return PIIPolicy{}, ErrInvalidPIIPolicy
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return PIIPolicy{}, ErrInvalidPIIPolicy
	}
	if list, ok := value.([]any); ok && len(list) == 0 {
		return PIIPolicy{}, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return PIIPolicy{}, ErrInvalidPIIPolicy
	}
	var policy PIIPolicy
	for side, value := range object {
		var fields PIIFields
		switch typed := value.(type) {
		case []any:
			if len(typed) != 0 {
				return PIIPolicy{}, ErrInvalidPIIPolicy
			}
		case map[string]any:
			if len(typed) > 256 {
				return PIIPolicy{}, ErrInvalidPIIPolicy
			}
			fields = make(PIIFields, len(typed))
			for path, rawMode := range typed {
				mode, ok := rawMode.(string)
				if !ok {
					return PIIPolicy{}, ErrInvalidPIIPolicy
				}
				fields[path] = PIIMode(mode)
			}
		default:
			return PIIPolicy{}, ErrInvalidPIIPolicy
		}
		switch side {
		case "input":
			policy.Input = fields
		case "output":
			policy.Output = fields
		default:
			return PIIPolicy{}, ErrInvalidPIIPolicy
		}
	}
	if err := policy.Validate(); err != nil {
		return PIIPolicy{}, err
	}
	return policy, nil
}

func (r *dbRegistry) ForProject(ctx context.Context, projectID string) ([]Definition, error) {
	key := cacheKey{projectID: projectID}
	if defs, ok := r.cached(key); ok {
		return defs, nil
	}

	ch := r.group.DoChan(projectID, func() (any, error) {
		// Another caller may have filled the cache while we waited.
		if defs, ok := r.cached(key); ok {
			return defs, nil
		}
		defs, err := r.load(ctx, projectID)
		if err != nil {
			return nil, err
		}
		r.store(key, defs)
		return defs, nil
	})

	select {
	case <-ctx.Done():
		r.group.Forget(projectID)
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
