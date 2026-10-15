package usage

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/redis/go-redis/v9"
)

func spoolFixture(t *testing.T) *Spool {
	t.Helper()
	s, err := NewSpool(testredis.Options(t), ID("test_"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestSpoolAtomicRoundtripAndValidation(t *testing.T) {
	s := spoolFixture(t)
	ctx := context.Background()
	var wait sync.WaitGroup
	for n := 0; n < 12; n++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if err := s.Put(ctx, "invocation_test", Observation{Status: "completed"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wait.Wait()
	entries, err := s.Entries(ctx, "invocation")
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	var o Observation
	if err = json.Unmarshal(entries["invocation_test"], &o); err != nil || o.Status != "completed" {
		t.Fatal(o, err)
	}
	for _, key := range []string{"../bad", "bad", "x_../../a", "other_test"} {
		if s.Put(ctx, key, o) == nil || s.DeleteIf(ctx, key, nil) == nil {
			t.Fatal("unsafe key", key)
		}
		if _, err = s.Entry(ctx, key); err == nil {
			t.Fatal(key)
		}
	}
	if s.Put(ctx, "invocation_bad", make(chan int)) == nil {
		t.Fatal("invalid JSON accepted")
	}
	if _, err = s.Entries(ctx, "bad"); err == nil {
		t.Fatal("invalid kind")
	}
	for _, prefix := range []string{"", "{other}", "space here", strings.Repeat("x", 129)} {
		if _, err = NewSpool(s.client.Options(), prefix); err == nil {
			t.Fatal(prefix)
		}
	}
	if _, err = NewSpool(nil, "test"); err == nil {
		t.Fatal("nil client")
	}
	for n := 0; n < 2; n++ {
		if err = s.DeleteIf(ctx, "invocation_test", entries["invocation_test"]); err != nil {
			t.Fatal(err)
		}
	}
	if raw, err := s.Entry(ctx, "invocation_test"); err != nil || raw != nil {
		t.Fatal(raw, err)
	}
}

func TestSpoolStorageUnavailableAndCancellationAreBounded(t *testing.T) {
	s := spoolFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if s.Put(ctx, "turn_cancelled", struct{}{}) == nil {
		t.Fatal("cancel ignored")
	}
	s.Close()
	ctx = context.Background()
	start := time.Now()
	if s.Put(ctx, "turn_fail", struct{}{}) == nil || s.DeleteIf(ctx, "turn_fail", []byte(`{}`)) == nil {
		t.Fatal("storage failure hidden")
	}
	if _, err := s.Entries(ctx, "turn"); err == nil {
		t.Fatal("entries failure hidden")
	}
	if _, err := s.Entry(ctx, "turn_fail"); err == nil {
		t.Fatal("entry failure hidden")
	}
	if _, err := s.Backlog(ctx); err == nil {
		t.Fatal("backlog failure hidden")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("unbounded outage")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, e := listener.Accept()
		if e == nil {
			defer func() { _ = conn.Close() }()
			buffer := make([]byte, 1024)
			for {
				if _, e = conn.Read(buffer); e != nil {
					return
				}
			}
		}
	}()
	start = time.Now()
	if _, err = NewSpool(&redis.Options{Addr: listener.Addr().String()}, "test:timeout"); err == nil {
		t.Fatal("silent Redis accepted")
	}
	_ = listener.Close()
	<-done
	if time.Since(start) > 2*time.Second {
		t.Fatal("startup network timeout unbounded")
	}
}

func TestSpoolIndependentInstancesCompareDeleteAndBoundedFairScan(t *testing.T) {
	a := spoolFixture(t)
	b, err := NewSpool(a.client.Options(), a.prefix)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx := context.Background()
	if err = a.Put(ctx, "invocation_shared", map[string]int{"revision": 1}); err != nil {
		t.Fatal(err)
	}
	rows, err := a.Entries(ctx, "invocation")
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Put(ctx, "invocation_shared", map[string]int{"revision": 2}); err != nil {
		t.Fatal(err)
	}
	if err = a.DeleteIf(ctx, "invocation_shared", rows["invocation_shared"]); err != nil {
		t.Fatal(err)
	}
	if err = a.Quarantine(ctx, "invocation_shared", rows["invocation_shared"]); err != nil {
		t.Fatal(err)
	}
	raw, err := b.Entry(ctx, "invocation_shared")
	if err != nil || string(raw) != `{"revision":2}` {
		t.Fatal(string(raw), err)
	}
	if err = a.Quarantine(ctx, "invocation_shared", raw); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 230; n++ {
		if err = a.Put(ctx, "invocation_"+strconv.Itoa(n), struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for n := 0; n < 3; n++ {
		if err = b.Put(ctx, "invocation_0", map[string]int{"retry": n}); err != nil {
			t.Fatal(err)
		}
		entries, err := a.Entries(ctx, "invocation")
		if err != nil || len(entries) > 100 {
			t.Fatal(len(entries), err)
		}
		for key := range entries {
			seen[key] = true
		}
	}
	if len(seen) != 230 {
		t.Fatal("batch starved pending entries", len(seen))
	}
	backlog, err := b.Backlog(ctx)
	if err != nil || backlog.Invocations != 230 || backlog.Quarantined != 1 {
		t.Fatal(backlog, err)
	}
	for _, key := range a.keys("invocation") {
		if ttl := a.client.TTL(ctx, key).Val(); ttl != -1 {
			t.Fatal("ephemeral spool must not expire pending records", key, ttl)
		}
	}
	other, err := NewSpool(a.client.Options(), ID("other_"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if count, err := other.Backlog(ctx); err != nil || count != (Backlog{}) {
		t.Fatal("deployment prefixes overlap", count, err)
	}
}

func TestSpoolSeparateProcessWriter(t *testing.T) {
	addr := os.Getenv("ENVAITEST_SPOOL_ADDR")
	if addr == "" {
		return
	}
	s, err := NewSpool(&redis.Options{Addr: addr}, os.Getenv("ENVAITEST_SPOOL_PREFIX"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for n := 0; n < 40; n++ {
		if err = s.Put(context.Background(), "invocation_"+os.Getenv("ENVAITEST_SPOOL_ID")+strconv.Itoa(n), map[string]int{"revision": n}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSpoolSurvivesTwoProcessesWithoutTornWrites(t *testing.T) {
	s := spoolFixture(t)
	commands := []*exec.Cmd{}
	for _, id := range []string{"first", "second"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSpoolSeparateProcessWriter$")
		cmd.Env = append(os.Environ(), "ENVAITEST_SPOOL_ADDR="+s.client.Options().Addr, "ENVAITEST_SPOOL_PREFIX="+s.prefix, "ENVAITEST_SPOOL_ID="+id)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		commands = append(commands, cmd)
	}
	for _, cmd := range commands {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := s.Entries(context.Background(), "invocation")
	if err != nil || len(entries) != 80 {
		t.Fatal(len(entries), err)
	}
	for _, value := range entries {
		if !json.Valid(value) {
			t.Fatal("torn observation")
		}
	}
}

func TestSpoolOrphanIndexDoesNotBlockReplay(t *testing.T) {
	s := spoolFixture(t)
	ctx := context.Background()
	if err := s.client.ZAdd(ctx, s.keys("turn")[1], redis.Z{Score: 0, Member: "turn_missing"}).Err(); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ctx, "turn_present", struct{}{}); err != nil {
		t.Fatal(err)
	}
	entries, err := s.Entries(ctx, "turn")
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	if count := s.client.ZCard(ctx, s.keys("turn")[1]).Val(); count != 1 {
		t.Fatal(count)
	}
}
