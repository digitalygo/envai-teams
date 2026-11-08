<?php

declare(strict_types=1);

use App\Services\Billing\BillingException;
use App\Services\Billing\ModelCostMedianService;
use Closure;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingMedianFixtures;

uses(BillingFixtures::class, BillingMedianFixtures::class);

beforeEach(function (): void {
    config()->set('cache.default', 'array');
    Cache::flush();
});

it('computes exact odd, even, outlier, zero and sub-cent medians', function (): void {
    $tenant = $this->billingMedianTenant();

    foreach (['0.10', '0.20', '0.70'] as $amount) {
        $this->billingMedianSample($tenant, 'model-odd', $amount);
    }

    foreach (['0.10', '0.20', '0.30', '0.70'] as $amount) {
        $this->billingMedianSample($tenant, 'model-even', $amount);
    }

    foreach (['0.10', '0.20', '0.70', '0.80', '99.00'] as $amount) {
        $this->billingMedianSample($tenant, 'model-outlier', $amount);
    }

    foreach (['0', '0', '0'] as $amount) {
        $this->billingMedianSample($tenant, 'model-zero', $amount);
    }

    $this->billingMedianSample($tenant, 'model-precision', '0.000000000001');
    $this->billingMedianSample($tenant, 'model-precision', '0.000000000002');

    $service = app(ModelCostMedianService::class);

    expect($service->medianFor('model-odd'))->toBe('0.200000000000')
        ->and($service->medianFor('model-even'))->toBe('0.250000000000')
        ->and($service->medianFor('model-outlier'))->toBe('0.700000000000')
        ->and($service->medianFor('model-zero'))->toBe('0.000000000000')
        ->and($service->medianFor('model-precision'))->toBe('0.000000000002');
});

it('uses one canonical observation per invocation and never falls back to an older valid sample', function (): void {
    $tenant = $this->billingMedianTenant();

    $this->billingMedianInvocation($tenant, 'model-canonical', [
        'observations' => [
            ['amount' => '0.20', 'key' => 'reported-old', 'observed_at' => '2026-01-01T00:00:00Z'],
            ['amount' => '0.40', 'key' => 'reported-new', 'observed_at' => '2026-01-02T00:00:00Z'],
            ['amount' => '0.10', 'provenance' => 'tariff_calculated', 'key' => 'tariff', 'observed_at' => '2026-01-03T00:00:00Z'],
        ],
    ]);
    $this->billingMedianSample($tenant, 'model-canonical', '0.30');

    $this->billingMedianInvocation($tenant, 'model-invalid-canonical', [
        'observations' => [
            ['amount' => '0.10', 'key' => 'reported-valid', 'observed_at' => '2026-01-01T00:00:00Z'],
            ['amount' => '0.90', 'currency' => 'GBP', 'key' => 'reported-invalid', 'observed_at' => '2026-01-02T00:00:00Z'],
            ['amount' => '0.05', 'provenance' => 'tariff_calculated', 'key' => 'tariff', 'observed_at' => '2026-01-03T00:00:00Z'],
        ],
    ]);
    $this->billingMedianInvocation($tenant, 'model-invalid-canonical', [
        'observations' => [
            ['amount' => null, 'provenance' => 'unknown', 'key' => 'unknown-only'],
        ],
    ]);
    $this->billingMedianSample($tenant, 'model-invalid-canonical', '0.30');

    $service = app(ModelCostMedianService::class);

    expect($service->medianFor('model-canonical'))->toBe('0.350000000000')
        ->and($service->medianFor('model-invalid-canonical'))->toBe('0.300000000000');
});

it('partitions by requested model and excludes unsupported currencies, providers, states and estimates', function (): void {
    $tenant = $this->billingMedianTenant();

    $this->billingMedianSample($tenant, 'model-currency', '10.00', ['currency' => 'GBP']);
    $this->billingMedianSample($tenant, 'model-currency', '20.00', ['currency' => 'GBP']);

    foreach (['0.10', '0.30'] as $amount) {
        $this->billingMedianSample($tenant, 'model-partition', $amount);
    }

    $this->billingMedianSample($tenant, 'model-partition', '0.50', ['status' => 'failed']);
    $this->billingMedianSample($tenant, 'model-partition', '0.70', ['status' => 'cancelled']);
    $this->billingMedianSample($tenant, 'model-partition', '99.00', ['provider' => 'elevenlabs']);
    $this->billingMedianSample($tenant, 'model-partition', '88.00', ['provider' => 'replicate']);
    $this->billingMedianSample($tenant, 'model-partition', '77.00', ['status' => 'running']);
    $this->billingMedianSample($tenant, 'model-partition', '66.00', ['status' => 'prepared']);
    $this->billingMedianSample($tenant, 'model-partition', '0.01', ['provenance' => 'tariff_calculated']);
    $this->billingMedianSample($tenant, 'model-separate', '5.00');

    $service = app(ModelCostMedianService::class);
    $medians = $service->medians();

    expect($service->medianFor('model-currency'))->toBeNull()
        ->and($service->medianFor('model-partition'))->toBe('0.400000000000')
        ->and($service->medianFor('model-separate'))->toBe('5.000000000000')
        ->and($medians)->toHaveKeys(['model-partition', 'model-separate'])
        ->and($medians)->not->toHaveKey('model-currency');

    $this->billingMedianSample($tenant, 'model-currency', '0.30', ['currency' => 'EUR']);

    expect($service->refresh()['model-currency'])->toBe('0.300000000000');
});

it('includes a priced outcome_unknown invocation but excludes an unpriced unknown outcome', function (): void {
    $tenant = $this->billingMedianTenant();

    $this->billingMedianSample($tenant, 'model-outcome-unknown', '0.20', ['status' => 'outcome_unknown']);
    $this->billingMedianSample($tenant, 'model-outcome-unknown', null, ['status' => 'outcome_unknown', 'provenance' => 'unknown']);
    $this->billingMedianSample($tenant, 'model-outcome-unknown-unpriced', null, ['status' => 'outcome_unknown', 'provenance' => 'unknown']);

    $service = app(ModelCostMedianService::class);

    expect($service->medianFor('model-outcome-unknown'))->toBe('0.200000000000')
        ->and($service->medianFor('model-outcome-unknown-unpriced'))->toBeNull();
});

it('rebuilds a cold cache once, refreshes on command and expires after six hours', function (): void {
    $tenant = $this->billingMedianTenant();
    $this->billingMedianSample($tenant, 'model-cache', '0.20');

    $service = app(ModelCostMedianService::class);

    expect(Cache::has($service->cacheKey()))->toBeFalse()
        ->and($service->medianFor('model-cache'))->toBe('0.200000000000')
        ->and(Cache::has($service->cacheKey()))->toBeTrue();

    $this->billingMedianSample($tenant, 'model-cache', '0.80');

    expect($service->medianFor('model-cache'))->toBe('0.200000000000')
        ->and($service->refresh()['model-cache'])->toBe('0.500000000000');

    $this->travel(7)->hours();
    $this->billingMedianSample($tenant, 'model-cache', '3.00');

    expect($service->medianFor('model-cache'))->toBe('0.800000000000');
});

it('returns lazy computed medians but fails strict refresh when cache publication fails', function (Closure $publication): void {
    $tenant = $this->billingMedianTenant();
    $this->billingMedianSample($tenant, 'model-cache-failure', '0.20');
    $writes = 0;
    Cache::shouldReceive('get')->once()->andReturnNull();
    Cache::shouldReceive('put')->twice()->andReturnUsing(function () use (&$writes, $publication): bool {
        $writes++;

        return $publication($writes);
    });
    $service = app(ModelCostMedianService::class);

    expect($service->medians())->toBe(['model-cache-failure' => '0.200000000000']);

    $failure = null;

    try {
        $service->refresh();
    } catch (BillingException $exception) {
        $failure = $exception;
    }

    expect($failure?->errorCode)->toBe('billing_quote_unavailable')
        ->and($failure?->status)->toBe(503)
        ->and($writes)->toBe(2);
})->with([
    'cache put returns false' => [fn (int $write): bool => false],
    'cache put throws' => [fn (int $write): bool => $write === 1 ? false : throw new RuntimeException('cache backend secret')],
]);

it('rebuilds the cold cache when the cached expiry is malformed', function (): void {
    $tenant = $this->billingMedianTenant();
    $this->billingMedianSample($tenant, 'model-cache-malformed-expiry', '0.20');

    $service = app(ModelCostMedianService::class);

    Cache::put($service->cacheKey(), [
        'version' => (int) config('billing.estimation.cache_version'),
        'computed_at' => now()->toIso8601String(),
        'expires_at' => 'not-a-timestamp',
        'medians' => ['model-cache-malformed-expiry' => '9.990000000000'],
    ], now()->addHours(6));

    expect($service->medianFor('model-cache-malformed-expiry'))->toBe('0.200000000000');
});

it('fails closed without caching zero when the history query cannot run', function (): void {
    $original = (string) config('database.default');
    config([
        'database.connections.median_median_failure' => [
            'driver' => 'pgsql',
            'host' => '127.0.0.1',
            'port' => 1,
            'database' => 'median_missing_database',
            'username' => 'median_missing_user',
            'password' => 'median_missing_password',
        ],
        'database.default' => 'median_median_failure',
    ]);
    DB::purge('median_median_failure');
    $failure = null;

    try {
        app(ModelCostMedianService::class)->refresh();
    } catch (BillingException $exception) {
        $failure = $exception;
    } finally {
        config(['database.default' => $original]);
        DB::purge('median_median_failure');
    }

    expect($failure?->errorCode)->toBe('billing_quote_unavailable')
        ->and(Cache::has(app(ModelCostMedianService::class)->cacheKey()))->toBeFalse();
});

it('keeps valid cached entries when another model entry is corrupt', function (): void {
    $tenant = $this->billingMedianTenant();
    $this->billingMedianSample($tenant, 'model-valid', '0.40');

    $service = app(ModelCostMedianService::class);
    $service->refresh();

    Cache::put($service->cacheKey(), [
        'version' => (int) config('billing.estimation.cache_version'),
        'computed_at' => now()->toIso8601String(),
        'expires_at' => now()->addHours(6)->toIso8601String(),
        'medians' => ['model-valid' => '0.400000000000', 'model-broken' => 'not-a-decimal'],
    ], now()->addHours(6));

    expect($service->medianFor('model-valid'))->toBe('0.400000000000')
        ->and($service->medianFor('model-broken'))->toBeNull()
        ->and($service->medianFor('model-absent'))->toBeNull();
});
