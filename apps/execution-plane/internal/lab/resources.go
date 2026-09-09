package lab

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/store"
)

// sampleResources captures a point-in-time process resource sample. It is
// best-effort: memory/goroutine counts always come from the runtime, while
// Linux RSS / high-water mark and CPU times are read from /proc when available
// and fall back to zero otherwise. No external dependencies are required.
func sampleResources() store.ResourceSample {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	rs := store.ResourceSample{
		At:         time.Now(),
		Goroutines: int64(runtime.NumGoroutine()),
		HeapAlloc:  int64(ms.Alloc),
		TotalAlloc: int64(ms.TotalAlloc),
	}
	rs.RSS, rs.RSSHighWater = readProcRSSAndHWM()
	rs.CPUUser, rs.CPUSystem = readProcCPU()
	return rs
}

// readProcRSSAndHWM reads the current resident set size (VmRSS) and the peak
// resident set size / high-water mark (VmHWM) from /proc/self/status (in kB) and
// returns both in bytes. Returns zeros when /proc is unavailable (best-effort).
func readProcRSSAndHWM() (rssBytes, hwmBytes int64) {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, 0
	}
	var rss, hwm int64
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case strings.HasPrefix(line, "VmRSS:"):
			if kb, ok := parseKB(line); ok {
				rss = kb * 1024
			}
		case strings.HasPrefix(line, "VmHWM:"):
			if kb, ok := parseKB(line); ok {
				hwm = kb * 1024
			}
		}
	}
	return rss, hwm
}

// parseKB parses a "<key>:    <kB> kB" /proc/status line into kilobytes.
func parseKB(line string) (int64, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0, false
	}
	kb, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return 0, false
	}
	return kb, true
}

// readProcCPU reads user and system CPU time (in seconds) from /proc/self/stat
// fields 14 (utime) and 15 (stime), which are in clock ticks. The clock tick
// rate is taken from CLK_TCK via sysconf; it is 100 on Linux by default, so it
// is used directly as a best-effort divisor.
func readProcCPU() (user, system float64) {
	data, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return 0, 0
	}
	// /proc/self/stat: fields are space-separated; the comm field (2) may contain
	// spaces/parens, so find the LAST ')' and parse from there.
	idx := strings.LastIndex(string(data), ")")
	if idx < 0 {
		return 0, 0
	}
	rest := strings.Fields(string(data)[idx+1:])
	// After the closing ')', fields 3.. are state, ppid, ... utime is field 14,
	// stime field 15. rest[0] corresponds to field 3, so utime=rest[11], stime=rest[12].
	if len(rest) < 13 {
		return 0, 0
	}
	clk := float64(100) // CLK_TCK best-effort default on Linux
	ut, e1 := strconv.ParseFloat(rest[11], 64)
	st, e2 := strconv.ParseFloat(rest[12], 64)
	if e1 != nil || e2 != nil {
		return 0, 0
	}
	return ut / clk, st / clk
}
