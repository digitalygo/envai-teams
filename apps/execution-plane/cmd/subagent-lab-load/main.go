// Command subagent-lab-load drives the real subagent lab under concurrent load.
//
// It boots the lab's real local HTTP server and on-disk SQLite store, then runs
// a ladder of session batches (e.g. -sessions=1,10,25) against the real /lab/v1
// HTTP API. Every session sends a deterministic prompt that requires a real
// delegate_task and real child virtual-file work; the provider (OpenRouter) is
// NEVER faked or scripted and no tool call is simulated. Sessions are chosen
// foreground or background deterministically by -background-ratio and run
// concurrently, bounded by the configured concurrency and by the lab's hard
// provider budget (a single Lab spans all batches, so the global budget is never
// reset per batch). A JSON report is written atomically under a git-ignored
// directory and a compact secret-free table is printed.
//
// The command returns a non-zero exit code when any requested session fails, the
// budget is refused or exceeded, a task/file proof fails, the report write fails,
// or Lab.Close fails. It exits cleanly on SIGINT/SIGTERM with no goroutine leaks.
//
// This file holds the flag/config parsing and the orchestration loop. The
// per-concern helpers it drives are split across package-main files:
// process_resources.go (/proc and process sampling), session_driver.go (HTTP,
// prompts, session proof, model checks), aggregation.go (persisted-call metrics
// and cost/window aggregation), and output.go (report/table printing).
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/config"
	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/lab/loadreport"
)

// defaultReportDir is the git-ignored directory (under apps/execution-plane/tmp)
// where reports are written when -report is not given.
const defaultReportDir = "tmp/lab-reports"

// scenario name used in the report and prompts.
const scenarioName = "subagent-lab-load"

// exit codes that make the command return non-zero on failure.
const (
	exitOK     = 0
	exitConfig = 2 // key missing, model rejected, or budget cannot cover the request
	exitRun    = 3 // a session fails, or a task/file proof fails, or budget is exceeded
	exitReport = 4 // report write failed
	exitClose  = 5 // Lab.Close failed
)

// minProviderCallsPerSessionBG is the absolute floor of real provider calls a
// single BACKGROUND session needs (parent start/delegate + one child call + a
// parent wake on the notification). Background stays single-delegation (child
// index 0) regardless of -subagents, so its floor is constant.
const minProviderCallsPerSessionBG = 3

// minForegroundProviderCalls returns the absolute floor of real provider calls a
// single FOREGROUND session with n subagents needs: the parent tool-call turn
// (1) + n*(child tool call + child final) (2n) + the parent final (1) = 2n + 2.
// It is the pure budget-floor math that lets the driver refuse a load proof
// whose budget could never cover the sessions -- instead of silently launching
// sessions into an exhausted budget.
func minForegroundProviderCalls(n int) int { return 2*n + 2 }

// minProviderCalls returns the absolute provider-call floor for a single session
// given -subagents and its mode (background vs foreground).
func minProviderCalls(subagents int, background bool) int {
	if background {
		return minProviderCallsPerSessionBG
	}
	return minForegroundProviderCalls(subagents)
}

// allowedLoadModels is the driver-local allowlist of models the load proof may
// run against. It is deliberately independent of config.DefaultOpenRouterModel:
// the lab runtime tolerates any model, and this driver only admits models proven
// cheap and reliable for the 50xN concurrent orchestration shape.
var allowedLoadModels = map[string]bool{
	"deepseek/deepseek-v4-flash-0731": true,
	"qwen/qwen3.7-flash":              true,
}

func main() {
	os.Exit(run())
}

func run() int {
	fs := flag.NewFlagSet("subagent-lab-load", flag.ContinueOnError)
	sessionsSpec := fs.String("sessions", "1", "CSV of session batch sizes, e.g. 1,10,25 (default 1; never silently large)")
	backgroundRatio := fs.Float64("background-ratio", 0.0, "fraction of sessions (per index, deterministic) run with background delegate_task [0,1]")
	maxProviderConc := fs.Int("max-provider-concurrency", 4, "max concurrent provider calls inside the lab (> 0)")
	maxRequests := fs.Int("max-requests", 40, "global provider request budget across ALL batches (> 0)")
	maxCostUSD := fs.Float64("max-cost-usd", 0.05, "global cost budget in USD across ALL batches (> 0)")
	reportPath := fs.String("report", "", "JSON report path; default under tmp/lab-reports (git-ignored)")
	dbPath := fs.String("db", "", "on-disk SQLite path for the lab store; empty = unique auto path under tmp/ that is removed after the run; an explicit pre-existing path is REJECTED (never reuse a stale DB)")
	timeout := fs.Duration("timeout", 8*time.Minute, "per-session completion timeout (> 0)")
	maxConcurrentSessions := fs.Int("max-concurrent-sessions", 4, "max sessions running at once (> 0)")
	subagents := fs.Int("subagents", 1, "N foreground delegate_task calls per session, all in one turn (>= 1)")
	scenario := fs.String("scenario", scenarioName, "scenario name recorded in the report")
	verbose := fs.Bool("verbose", false, "print per-session progress lines")
	if err := fs.Parse(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: %v\n", err)
		return exitConfig
	}

	// Reject ratio outside [0,1] and non-positive concurrency/session/timeouts /
	// positive budgets BEFORE booting the lab. These are hard configuration gates,
	// not runtime failures.
	if *backgroundRatio < 0 || *backgroundRatio > 1 {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: refusing to run: -background-ratio must be within [0,1], got %.2f\n", *backgroundRatio)
		return exitConfig
	}
	if *maxProviderConc <= 0 {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: refusing to run: -max-provider-concurrency must be > 0\n")
		return exitConfig
	}
	if *maxConcurrentSessions <= 0 {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: refusing to run: -max-concurrent-sessions must be > 0\n")
		return exitConfig
	}
	if *subagents < 1 {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: refusing to run: -subagents must be >= 1\n")
		return exitConfig
	}
	if *timeout <= 0 {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: refusing to run: -timeout must be > 0\n")
		return exitConfig
	}
	if *maxRequests <= 0 {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: refusing to run: -max-requests must be > 0 (no unlimited/-1 budget)\n")
		return exitConfig
	}
	if *maxCostUSD <= 0 {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: refusing to run: -max-cost-usd must be > 0 (no unlimited/<0 budget)\n")
		return exitConfig
	}

	batches, err := loadreport.ParseSessions(*sessionsSpec)
	if err != nil {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: %v\n", err)
		return exitConfig
	}

	// Build the lab config. The key is read ONLY from the environment via the lab
	// config; a missing key is a hard, explicit failure. The model must be on the
	// driver-local load allowlist (ANY other model is rejected) so a production
	// or unsupported model is never silently run under the load proof.
	cfg, err := config.LoadFromEnv()
	if err != nil {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: %v\n", err)
		return exitConfig
	}
	if !allowedLoadModels[cfg.OpenRouterModel] {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: refusing to run: model %q not in load allowlist\n",
			cfg.OpenRouterModel)
		return exitConfig
	}
	// Flags win over any environment-derived knobs for the load proof.
	cfg.LiveMaxRequests = *maxRequests
	cfg.LiveMaxCostUSD = *maxCostUSD
	cfg.MaxProviderConcurrency = *maxProviderConc
	cfg.MaxDelegationsPerTurn = *subagents
	cfg.Temperature = 0

	// Plan the session ladder and prove the budget can cover the absolute floor of
	// provider calls (one shared Lab budget across all batches, never reset).
	totalSessions := 0
	minCalls := 0
	for bi, size := range batches {
		totalSessions += size
		for k := 0; k < size; k++ {
			minCalls += minProviderCalls(*subagents, loadreport.IsBackground(globalIndex(batches, bi, k), *backgroundRatio))
		}
	}
	if minCalls+1 > cfg.LiveMaxRequests {
		fmt.Fprintf(os.Stderr,
			"subagent-lab-load: refusing to launch: %d requested sessions need >=%d provider calls (+1 reserved for a potential global pricing/metadata request) but budget is %d (max-requests). Raise -max-requests or lower -sessions.\n",
			totalSessions, minCalls, cfg.LiveMaxRequests)
		return exitConfig
	}

	// DB path uniqueness: an explicit path that already exists is REJECTED (we never
	// silently reuse a stale on-disk store); an auto (empty) path gets a unique
	// timestamped file under the git-ignored tmp/ dir and is removed after the run —
	// an explicit user path is never deleted. This runs only after every pure
	// config/model/session-budget preflight check has passed and immediately before
	// lab.New, so no early preflight return can leak an auto-created path.
	autoDB := false
	switch *dbPath {
	case "":
		// Unique auto path under the git-ignored tmp/ dir, unique even for concurrent
		// runs (os.CreateTemp guarantees a fresh unused name). We create AND close
		// the file so SQLite opens this exact existing path; only this auto path
		// (plus its SQLite sidecars) is removed after Close, never an explicit user
		// path. mkdir/create errors are surfaced cleanly as a configuration failure
		// rather than a confusing later open error.
		if err := os.MkdirAll("tmp", 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "subagent-lab-load: creating tmp dir: %v\n", err)
			return exitConfig
		}
		tmpFile, err := os.CreateTemp("tmp", "subagent-lab-load-*.sqlite")
		if err != nil {
			fmt.Fprintf(os.Stderr, "subagent-lab-load: creating unique auto database path: %v\n", err)
			return exitConfig
		}
		tmpName := tmpFile.Name()
		if closeErr, cleanupErr := closeAutoTemp(tmpFile.Close, os.Remove, tmpName); closeErr != nil {
			if cleanupErr == nil {
				fmt.Fprintf(os.Stderr, "subagent-lab-load: closing auto database path %q: %v\n", tmpName, closeErr)
			} else {
				// Both the close and the follow-up remove failed: surface BOTH so
				// the temp path is never silently leaked on disk.
				fmt.Fprintf(os.Stderr,
					"subagent-lab-load: closing auto database path %q: %v (and cleanup of the leftover temporary file also failed: %v; path may be left on disk)\n",
					tmpName, closeErr, cleanupErr)
			}
			return exitConfig
		}
		cfg.DatabasePath = tmpName
		autoDB = true
	default:
		if _, statErr := os.Stat(*dbPath); statErr == nil {
			fmt.Fprintf(os.Stderr,
				"subagent-lab-load: refusing to run: explicit database path %q already exists; refusing to reuse a stale DB (use a fresh path or leave -db empty for an auto temp path)\n",
				*dbPath)
			return exitConfig
		} else if !os.IsNotExist(statErr) {
			fmt.Fprintf(os.Stderr, "subagent-lab-load: refusing to run: cannot inspect explicit database path %q: %v\n", *dbPath, statErr)
			return exitConfig
		}
		cfg.DatabasePath = *dbPath
	}

	fmt.Fprintf(os.Stderr, "subagent-lab-load: model=%s subagents=%d batches=%s total_sessions=%d background_ratio=%.2f max_requests=%d max_cost_usd=%.4f\n",
		safeModel(cfg.OpenRouterModel), *subagents, *sessionsSpec, totalSessions, *backgroundRatio, cfg.LiveMaxRequests, cfg.LiveMaxCostUSD)

	// Boot the real lab (HTTP server + on-disk SQLite).
	l, err := lab.New(cfg)
	if err != nil {
		// A failed New returns an error without handing back a Lab, so no store
		// remains open when this runs. An auto-created path (if any) is removed
		// right away; any removal error is surfaced and the command stays non-zero.
		// An explicit user DB is never touched here.
		if autoDB {
			for _, n := range cleanupAutoDBAfterFailedNew(cfg.DatabasePath) {
				fmt.Fprintf(os.Stderr, "subagent-lab-load: %s\n", n)
			}
		}
		fmt.Fprintf(os.Stderr, "subagent-lab-load: %v\n", err)
		return exitClose
	}
	srv := httptest.NewServer(l.Handler())
	defer srv.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	startedAt := time.Now()
	before := sampleProc()
	peak := &peakSampler{}
	peak.observe(before)
	stopSampler := startSampler(peak)

	client := &http.Client{Timeout: 20 * time.Second}

	var (
		mu       sync.Mutex
		allErrs  []string
		codes    []int
		batchesR []loadreport.Batch
		allSess  []string
	)

	// Metrics baseline captured once at start, so deltas across batches sum to the
	// whole-run totals without resetting any budget.
	metricsBaseline := l.Metrics().Snapshot()

	reportErrs := []string{}

	for bi, size := range batches {
		batchStart := time.Now()
		deltaBefore := l.Metrics().Snapshot()
		sessSem := make(chan struct{}, *maxConcurrentSessions)
		var wg sync.WaitGroup
		batchIDs := make([]string, 0, size)
		batchErrStrs := []string{}
		type sessResult struct {
			err error
			id  string
		}
		results := make([]sessResult, size)

		for k := 0; k < size; k++ {
			k := k
			bg := loadreport.IsBackground(globalIndex(batches, bi, k), *backgroundRatio)
			sessSem <- struct{}{}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-sessSem }()
				sid := sessionID(bi, k)
				err := runSession(ctx, client, srv.URL, l, bi, k, bg, *subagents, *timeout)
				mu.Lock()
				results[k] = sessResult{err: err, id: sid}
				if err != nil {
					batchErrStrs = append(batchErrStrs, fmt.Sprintf("batch%d sess%d: %v", bi, k, err))
				}
				mu.Unlock()
				if *verbose {
					if err != nil {
						fmt.Printf("  batch%d/%d: %s -> FAIL: %v\n", bi, k, sid, err)
					} else {
						fmt.Printf("  batch%d/%d: %s -> ok (background=%v)\n", bi, k, sid, bg)
					}
				}
			}()
		}
		wg.Wait()

		// Collect the batch's deterministic session ids. DELETE is idempotent, so an
		// id whose create failed can still be retired safely below.
		mu.Lock()
		for k := range results {
			if results[k].id != "" {
				batchIDs = append(batchIDs, results[k].id)
				allSess = append(allSess, results[k].id)
			}
		}
		mu.Unlock()

		// Retire every batch session and wait for all admitted work to quiesce BEFORE
		// taking the after-snapshot or reading persisted call windows. Without this
		// join, a timed-out session could keep calling the provider and leak attempts
		// into a later batch or past the final report boundary.
		batchErrStrs = append(batchErrStrs, retireSessions(client, srv.URL, l, batchIDs, 30*time.Second)...)
		deltaAfter := l.Metrics().Snapshot()

		// Central model verification for this batch's scope, run over every created
		// session (including those whose task/file proof failed) so drift is never
		// hidden by another proof failure.
		allErrs = append(allErrs, verifyProviderModelsAcross(ctx, l, batchIDs, cfg.OpenRouterModel)...)

		mets, err := aggregateMetrics(ctx, l, batchIDs, deltaBefore, deltaAfter)
		if err != nil {
			reportErrs = append(reportErrs, err.Error())
			codes = append(codes, exitRun)
		}
		// Count completed vs failed sessions ourselves.
		mu.Lock()
		for _, r := range results {
			if r.err == nil {
				mets.SessionsCompleted++
			} else {
				mets.SessionsFailed++
			}
		}
		mu.Unlock()
		mets.Model = cfg.OpenRouterModel

		batchDur := loadreport.DurationMS(batchStart, time.Now())
		batchR := loadreport.Batch{
			Scenario: *scenario, BatchIndex: bi, SessionsRequested: size,
			StartedAt:       batchStart.UTC().Format(time.RFC3339Nano),
			FinishedAt:      time.Now().UTC().Format(time.RFC3339Nano),
			DurationTotalMS: batchDur, Metrics: mets,
		}
		batchesR = append(batchesR, batchR)

		mu.Lock()
		allErrs = append(allErrs, batchErrStrs...)
		mu.Unlock()
	}
	stopSampler()

	// Whole-run totals. Model verification already runs centrally per batch over
	// every created session (including failed ones), so it is not repeated here
	// (would only duplicate error entries for the same sessions).
	totals, err := aggregateMetrics(ctx, l, allSess, metricsBaseline, l.Metrics().Snapshot())
	if err != nil {
		reportErrs = append(reportErrs, err.Error())
		codes = append(codes, exitRun)
	}
	// Count totals completed/failed across all sessions.
	totCompleted, totFailed := 0, 0
	for _, b := range batchesR {
		totCompleted += b.Metrics.SessionsCompleted
		totFailed += b.Metrics.SessionsFailed
	}
	totals.SessionsCompleted = totCompleted
	totals.SessionsFailed = totFailed
	totals.Model = cfg.OpenRouterModel

	// Budget exceeded/refused detection uses the TOTAL actual+estimated cost
	// (the two priced sources), and unknown-cost calls are surfaced explicitly.
	// Budgets are always positive hard limits. If any session failed and a hard
	// cap is reached, the incomplete work is honestly surfaced.
	budgetExceeded := false
	provedCost := totals.ActualCostUSD + totals.EstimatedCostUSD
	if totals.RequestsAttempted >= cfg.LiveMaxRequests {
		budgetExceeded = true
	}
	if provedCost >= cfg.LiveMaxCostUSD {
		budgetExceeded = true
	}
	if totFailed > 0 && budgetExceeded {
		allErrs = append(allErrs, "provider budget refused/exceeded: some sessions could not complete within the hard cap")
		codes = append(codes, exitRun)
	}
	// Unknown-cost accounting that prevents closing the cost proof is a failure.
	if totals.UnknownCostCalls > 0 {
		reportErrs = append(reportErrs, fmt.Sprintf(
			"provider cost accounting is incomplete: %d persisted call(s) have unknown cost and could not be priced (cost proof not fully closed)",
			totals.UnknownCostCalls))
		codes = append(codes, exitRun)
	}

	peakG, peakH, peakR := peak.snapshot()

	// Collect persisted provider calls (for local-overhead latency) and persisted
	// resource samples (for resource aggregation) WHILE the DB is still open —
	// never after Close, and never ignoring a store read error.
	persistedCalls, perr := collectProviderCalls(ctx, l, allSess)
	if perr != nil {
		reportErrs = append(reportErrs, perr.Error())
		codes = append(codes, exitRun)
	}
	pres, rerr := collectPersistedResources(ctx, l, allSess)
	if rerr != nil {
		reportErrs = append(reportErrs, rerr.Error())
		codes = append(codes, exitRun)
	}

	// Stop and join the HTTP server before closing the Lab so no handler can race
	// SQLite shutdown. Capture close-time degradation deltas as part of whole-run
	// totals; a shutdown event/sample loss must not escape the final evidence gate.
	srv.Close()
	beforeClose := l.Metrics().Snapshot()
	closeErr := l.Close()
	afterClose := l.Metrics().Snapshot()
	stop()
	if closeErr != nil {
		codes = append(codes, exitClose)
		reportErrs = append(reportErrs, "lab.Close: "+closeErr.Error())
	}
	if d := afterClose.EventPersistenceFailures - beforeClose.EventPersistenceFailures; d > 0 {
		totals.EventPersistenceFailures += d
	}
	if d := afterClose.ResourceSamplePersistenceFailures - beforeClose.ResourceSamplePersistenceFailures; d > 0 {
		totals.ResourceSamplePersistenceFailures += d
	}
	if afterClose.ProviderCallsTotal != beforeClose.ProviderCallsTotal || afterClose.ProviderCallsInFlight != 0 {
		codes = append(codes, exitRun)
		reportErrs = append(reportErrs, fmt.Sprintf(
			"provider activity crossed the shutdown boundary (calls %d -> %d, in_flight_after=%d); report boundary is not quiescent",
			beforeClose.ProviderCallsTotal, afterClose.ProviderCallsTotal, afterClose.ProviderCallsInFlight))
	}

	// Persistence-degradation accounting: any timeline event or resource sample that
	// could not be durably persisted, including during Close, invalidates the clean
	// evidence claim. Keep the report for diagnosis while returning nonzero.
	if code, diag := persistenceDegradation(totals); code != 0 {
		codes = append(codes, code)
		reportErrs = append(reportErrs, diag)
		fmt.Fprintf(os.Stderr, "subagent-lab-load: %s\n", diag)
	}

	// Steady-state after sample with a bounded settling poll for goroutine-leak
	// detection (no arbitrary fixed sleep), then fail non-zero on a leak.
	after := settleGoroutines(before.goroutines)
	if after.goroutines > before.goroutines+goroutineLeakTolerance {
		codes = append(codes, exitRun)
		reportErrs = append(reportErrs, fmt.Sprintf(
			"goroutine leak detected: %d after full shutdown vs baseline %d (tolerance +%d)",
			after.goroutines, before.goroutines, goroutineLeakTolerance))
	}

	// Auto-created DB cleanup: only auto temp DBs are removed, and only when
	// Lab.Close succeeded (the store is released and its files are no longer in
	// use). On a failed or timed-out Close that explicitly left the store open, NO
	// file is removed; every auto DB file is retained and a secret-free diagnostic
	// note carrying the retained path is recorded in the report/exit diagnostics.
	// An explicit user DB is never handed to the cleanup helper.
	if autoDB {
		cleanupNotes := cleanupAutoDB(cfg.DatabasePath, closeErr)
		for _, n := range cleanupNotes {
			fmt.Fprintf(os.Stderr, "subagent-lab-load: %s\n", n)
			reportErrs = append(reportErrs, n)
		}
		// A failed/timed-out Close already recorded exitClose for the Close
		// failure itself (and its retention notes need no duplicate code), so only a
		// removal-error note on close-success adds a cleanup-exit code here. This
		// guarantees the command never exits 0 while its report carries cleanup
		// errors.
		if closeErr == nil {
			codes = append(codes, cleanupExitCode(closeErr, cleanupNotes))
		}
	}

	finishedAt := time.Now()

	// Resources report: CPU is the run DELTA (after-before), RSS availability is
	// honest (null when /proc is unavailable), and the actual persisted
	// resource_samples are aggregated (sample count + persisted peaks).
	res := buildResources(before, after, peakG, peakH, peakR, pres)

	// Local overhead truth: wall time vs the UNION of real provider busy windows.
	// Overlapping parallel windows are merged (never summed), so the residual is
	// wall minus the union of genuinely-busy provider time. That residual is
	// honestly labeled NON-provider wall (it mixes remote provider scheduling,
	// harness polling, orchestration and local work) — it is NOT pure local Go
	// overhead. IsolatedLocalGoOverheadMS is intentionally null because the local
	// Go driver overhead is not independently isolated from those mixed components.
	wallMS := loadreport.DurationMS(startedAt, finishedAt)
	sumMS := int64(0)
	intervals := make([]loadreport.Interval, 0, len(persistedCalls))
	for _, c := range persistedCalls {
		sumMS += c.FinishedAt.Sub(c.StartedAt).Milliseconds()
		intervals = append(intervals, loadreport.Interval{Start: c.StartedAt, End: c.FinishedAt})
	}
	unionMS := loadreport.UnionTotal(intervals).Milliseconds()
	nonProviderMS := wallMS - unionMS
	if nonProviderMS < 0 {
		nonProviderMS = 0
	}
	localOverhead := loadreport.LocalOverhead{
		ProviderWindowSumMS: sumMS,
		ProviderBusyUnionMS: unionMS,
		NonProviderWallMS:   nonProviderMS,
		// isolated_local_go_overhead_ms is intentionally omitted (null): the local
		// Go driver overhead is not independently isolated from the mixed components
		// combined into NonProviderWallMS.
		IsolatedLocalGoOverheadMS: nil,
		Note: loadreport.NoteJoined(
			"locally-measured wall time vs the UNION of real provider busy windows (overlapping parallel windows merged, never summed). non_provider_wall_ms = wall - provider-busy-union and MIXES remote provider scheduling, harness polling, orchestration and local work; it is NOT a pure local Go driver overhead.", nil),
	}

	// Unproven assumptions stated honestly.
	unproven := []string{
		"lab and driver ran on a single local node/container; no multi-node or Kubernetes scheduling/scaling proof was executed",
		"provider pricing/usage windows are the only cost/latency source; no external billing reconciliation was performed",
		"the internal lab hard budget gate (LiveMaxRequests/LiveMaxCostUSD) enforced the caps; totals reflect what completed under it",
	}
	if !res.LinuxProcAvailable {
		unproven = append(unproven, "Linux /proc unavailable in this environment so RSS/CPU fields are null (not invented zeros)")
	}

	rep := loadreport.Report{
		Scenario:                 *scenario,
		StartedAt:                startedAt.UTC().Format(time.RFC3339Nano),
		FinishedAt:               finishedAt.UTC().Format(time.RFC3339Nano),
		DurationTotalMS:          wallMS,
		Batches:                  batchesR,
		Totals:                   totals,
		Resources:                res,
		LocalOverhead:            localOverhead,
		UnprovenAssumptions:      unproven,
		Errors:                   append(append([]string{}, allErrs...), reportErrs...),
		OrchestratorsRequested:   totalSessions,
		SubagentsPerOrchestrator: *subagents,
	}

	// Atomic report write.
	reportPathVal := *reportPath
	if reportPathVal == "" {
		reportPathVal = filepath.Join(defaultReportDir,
			fmt.Sprintf("subagent-lab-load-%s.json", time.Now().UTC().Format("20060102T150405Z")))
	}
	raw, err := rep.MarshalPretty()
	if err != nil {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: marshal report: %v\n", err)
		return exitReport
	}
	if err := loadreport.WriteFileAtomic(reportPathVal, raw); err != nil {
		fmt.Fprintf(os.Stderr, "subagent-lab-load: write report %s: %v\n", reportPathVal, err)
		return exitReport
	}
	codes = append(codes, exitOK)

	// Compact secret-free final table.
	printTable(rep, reportPathVal)

	// Pick the most severe exit code.
	code := exitOK
	for _, c := range codes {
		if c > code {
			code = c
		}
	}
	if len(allErrs) > 0 && code == exitOK {
		code = exitRun
	}
	return code
}

// closeAutoTemp closes a freshly created auto temp DB file and, when that close
// fails, removes the temp file so it is never silently left behind on disk. The
// close error is the primary failure returned; if the follow-up remove also fails
// (for any reason other than the path already being gone) that cleanup error is
// returned too, so the caller can surface both and stay non-zero instead of
// leaking the path. close and remove are injected so the helper is
// deterministically testable with no real files.
func closeAutoTemp(close func() error, remove func(string) error, name string) (closeErr, cleanupErr error) {
	if err := close(); err != nil {
		closeErr = err
		if rmErr := remove(name); rmErr != nil && !os.IsNotExist(rmErr) {
			cleanupErr = rmErr
		}
	}
	return closeErr, cleanupErr
}

// safeModel renders the model id; models are public identifiers and never
// secrets, but this guards against an empty value.
func safeModel(m string) string {
	if m == "" {
		return "(unset)"
	}
	return m
}

// persistenceDegradation returns, for a run's totals, the exit-code contribution
// and human diagnostic produced when either persistence-degradation counter is
// nonzero. Any timeline event or resource sample that the store could not durably
// persist silently degrades the history and invalidates the run as clean evidence
// (it cannot be verified), so it must drive the run non-zero on exitRun -- the
// report is still emitted for diagnosis. It is a pure helper (no I/O, no provider)
// so it is deterministically unit-testable. It returns the zero exit code and an
// empty diagnostic when both counters are clean (zero).
func persistenceDegradation(totals loadreport.Metrics) (int, string) {
	if totals.EventPersistenceFailures == 0 && totals.ResourceSamplePersistenceFailures == 0 {
		return 0, ""
	}
	return exitRun, fmt.Sprintf(
		"persistence degradation invalidates evidence: %d timeline event(s) and %d resource sample(s) failed to persist (event_persistence_failures / resource_sample_persistence_failures); report kept for diagnosis but this run is NOT verified",
		totals.EventPersistenceFailures, totals.ResourceSamplePersistenceFailures)
}

// globalIndex maps (batch index, session index k) to a global zero-based session
// index across all batches, so IsBackground is deterministic per session and
// independent of how sessions are partitioned into batches.
func globalIndex(batches []int, bi, k int) int {
	acc := 0
	for i := 0; i < bi; i++ {
		acc += batches[i]
	}
	return acc + k
}
