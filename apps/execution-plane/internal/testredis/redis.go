package testredis

import (
	"os"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func Options(t *testing.T) *redis.Options {
	t.Helper()
	if addr := os.Getenv("TEST_REDIS_ADDR"); addr != "" {
		return &redis.Options{Addr: addr}
	}
	return &redis.Options{Addr: miniredis.RunT(t).Addr()}
}
