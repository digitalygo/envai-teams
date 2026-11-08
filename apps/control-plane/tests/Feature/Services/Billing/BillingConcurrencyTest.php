<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Services\Billing\BillingLedger;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\BillingConcurrencyWorker;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
    $this->invocationIds = [];
    $this->workspaceIds = [];
    $this->apiKeyIds = [];
    $this->projectIds = [];
    $this->companyIds = [];
    $this->workers = [];
});

afterEach(function (): void {
    foreach ($this->workers as $worker) {
        $worker->cleanup();
    }

    try {
        DB::statement('TRUNCATE TABLE billing_transactions, billing_reservations, billing_media_aggregates, billing_notices, billing_webhook_receipts, billing_topups, billing_auto_recharge_settings, billing_spend_periods, billing_spend_limits, billing_wallets RESTART IDENTITY CASCADE');
    } catch (Throwable) {
    }

    if ($this->invocationIds !== []) {
        DB::table('ai_invocations')->whereIn('id', $this->invocationIds)->delete();
    }

    if ($this->workspaceIds !== []) {
        DB::table('workspaces')->whereIn('id', $this->workspaceIds)->delete();
    }

    if ($this->apiKeyIds !== []) {
        DB::table('api_keys')->whereIn('id', $this->apiKeyIds)->delete();
    }

    if ($this->projectIds !== []) {
        DB::table('projects')->whereIn('id', $this->projectIds)->delete();
    }

    if ($this->companyIds !== []) {
        DB::table('companies')->whereIn('id', $this->companyIds)->delete();
    }
});

it('serializes two wallet reservations so only one can take the scarce balance', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $this->companyIds[] = (string) $company->getKey();
    $this->projectIds[] = (string) $project->getKey();
    $this->apiKeyIds[] = (string) $apiKey->getKey();
    $this->workspaceIds[] = (string) $workspace->getKey();

    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $workers = [];

    foreach ([1, 2] as $number) {
        $turnId = 'turn_conc_'.$number.'_'.(string) Str::ulid();
        $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
        $this->invocationIds[] = (string) $invocation->getKey();

        $workers[] = BillingConcurrencyWorker::start([
            'company_id' => (string) $company->getKey(),
            'project_id' => (string) $project->getKey(),
            'api_key_id' => (string) $apiKey->getKey(),
            'workspace_id' => (string) $workspace->getKey(),
            'turn_id' => $turnId,
            'invocation_id' => (string) $invocation->getKey(),
            'owner_token' => (string) $invocation->owner_token,
            'max_amount' => '0.600',
            'idempotency_key' => 'reserve:conc:'.$number,
        ]);
    }

    $this->workers = $workers;

    DB::connection()->commit();

    foreach ($workers as $worker) {
        $worker->waitUntilReady();
    }

    foreach ($workers as $worker) {
        $worker->release();
    }

    $results = array_map(fn (BillingConcurrencyWorker $worker): array => $worker->result(), $workers);
    $successes = array_values(array_filter($results, fn (array $result): bool => $result['ok'] === true));
    $failures = array_values(array_filter($results, fn (array $result): bool => $result['ok'] === false));

    expect($successes)->toHaveCount(1)
        ->and($failures)->toHaveCount(1)
        ->and($failures[0]['code'])->toBe('billing_wallet_insufficient')
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.600000000000')
        ->and($ledger->walletSnapshot((string) $company->getKey())->available)->toBe('0.400000000000')
        ->and(BillingReservation::query()->count())->toBe(1);
});
