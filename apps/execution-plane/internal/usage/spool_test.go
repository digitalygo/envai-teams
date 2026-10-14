package usage

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

func TestSpoolAtomicRoundtripAndValidation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spool")
	s, err := NewSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	for n := 0; n < 12; n++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if err := s.Put("invocation_test", Observation{Status: "completed"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wait.Wait()
	entries, err := s.Entries("invocation")
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	var o Observation
	if err = json.Unmarshal(entries["invocation_test"], &o); err != nil || o.Status != "completed" {
		t.Fatal(o, err)
	}
	info, err := os.Stat(filepath.Join(dir, "invocation_test.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	for _, key := range []string{"../bad", "bad", "x_../../a"} {
		if s.Put(key, o) == nil || s.Delete(key) == nil {
			t.Fatal("unsafe key", key)
		}
	}
	if s.Put("x_bad", make(chan int)) == nil {
		t.Fatal("invalid JSON accepted")
	}
	if err = s.Delete("invocation_test"); err != nil {
		t.Fatal(err)
	}
	if err = s.Delete("invocation_test"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", "relative"} {
		if _, err = NewSpool(path); err == nil {
			t.Fatal(path)
		}
	}
	public := filepath.Join(dir, "public")
	if err = os.Mkdir(public, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err = NewSpool(public); err == nil {
		t.Fatal("public spool accepted")
	}
	link := filepath.Join(dir, "link")
	if err = os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	if _, err = NewSpool(link); err == nil {
		t.Fatal("symlink spool accepted")
	}
	if err = os.WriteFile(filepath.Join(dir, "invocation_unsafe.json"), []byte(`{}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Entries("invocation"); err == nil {
		t.Fatal("unsafe entry accepted")
	}
}
func TestSpoolStorageUnavailable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spool")
	s, err := NewSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if s.Put("turn_fail", struct{}{}) == nil || s.Delete("turn_fail") == nil {
		t.Fatal("storage failure hidden")
	}
}

func TestSpoolIndependentInstancesCompareDeleteAndBoundedFairScan(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spool")
	a, err := NewSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Put("invocation_shared", map[string]int{"revision": 1}); err != nil {
		t.Fatal(err)
	}
	rows, err := a.Entries("invocation")
	if err != nil {
		t.Fatal(err)
	}
	if err = b.Put("invocation_shared", map[string]int{"revision": 2}); err != nil {
		t.Fatal(err)
	}
	if err = a.DeleteIf("invocation_shared", rows["invocation_shared"]); err != nil {
		t.Fatal(err)
	}
	rows, err = b.Entries("invocation")
	if err != nil || string(rows["invocation_shared"]) != "{\"revision\":2}" {
		t.Fatal(rows, err)
	}
	if err = a.Quarantine("invocation_shared", rows["invocation_shared"]); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 230; n++ {
		if err = a.Put("invocation_"+ID(""), struct{}{}); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for n := 0; n < 5; n++ {
		entries, err := a.Entries("invocation")
		if err != nil || len(entries) > 199 {
			t.Fatal(len(entries), err)
		}
		for key := range entries {
			seen[key] = true
		}
	}
	if len(seen) != 230 {
		t.Fatal("batch scan starved pending entries", len(seen))
	}
}

func TestSpoolSeparateProcessWriter(t *testing.T) {
	dir := os.Getenv("ENVAITEST_SPOOL_CHILD")
	if dir == "" {
		return
	}
	s, err := NewSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	prefix := os.Getenv("ENVAITEST_SPOOL_ID")
	for n := 0; n < 40; n++ {
		if err = s.Put("invocation_"+prefix+strconv.Itoa(n), map[string]int{"revision": n}); err != nil {
			t.Fatal(err)
		}
	}
}
func TestSpoolSurvivesTwoProcessesAndAbandonedAtomicWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "spool")
	s, err := NewSpool(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	commands := []*exec.Cmd{}
	for _, id := range []string{"first", "second"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSpoolSeparateProcessWriter$")
		cmd.Env = append(os.Environ(), "ENVAITEST_SPOOL_CHILD="+dir, "ENVAITEST_SPOOL_ID="+id)
		if err = cmd.Start(); err != nil {
			t.Fatal(err)
		}
		commands = append(commands, cmd)
	}
	for _, cmd := range commands {
		if err = cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(dir, ".pending-crashed"), []byte(`{"partial"`), 0600); err != nil {
		t.Fatal(err)
	}
	entries, err := s.Entries("invocation")
	if err != nil || len(entries) != 80 {
		t.Fatal(len(entries), err)
	}
	for _, value := range entries {
		if !json.Valid(value) {
			t.Fatal("torn observation")
		}
	}
	if _, err = os.Stat(filepath.Join(dir, ".pending-crashed")); !os.IsNotExist(err) {
		t.Fatal("abandoned temporary file retained", err)
	}
}
