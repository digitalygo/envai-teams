<?php

declare(strict_types=1);

use App\Services\AI\Routing\ProviderScorer;

beforeEach(function (): void {
    $this->scorer = new ProviderScorer;
});

function metrics(array $overrides = []): array
{
    return array_merge([
        'success_count' => 0,
        'failure_count' => 0,
        'sample_count' => 0,
        'recent_latency_ms' => null,
        'total_successes' => 0,
        'total_failures' => 0,
    ], $overrides);
}

it('uses total_successes and total_failures for historical rate distinct from recent counts', function (): void {
    $providerWithAllTimeSuccess = metrics([
        'success_count' => 0,
        'failure_count' => 5,
        'sample_count' => 5,
        'total_successes' => 50,
        'total_failures' => 0,
    ]);

    $providerWithOnlyRecentFailures = metrics([
        'success_count' => 0,
        'failure_count' => 5,
        'sample_count' => 5,
        'total_successes' => 0,
        'total_failures' => 5,
    ]);

    $scoreAllTime = $this->scorer->computeScore($providerWithAllTimeSuccess);
    $scoreRecentOnly = $this->scorer->computeScore($providerWithOnlyRecentFailures);

    expect($scoreAllTime)->toBeGreaterThan($scoreRecentOnly);
});

it('penalizes repeated recent failures below the 10-sample threshold', function (): void {
    $noActivity = metrics([
        'success_count' => 0,
        'failure_count' => 0,
        'sample_count' => 0,
        'total_successes' => 0,
        'total_failures' => 0,
    ]);

    $fiveFailures = metrics([
        'success_count' => 0,
        'failure_count' => 5,
        'sample_count' => 5,
        'total_successes' => 0,
        'total_failures' => 5,
    ]);

    $scoreCold = $this->scorer->computeScore($noActivity);
    $scoreFiveFails = $this->scorer->computeScore($fiveFailures);

    expect($scoreFiveFails)->toBeLessThan($scoreCold);
});

it('does not let failure-only provider outrank a provider with one recent success', function (): void {
    $failureOnly = metrics([
        'success_count' => 0,
        'failure_count' => 5,
        'sample_count' => 5,
        'recent_latency_ms' => null,
        'total_successes' => 0,
        'total_failures' => 5,
    ]);

    $oneSuccessSlow = metrics([
        'success_count' => 1,
        'failure_count' => 0,
        'sample_count' => 1,
        'recent_latency_ms' => 20767.0,
        'total_successes' => 1,
        'total_failures' => 0,
    ]);

    $scoreFailureOnly = $this->scorer->computeScore($failureOnly);
    $scoreOneSuccess = $this->scorer->computeScore($oneSuccessSlow);

    expect($scoreOneSuccess)->toBeGreaterThan($scoreFailureOnly);
});

it('falls back to success_count and failure_count when total keys are missing', function (): void {
    $withTotals = metrics([
        'success_count' => 0,
        'failure_count' => 5,
        'sample_count' => 5,
        'total_successes' => 0,
        'total_failures' => 5,
    ]);

    $withoutTotals = [
        'success_count' => 0,
        'failure_count' => 5,
        'sample_count' => 5,
        'recent_latency_ms' => null,
    ];

    $scoreWith = $this->scorer->computeScore($withTotals);
    $scoreWithout = $this->scorer->computeScore($withoutTotals);

    expect($scoreWith)->toEqual($scoreWithout);
});

it('blends recent rate proportionally as sample count grows toward threshold', function (): void {
    $allFailuresTotal = metrics([
        'success_count' => 0,
        'failure_count' => 3,
        'sample_count' => 3,
        'total_successes' => 0,
        'total_failures' => 3,
    ]);

    $allFailuresMid = metrics([
        'success_count' => 0,
        'failure_count' => 7,
        'sample_count' => 7,
        'total_successes' => 0,
        'total_failures' => 7,
    ]);

    $allFailuresFull = metrics([
        'success_count' => 0,
        'failure_count' => 10,
        'sample_count' => 10,
        'total_successes' => 0,
        'total_failures' => 10,
    ]);

    $score3 = $this->scorer->computeScore($allFailuresTotal);
    $score7 = $this->scorer->computeScore($allFailuresMid);
    $score10 = $this->scorer->computeScore($allFailuresFull);

    expect($score3)->toBeGreaterThan($score7);
    expect($score7)->toBeGreaterThan($score10);
});

it('preserves deterministic cold-start behavior', function (): void {
    $cold = metrics();

    $scoreA = $this->scorer->computeScore($cold);
    $scoreB = $this->scorer->computeScore($cold);

    expect($scoreA)->toEqual($scoreB);
    expect($scoreA)->toBeGreaterThan(0);
});

it('produces scores in valid range', function (): void {
    $scenarios = [
        metrics(['success_count' => 10, 'failure_count' => 0, 'sample_count' => 10, 'recent_latency_ms' => 100.0, 'total_successes' => 100, 'total_failures' => 0]),
        metrics(['success_count' => 0, 'failure_count' => 10, 'sample_count' => 10, 'recent_latency_ms' => null, 'total_successes' => 0, 'total_failures' => 10]),
        metrics(['success_count' => 0, 'failure_count' => 0, 'sample_count' => 0, 'recent_latency_ms' => null, 'total_successes' => 0, 'total_failures' => 0]),
        metrics(['success_count' => 1, 'failure_count' => 0, 'sample_count' => 1, 'recent_latency_ms' => 500.0, 'total_successes' => 1, 'total_failures' => 0]),
    ];

    foreach ($scenarios as $i => $metrics) {
        $score = $this->scorer->computeScore($metrics);

        expect($score)->toBeGreaterThan(0.0, "Scenario {$i}: score {$score} must be > 0");
        expect($score)->toBeLessThanOrEqual(1.0, "Scenario {$i}: score {$score} must be <= 1.0");
    }
});
