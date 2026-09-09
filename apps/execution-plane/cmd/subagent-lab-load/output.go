package main

// Report/table output for the subagent-lab-load driver. This file owns the
// compact secret-free summary table printed to stdout; the JSON report write is
// orchestrated from main.go.

import (
	"fmt"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/loadreport"
)

func printTable(rep loadreport.Report, reportPath string) {
	t := rep.Totals
	fmt.Println()
	fmt.Println("=== subagent-lab-load summary ===")
	fmt.Printf("scenario=%s  started=%s  finished=%s  duration=%dms\n", rep.Scenario, rep.StartedAt, rep.FinishedAt, rep.DurationTotalMS)
	fmt.Printf("sessions: completed=%d failed=%d  tasks: completed=%d cancelled=%d\n",
		t.SessionsCompleted, t.SessionsFailed, t.TasksCompleted, t.TasksCancelled)
	fmt.Printf("provider requests: attempted=%d succeeded=%d failed=%d (concurrency peak=%d)\n",
		t.RequestsAttempted, t.RequestsSucceeded, t.RequestsFailed, t.ProviderConcurrencyPeak)
	fmt.Printf("tokens: prompt=%d completion=%d reasoning=%d total=%d\n",
		t.PromptTokens, t.CompletionTokens, t.ReasoningTokens, t.TotalTokens)
	fmt.Printf("cost: actual=$%.6f estimated=$%.6f source=%v\n", t.ActualCostUSD, t.EstimatedCostUSD, t.CostSource)
	// Persistence-degradation counters: any nonzero value means timeline events or
	// resource samples were silently lost, which invalidates the run as evidence.
	fmt.Printf("persistence: event_failures=%d resource_sample_failures=%d\n",
		t.EventPersistenceFailures, t.ResourceSamplePersistenceFailures)
	if t.LatencyP50 != nil && t.LatencyP95 != nil {
		fmt.Printf("provider latency: p50=%.1fms p95=%.1fms\n", *t.LatencyP50, *t.LatencyP95)
	}
	r := rep.Resources
	fmt.Printf("goroutines: before=%d peak=%d after=%d  heap: before=%d peak=%d after=%d\n",
		r.GoroutinesBefore, r.GoroutinesPeak, r.GoroutinesAfter,
		r.HeapAllocBefore, r.HeapAllocPeak, r.HeapAllocAfter)
	if r.RSSBefore != nil && r.RSSPeak != nil && r.RSSAfter != nil {
		fmt.Printf("rss(bytes): before=%d peak=%d after=%d\n", *r.RSSBefore, *r.RSSPeak, *r.RSSAfter)
	} else {
		fmt.Println("rss: unavailable (no /proc)")
	}
	if r.CPUUserSeconds != nil && r.CPUSystemSeconds != nil {
		fmt.Printf("cpu: user=%.3fs system=%.3fs\n", *r.CPUUserSeconds, *r.CPUSystemSeconds)
	}
	lo := rep.LocalOverhead
	fmt.Printf("local time: wall=%dms provider-window-sum=%dms provider-busy-union=%dms non-provider-wall=%dms (mixes orchestration/polling/local; NOT pure Go overhead; isolated Go overhead NOT independently isolated)\n",
		rep.DurationTotalMS, lo.ProviderWindowSumMS, lo.ProviderBusyUnionMS, lo.NonProviderWallMS)
	fmt.Printf("unproven assumptions: %d (see report)\n", len(rep.UnprovenAssumptions))
	if len(rep.Errors) > 0 {
		fmt.Printf("errors (%d):\n", len(rep.Errors))
		for _, e := range rep.Errors {
			fmt.Printf("  - %s\n", e)
		}
	} else {
		fmt.Println("errors: none")
	}
	fmt.Printf("report: %s\n", reportPath)
}
