package auth

import (
	"context"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// SIsMemberClient is the Redis command surface the revocation checker needs.
// *redis.Client satisfies it; tests can inject a stub.
type SIsMemberClient interface {
	SIsMember(ctx context.Context, key string, member any) *redis.BoolCmd
}

// ttlCache is a capacity-bounded keyed cache with a single TTL holding only
// positive verdicts (revoked jtis). Negative results are never cached, so a
// jti added to the denylist is honored immediately on the next check.
//
// All expired entries are swept before every Get and every Set, including
// when Set only refreshes an existing entry; an entry at the exact expiry
// instant counts as expired (inclusive boundary). When Set runs at capacity
// it evicts the oldest inserted entry (FIFO), keeping the map bounded
// regardless of how many distinct jtis are seen.
type ttlCache struct {
	mu    sync.Mutex
	ttl   time.Duration
	max   int
	now   func() time.Time
	data  map[string]time.Time // key -> expireAt
	order []string             // insertion order, oldest first
}

func newTTLCache(ttl time.Duration, max int) *ttlCache {
	return newTTLCacheWithClock(ttl, max, time.Now)
}

// newTTLCacheWithClock builds a cache with an injectable clock, used by
// tests to drive expiry transitions deterministically.
func newTTLCacheWithClock(ttl time.Duration, max int, now func() time.Time) *ttlCache {
	if max < 1 {
		max = 1
	}
	return &ttlCache{ttl: ttl, max: max, now: now, data: make(map[string]time.Time)}
}

// Get reports whether key holds a cached positive verdict. All expired
// entries are swept first; the requested key is then looked up.
func (c *ttlCache) Get(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweepLocked()
	_, ok := c.data[key]
	return ok
}

// Set stores a positive verdict for key for the configured TTL. All expired
// entries are swept first, including when key is already cached and only its
// expiry is refreshed; if still at capacity, the oldest inserted entry is
// evicted.
func (c *ttlCache) Set(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweepLocked()
	if _, ok := c.data[key]; ok {
		c.data[key] = c.now().Add(c.ttl)
		return
	}
	for len(c.data) >= c.max {
		oldest := c.order[0]
		c.remove(oldest)
	}
	c.data[key] = c.now().Add(c.ttl)
	c.order = append(c.order, key)
}

// sweepLocked removes every expired entry. An entry is expired when now is
// at or past its expiry instant (inclusive boundary).
func (c *ttlCache) sweepLocked() {
	now := c.now()
	for k, expireAt := range c.data {
		if !now.Before(expireAt) {
			c.remove(k)
		}
	}
}

func (c *ttlCache) remove(key string) {
	delete(c.data, key)
	for i, k := range c.order {
		if k == key {
			c.order = append(c.order[:i], c.order[i+1:]...)
			return
		}
	}
}

// RevocationChecker answers whether a jti is revoked. It checks the Redis
// denylist; when Redis is empty or errors, it falls back to the api key row
// in Postgres. Only positive (revoked) verdicts are cached: a revocation
// stored in Redis is honored on the very next check, with no TTL window.
type RevocationChecker struct {
	redis SIsMemberClient
	key   string
	cache *ttlCache
	db    *DB
}

// NewRevocationChecker builds a checker backed by the given Redis client,
// denylist key, positive-verdict cache TTL, cache capacity and database
// fallback.
func NewRevocationChecker(rc SIsMemberClient, key string, cacheTTL time.Duration, maxEntries int, db *DB) *RevocationChecker {
	return newRevocationCheckerWithClock(rc, key, cacheTTL, maxEntries, db, time.Now)
}

// newRevocationCheckerWithClock is NewRevocationChecker with an injectable
// clock, used by tests to drive cache expiry deterministically.
func newRevocationCheckerWithClock(rc SIsMemberClient, key string, cacheTTL time.Duration, maxEntries int, db *DB, now func() time.Time) *RevocationChecker {
	return &RevocationChecker{redis: rc, key: key, cache: newTTLCacheWithClock(cacheTTL, maxEntries, now), db: db}
}

// Revoked reports whether jti is revoked. Negative results are never cached;
// every non-revoked request re-checks Redis and falls back to the database
// row on miss or error.
func (r *RevocationChecker) Revoked(ctx context.Context, jti string) (bool, error) {
	if r.cache.Get(jti) {
		return true, nil
	}

	res := r.redis.SIsMember(ctx, r.key, jti)
	if res.Err() != nil {
		v, err := r.db.revoked(ctx, jti)
		if err != nil {
			return false, err
		}
		if v {
			r.cache.Set(jti)
		}
		return v, nil
	}
	if res.Val() {
		r.cache.Set(jti)
		return true, nil
	}

	// Not in the denylist: the database row must confirm the key is active.
	v, err := r.db.revoked(ctx, jti)
	if err != nil {
		return false, err
	}
	if v {
		r.cache.Set(jti)
	}
	return v, nil
}

// NewRedisClient builds the Redis client for the denylist from Config. The
// client connects lazily, so an unreachable Redis does not prevent startup.
func NewRedisClient(cfg Config) (*redis.Client, error) {
	if cfg.RedisURL == "" {
		return redis.NewClient(&redis.Options{Addr: cfg.RedisAddr}), nil
	}
	opts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return nil, err
	}
	return redis.NewClient(opts), nil
}
