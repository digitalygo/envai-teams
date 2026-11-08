<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Models\BillingTransaction;
use App\Models\BillingWallet;
use App\Services\Billing\BillingException;
use App\Services\Billing\ModelCostMedianService;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingMedianFixtures;

uses(BillingFixtures::class, BillingMedianFixtures::class);

beforeEach(function (): void {
    config()->set('cache.default', 'array');
    Cache::flush();
});

it('refreshes the shared median cache without a payer, ledger write or provider call', function (): void {
    $tenant = $this->billingMedianTenant();
    $this->billingMedianSample($tenant, 'model-command', '0.20');
    $this->billingMedianSample($tenant, 'model-command', '0.80');

    $this->artisan('billing:compute-model-medians')->assertExitCode(0);

    $service = app(ModelCostMedianService::class);
    $cached = Cache::get($service->cacheKey());

    expect($cached['medians']['model-command'])->toBe('0.500000000000')
        ->and($cached['version'])->toBe((int) config('billing.estimation.cache_version'))
        ->and(strtotime((string) $cached['expires_at']))->toBeGreaterThan(time() + 5 * 3600);

    $this->billingMedianSample($tenant, 'model-command', '3.00');

    $this->artisan('billing:compute-model-medians')->assertExitCode(0);

    expect(Cache::get($service->cacheKey())['medians']['model-command'])->toBe('0.800000000000')
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(BillingWallet::query()->count())->toBe(0)
        ->and(BillingTransaction::query()->count())->toBe(0);
});

it('fails with a safe class and never claims cached publication when the history query cannot run', function (): void {
    $original = (string) config('database.default');
    config([
        'database.connections.median_command_failure' => [
            'driver' => 'pgsql',
            'host' => '127.0.0.1',
            'port' => 1,
            'database' => 'median_command_missing_database',
            'username' => 'median_command_missing_user',
            'password' => 'median_command_missing_password',
        ],
        'database.default' => 'median_command_failure',
    ]);
    DB::purge('median_command_failure');

    try {
        $this->artisan('billing:compute-model-medians')
            ->expectsOutputToContain(BillingException::class)
            ->doesntExpectOutputToContain('cached')
            ->doesntExpectOutputToContain('median_command_missing_password')
            ->assertExitCode(1);
    } finally {
        config(['database.default' => $original]);
        DB::purge('median_command_failure');
    }

    expect(Cache::has(app(ModelCostMedianService::class)->cacheKey()))->toBeFalse();
});
