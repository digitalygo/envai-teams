package main

// Process resource sampling and leak/settling helpers for the subagent-lab-load
// driver. This file owns /proc reading, the runtime-backed peak sampler, and the
// bounded post-shutdown goroutine settling used for leak detection. It contains
// no live provider or lab calls: it only touches the local process and /proc.

import (
	"context"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// procSample is one point-in-time process resource reading. Goroutines and heap
// always come from the Go runtime; RSS and CPU are read from /proc and are
// reported as absent when the Linux data is unavailable (never as invented
// zeros).
type procSample struct {
	goroutines int64
	heapAlloc  int64
	rss        *int64
	cpuUser    *float64
	cpuSystem  *float64
	procOK     bool
}

func sampleProc() procSample {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	s := procSample{
		goroutines: int64(runtime.NumGoroutine()),
		heapAlloc:  int64(ms.Alloc),
	}
	if rss, hwmOK, u, sys, ok := procLinux(); ok {
		s.rss = &rss
		s.cpuUser = &u
		s.cpuSystem = &sys
		s.procOK = hwmOK
	}
	return s
}

// procLinux reads RSS (VmRSS), user/system CPU seconds from /proc/self. It
// returns ok=false when /proc is unavailable.
func procLinux() (rss int64, hwmOK bool, cpuUser, cpuSystem float64, ok bool) {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, false, 0, 0, false
	}
	rss = readStatusField(data, "VmRSS:")
	u, sys, ok2 := readCPUStat()
	return rss, true, u, sys, ok2
}

func readStatusField(data []byte, key string) int64 {
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, key) {
			f := strings.Fields(line)
			if len(f) >= 2 {
				if kb, err := strconv.ParseInt(f[1], 10, 64); err == nil {
					return kb * 1024
				}
			}
		}
	}
	return 0
}

func readCPUStat() (user, system float64, ok bool) {
	data, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return 0, 0, false
	}
	idx := strings.LastIndex(string(data), ")")
	if idx < 0 {
		return 0, 0, false
	}
	rest := strings.Fields(string(data)[idx+1:])
	if len(rest) < 13 {
		return 0, 0, false
	}
	clk := float64(100)
	u, e1 := strconv.ParseFloat(rest[11], 64)
	s, e2 := strconv.ParseFloat(rest[12], 64)
	if e1 != nil || e2 != nil {
		return 0, 0, false
	}
	return u / clk, s / clk, true
}

// peakSampler accumulates the running peak of goroutine / heap / RSS samples
// taken throughout the run.
type peakSampler struct {
	mu         sync.Mutex
	goroutines int64
	heapAlloc  int64
	rss        int64
}

func (p *peakSampler) observe(s procSample) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s.goroutines > p.goroutines {
		p.goroutines = s.goroutines
	}
	if s.heapAlloc > p.heapAlloc {
		p.heapAlloc = s.heapAlloc
	}
	if s.rss != nil && *s.rss > p.rss {
		p.rss = *s.rss
	}
}

func (p *peakSampler) snapshot() (g, h, r int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.goroutines, p.heapAlloc, p.rss
}

// startSampler runs a ticker that records peak resource samples for the run. It
// owns its own cancellation context (NOT the parent signal context), so calling
// the returned stop deterministically joins the sampler goroutine instead of
// waiting on a shared signal that may not be cancelled until much later.
func startSampler(peak *peakSampler) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var once sync.Once
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(500 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				close(done)
				return
			case <-t.C:
				peak.observe(sampleProc())
			}
		}
	}()
	return func() {
		once.Do(func() {
			cancel()
			<-done // deterministic join; no arbitrary wait
		})
	}
}

// goroutineLeakTolerance is the small allowance above the start baseline after
// which a steady-state goroutine count is treated as a leaked goroutine.
const goroutineLeakTolerance = 3

// settleGoroutines samples the goroutine count after full shutdown, waiting
// (bounded) until it returns to (or below) the baseline or a deadline elapses.
// It replaces an arbitrary fixed sleep with a short, bounded settling poll so
// SIGINT/timeout cancels promptly.
func settleGoroutines(baseline int64) procSample {
	deadline := time.Now().Add(2 * time.Second)
	var last procSample
	for {
		last = sampleProc()
		if last.goroutines <= baseline || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return last
}

// persistedRes summarizes the on-disk resource_samples persisted for a run.
type persistedRes struct {
	count          int
	goroutinesPeak int64
	heapAllocPeak  int64
	rssHWMPeak     int64
}
