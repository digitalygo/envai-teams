package usage

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const spoolTimeout = time.Second
const spoolBatch = 100

var spoolName = regexp.MustCompile(`^(invocation|turn|probe)_[A-Za-z0-9_-]+$`)
var spoolPrefix = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9:_-]{0,127}$`)

type Spool struct {
	client *redis.Client
	prefix string
}

type Backlog struct {
	Invocations int64
	Turns       int64
	Quarantined int64
}

func NewSpool(options *redis.Options, prefix string) (*Spool, error) {
	if options == nil || !spoolPrefix.MatchString(prefix) {
		return nil, errors.New("usage: Redis options and deployment spool prefix required")
	}
	bounded := *options
	bounded.DialTimeout = spoolTimeout
	bounded.DialerRetries = 1
	bounded.ReadTimeout = spoolTimeout
	bounded.WriteTimeout = spoolTimeout
	bounded.PoolTimeout = spoolTimeout
	bounded.ContextTimeoutEnabled = true
	bounded.MaxRetries = -1
	s := &Spool{client: redis.NewClient(&bounded), prefix: prefix}
	ctx := context.Background()
	key := "probe_" + ID("")
	if err := s.Put(ctx, key, struct{}{}); err != nil {
		s.Close()
		return nil, err
	}
	if err := s.DeleteIf(ctx, key, []byte(`{}`)); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Spool) keys(kind string) []string {
	base := "{" + s.prefix + "}:"
	return []string{base + kind + ":records", base + kind + ":replay", base + "sequence", base + "quarantine"}
}

func (s *Spool) recordKeys(key string) ([]string, error) {
	if !spoolName.MatchString(key) {
		return nil, errors.New("usage: invalid spool key")
	}
	kind, _, _ := strings.Cut(key, "_")
	return s.keys(kind), nil
}

var spoolPut = redis.NewScript(`
local sequence = redis.call('INCR', KEYS[3])
redis.call('ZADD', KEYS[2], 'NX', sequence, ARGV[1])
redis.call('HSET', KEYS[1], ARGV[1], ARGV[2])
return 1
`)

func (s *Spool) Put(ctx context.Context, key string, value any) error {
	keys, err := s.recordKeys(key)
	if err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, spoolTimeout)
	defer cancel()
	return spoolPut.Run(ctx, s.client, keys, key, data).Err()
}

var spoolRemove = redis.NewScript(`
local current = redis.call('HGET', KEYS[1], ARGV[1])
if not current or current ~= ARGV[2] then return 0 end
if ARGV[3] ~= '' then redis.call('HSET', KEYS[4], ARGV[3], current) end
redis.call('HDEL', KEYS[1], ARGV[1])
redis.call('ZREM', KEYS[2], ARGV[1])
return 1
`)

func (s *Spool) DeleteIf(ctx context.Context, key string, expected []byte) error {
	return s.remove(ctx, key, expected, "")
}

func (s *Spool) Quarantine(ctx context.Context, key string, expected []byte) error {
	return s.remove(ctx, key, expected, key+":"+ID(""))
}

func (s *Spool) remove(ctx context.Context, key string, expected []byte, rejected string) error {
	keys, err := s.recordKeys(key)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, spoolTimeout)
	defer cancel()
	return spoolRemove.Run(ctx, s.client, keys, key, expected, rejected).Err()
}

var spoolEntries = redis.NewScript(`
local entries = redis.call('ZRANGE', KEYS[2], 0, ARGV[1]-1)
local result = {}
for _, key in ipairs(entries) do
    local data = redis.call('HGET', KEYS[1], key)
    if data then
        local sequence = redis.call('INCR', KEYS[3])
        redis.call('ZADD', KEYS[2], sequence, key)
        table.insert(result, key)
        table.insert(result, data)
    else
        redis.call('ZREM', KEYS[2], key)
    end
end
return result
`)

func (s *Spool) Entries(ctx context.Context, kind string) (map[string]json.RawMessage, error) {
	if kind != "invocation" && kind != "turn" {
		return nil, errors.New("usage: invalid spool kind")
	}
	ctx, cancel := context.WithTimeout(ctx, spoolTimeout)
	defer cancel()
	values, err := spoolEntries.Run(ctx, s.client, s.keys(kind), spoolBatch).StringSlice()
	if err != nil {
		return nil, err
	}
	result := make(map[string]json.RawMessage, len(values)/2)
	for n := 0; n < len(values); n += 2 {
		result[values[n]] = json.RawMessage(values[n+1])
	}
	return result, nil
}

func (s *Spool) Entry(ctx context.Context, key string) (json.RawMessage, error) {
	keys, err := s.recordKeys(key)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, spoolTimeout)
	defer cancel()
	data, err := s.client.HGet(ctx, keys[0], key).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	return data, err
}

func (s *Spool) Backlog(ctx context.Context) (Backlog, error) {
	ctx, cancel := context.WithTimeout(ctx, spoolTimeout)
	defer cancel()
	pipe := s.client.Pipeline()
	invocations := pipe.HLen(ctx, s.keys("invocation")[0])
	turns := pipe.HLen(ctx, s.keys("turn")[0])
	quarantined := pipe.HLen(ctx, s.keys("turn")[3])
	_, err := pipe.Exec(ctx)
	return Backlog{Invocations: invocations.Val(), Turns: turns.Val(), Quarantined: quarantined.Val()}, err
}

func (s *Spool) Close() { _ = s.client.Close() }
