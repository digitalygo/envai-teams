<?php

declare(strict_types=1);

use App\Models\BillingReservation;
use App\Models\BillingWallet;
use App\Models\LlmModel;
use App\Models\UsageCostObservation;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Internal\Quote\InvocationQuoteService;
use App\Services\Billing\ModelCostEstimateService;
use App\Services\Billing\ModelCostMedianService;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;
use Tests\Support\BillingMedianConcurrencyWorker;
use Tests\Support\BillingMedianFixtures;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class, BillingMedianFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
    config()->set('cache.default', 'array');
    Cache::flush();
    $this->medianWorkers = [];
    $this->medianInvocationIds = [];
    $this->medianWorkspaceIds = [];
    $this->medianApiKeyIds = [];
    $this->medianProjectIds = [];
    $this->medianCompanyIds = [];
    $this->medianModelIds = [];
    $this->medianAgentDefinitionIds = [];
});

afterEach(function (): void {
    foreach ($this->medianWorkers as $worker) {
        $worker->cleanup();
    }

    try {
        DB::statement('TRUNCATE TABLE billing_transactions, billing_reservations, billing_media_aggregates, billing_notices, billing_webhook_receipts, billing_topups, billing_auto_recharge_settings, billing_spend_periods, billing_spend_limits, billing_wallets RESTART IDENTITY CASCADE');
        Cache::store('database')->flush();
    } catch (Throwable) {
    }

    if ($this->medianWorkspaceIds !== []) {
        DB::table('execution_turn_journal')->whereIn('workspace_id', $this->medianWorkspaceIds)->delete();
        DB::table('ai_usage_scopes')->whereIn('workspace_id', $this->medianWorkspaceIds)->delete();
    }

    if ($this->medianInvocationIds !== []) {
        DB::table('usage_cost_observations')->whereIn('invocation_id', $this->medianInvocationIds)->delete();
        DB::table('ai_invocations')->whereIn('id', $this->medianInvocationIds)->delete();
    }

    if ($this->medianModelIds !== []) {
        DB::table('models')->whereIn('id', $this->medianModelIds)->delete();
    }

    if ($this->medianWorkspaceIds !== []) {
        DB::table('chats')->whereIn('workspace_id', $this->medianWorkspaceIds)->delete();
        DB::table('workspaces')->whereIn('id', $this->medianWorkspaceIds)->delete();
    }

    if ($this->medianApiKeyIds !== []) {
        DB::table('api_keys')->whereIn('id', $this->medianApiKeyIds)->delete();
    }

    if ($this->medianProjectIds !== []) {
        DB::table('teams')->whereIn('project_id', $this->medianProjectIds)->delete();
    }

    if ($this->medianAgentDefinitionIds !== []) {
        DB::table('agent_definitions')->whereIn('id', $this->medianAgentDefinitionIds)->delete();
    }

    if ($this->medianProjectIds !== []) {
        DB::table('projects')->whereIn('id', $this->medianProjectIds)->delete();
    }

    if ($this->medianCompanyIds !== []) {
        DB::table('companies')->whereIn('id', $this->medianCompanyIds)->delete();
    }
});

it('holds the model median instead of the full catalogue window and preserves provider bounds', function (): void {
    $fixture = $this->billingInternalTurn(seedMedian: false);
    $this->billingMedianSample($fixture, $fixture['model']->getKey(), '0.70');

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.700000000000')
        ->assertJsonPath('data.max_tokens', 100)
        ->assertJsonPath('data.max_price.prompt', '1.000000000000')
        ->assertJsonPath('data.max_price.completion', '2.000000000000')
        ->assertJsonPath('data.max_price.request', '0.001000000000');

    expect(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.700000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('1.000000000000');
});

it('falls back to exactly one euro only when no valid median exists and treats corrupt entries as absent', function (): void {
    $fixture = $this->billingInternalLlmFixture('no-history-without-pricing', null);
    $response = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload']);

    $response
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '1.000000000000');
    $document = json_decode((string) $response->getContent(), flags: JSON_THROW_ON_ERROR);

    expect($document->data->max_price)->toBeInstanceOf(stdClass::class)
        ->and(get_object_vars($document->data->max_price))->toBe([])
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('1.000000000000');

    $this->signedBillingPost('/internal/v1/billing/admissions/check', [
        'project_id' => $fixture['project']->getKey(),
        'api_key_id' => $fixture['api_key']->getKey(),
        'workspace_id' => $fixture['workspace']->getKey(),
        'chat_id' => $fixture['chat']->getKey(),
    ])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_wallet_insufficient');

    $other = $this->billingInternalTurn(seedMedian: false);
    Cache::put(app(ModelCostMedianService::class)->cacheKey(), [
        'version' => (int) config('billing.estimation.cache_version'),
        'computed_at' => now()->toIso8601String(),
        'expires_at' => now()->addHours(6)->toIso8601String(),
        'medians' => [$other['model']->getKey() => 'broken'],
    ], now()->addHours(6));

    $this->signedBillingPost('/internal/v1/billing/reservations', $other['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '1.000000000000');
});

it('omits missing, null, malformed and negative catalog rates while reserving the median', function (mixed $pricing): void {
    $fixture = $this->billingInternalLlmFixture('unpriced-model', $pricing);
    $this->billingMedianSample($fixture, $fixture['model']->getKey(), '0.70');
    $response = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload']);

    $response
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.700000000000')
        ->assertJsonPath('data.max_tokens', 100);
    $document = json_decode((string) $response->getContent(), flags: JSON_THROW_ON_ERROR);

    expect($document->data->max_price)->toBeInstanceOf(stdClass::class)
        ->and(get_object_vars($document->data->max_price))->toBe([])
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.700000000000');
})->with([
    'null pricing' => [null],
    'missing rates' => [[]],
    'missing prompt rate' => [['completion' => '2', 'request' => '0']],
    'missing completion rate' => [['prompt' => '1', 'request' => '0']],
    'missing request rate' => [['prompt' => '1', 'completion' => '2']],
    'null rate' => [['prompt' => null, 'completion' => '2', 'request' => '0']],
    'malformed rate' => [['prompt' => 0.000001, 'completion' => '2', 'request' => '0']],
    'negative rate' => [['prompt' => '-1', 'completion' => '2', 'request' => '0']],
    'rate conversion exceeds the supported amount' => [['prompt' => '999999999999999999', 'completion' => '2', 'request' => '0']],
]);

it('quotes an available decisions model with absent request price using the median and fallback holds', function (): void {
    $pricing = ['prompt' => '0.0000001', 'completion' => '0'];
    $architecture = ['output_modalities' => ['decisions']];

    $median = $this->billingInternalLlmFixture('decisions-median', $pricing, ['architecture' => $architecture], seedMedian: false);
    $this->billingMedianSample($median, $median['model']->getKey(), '0.70');

    $medianResponse = $this->signedBillingPost('/internal/v1/billing/reservations', $median['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.700000000000')
        ->assertJsonPath('data.max_tokens', 100);
    $medianDocument = json_decode((string) $medianResponse->getContent(), flags: JSON_THROW_ON_ERROR);

    expect($medianDocument->data->max_price)->toBeInstanceOf(stdClass::class)
        ->and(get_object_vars($medianDocument->data->max_price))->toBe([])
        ->and(BillingWallet::query()->where('company_id', $median['company']->getKey())->value('reserved_amount'))
        ->toBe('0.700000000000');

    $fallback = $this->billingInternalLlmFixture('decisions-fallback', $pricing, ['architecture' => $architecture], seedMedian: false);

    $fallbackResponse = $this->signedBillingPost('/internal/v1/billing/reservations', $fallback['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '1.000000000000')
        ->assertJsonPath('data.max_tokens', 100);
    $fallbackDocument = json_decode((string) $fallbackResponse->getContent(), flags: JSON_THROW_ON_ERROR);

    expect($fallbackDocument->data->max_price)->toBeInstanceOf(stdClass::class)
        ->and(get_object_vars($fallbackDocument->data->max_price))->toBe([])
        ->and(BillingWallet::query()->where('company_id', $fallback['company']->getKey())->value('reserved_amount'))
        ->toBe('1.000000000000');
});

it('falls back to the configured completion cap only for a null catalog limit and clips it to context', function (int $contextLength, int $expected): void {
    $fixture = $this->billingInternalLlmFixture('null-completion-limit', [
        'prompt' => '0.000001',
        'completion' => '0.000002',
        'request' => '0.001',
    ], ['context_length' => $contextLength, 'max_completion_tokens' => null]);
    $this->billingMedianSample($fixture, $fixture['model']->getKey(), '0.70');

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_tokens', $expected)
        ->assertJsonPath('data.max_amount', '0.700000000000');
})->with([
    'configured cap below context' => [8192, 4096],
    'context clips configured cap' => [3000, 3000],
]);

it('rejects invalid non-null completion limits and invalid context bounds', function (array $modelOverrides): void {
    $fixture = $this->billingInternalLlmFixture('invalid-technical-bound', [
        'prompt' => '0.000001',
        'completion' => '0.000002',
        'request' => '0.001',
    ], $modelOverrides);

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(503)
        ->assertJsonPath('error.code', 'billing_quote_unavailable');

    expect(BillingReservation::query()->count())->toBe(0);
})->with([
    'zero completion limit' => [['max_completion_tokens' => 0]],
    'negative completion limit' => [['max_completion_tokens' => -1]],
    'missing context' => [['context_length' => null]],
    'zero context' => [['context_length' => 0]],
]);

it('keeps a known zero median at the technical minimum hold and never charges it', function (): void {
    $fixture = $this->billingInternalTurn(seedMedian: false);
    $this->billingMedianSample($fixture, $fixture['model']->getKey(), '0');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.000000000001');
    $reservationId = $reserved->json('data.reservation_id');
    $zero = $this->billingObservation($fixture['invocation'], '0', 'USD', 'provider_reported', 'actual-zero');

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $zero->getKey()],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    expect(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('1.000000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.000000000000');
});

it('settles an actual cost above the hold, releases it, and blocks the next admission', function (): void {
    $fixture = $this->billingInternalTurn(seedMedian: false);
    $this->billingMedianSample($fixture, $fixture['model']->getKey(), '0.70');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.700000000000');
    $reservationId = $reserved->json('data.reservation_id');
    $actual = $this->billingObservation($fixture['invocation'], '50.000000000000', 'USD', 'provider_reported', 'actual-above');

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $actual->getKey()],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    expect(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('-49.000000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.000000000000');

    $this->signedBillingPost('/internal/v1/billing/admissions/check', [
        'project_id' => $fixture['project']->getKey(),
        'api_key_id' => $fixture['api_key']->getKey(),
        'workspace_id' => $fixture['workspace']->getKey(),
        'chat_id' => $fixture['chat']->getKey(),
    ])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_wallet_insufficient')
        ->assertJsonPath('error.details.notice.reason', 'credit_exhausted');
});

it('settles an actual cost below the hold at the provider numeric value and allows the next admission', function (): void {
    $fixture = $this->billingInternalTurn(seedMedian: false);
    $this->billingMedianSample($fixture, $fixture['model']->getKey(), '0.70');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.700000000000');
    $reservationId = $reserved->json('data.reservation_id');
    $actual = $this->billingObservation($fixture['invocation'], '0.003000000000', 'USD', 'provider_reported', 'actual-below');

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $actual->getKey()],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'settled');

    expect(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('0.997000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.000000000000');

    $this->signedBillingPost('/internal/v1/billing/admissions/check', [
        'project_id' => $fixture['project']->getKey(),
        'api_key_id' => $fixture['api_key']->getKey(),
        'workspace_id' => $fixture['workspace']->getKey(),
        'chat_id' => $fixture['chat']->getKey(),
    ])
        ->assertSuccessful()
        ->assertJsonPath('data.allowed', true);
});

it('never charges the median or fallback for an unknown settlement', function (): void {
    $fixture = $this->billingInternalTurn(seedMedian: false);
    $this->billingMedianSample($fixture, $fixture['model']->getKey(), '0.70');

    $reserved = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful();
    $reservationId = $reserved->json('data.reservation_id');

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        $fixture['payload'],
    )
        ->assertSuccessful()
        ->assertJsonPath('data.status', 'unknown');

    expect(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))
        ->toBe('1.000000000000')
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.700000000000')
        ->and(BillingReservation::query()->whereKey($reservationId)->value('settled_amount'))
        ->toBeNull();
});

it('denies by project then key cap and freezes the original hold when the median changes', function (): void {
    $fixture = $this->billingInternalTurn(seedMedian: false);
    $this->billingMedianSample($fixture, $fixture['model']->getKey(), '0.70');
    $admin = $this->billingAdmin($fixture['company']);
    $ledger = app(BillingLedger::class);
    $projectId = (string) $fixture['project']->getKey();
    $apiKeyId = (string) $fixture['api_key']->getKey();

    $ledger->setLimit($projectId, null, '0.60', null, $admin);

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_project_limit_reached');

    $ledger->setLimit($projectId, null, null, null, $admin);
    $ledger->setLimit($projectId, $apiKeyId, '0.60', null, $admin);

    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertStatus(402)
        ->assertJsonPath('error.code', 'billing_api_key_limit_reached');

    $ledger->setLimit($projectId, $apiKeyId, '0.70', null, $admin);

    $first = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.700000000000');

    $this->billingMedianSample($fixture, $fixture['model']->getKey(), '2.00');
    app(ModelCostMedianService::class)->refresh();

    $second = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.700000000000');

    expect($second->json('data.reservation_id'))->toBe($first->json('data.reservation_id'))
        ->and(BillingReservation::query()->count())->toBe(1)
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.700000000000');
});

it('keeps the original hold on retry even after the median history is reset', function (): void {
    $fixture = $this->billingInternalTurn(seedMedian: false);
    $this->billingMedianSample($fixture, $fixture['model']->getKey(), '0.70');

    $first = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.700000000000');

    UsageCostObservation::query()->delete();
    app(ModelCostMedianService::class)->refresh();

    $second = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.700000000000');

    expect($second->json('data.reservation_id'))->toBe($first->json('data.reservation_id'))
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.700000000000');
});

it('serializes two same-invocation internal retries into the original hold without a conflict', function (): void {
    $fixture = $this->billingInternalTurn(seedMedian: false);
    $this->medianCompanyIds[] = (string) $fixture['company']->getKey();
    $this->medianProjectIds[] = (string) $fixture['project']->getKey();
    $this->medianApiKeyIds[] = (string) $fixture['api_key']->getKey();
    $this->medianWorkspaceIds[] = (string) $fixture['workspace']->getKey();
    $this->medianInvocationIds[] = (string) $fixture['invocation']->getKey();
    $this->medianModelIds[] = (string) $fixture['model']->getKey();
    $this->medianAgentDefinitionIds[] = (string) $fixture['team']->orchestrator_id;
    $sample = $this->billingMedianSample($fixture, $fixture['model']->getKey(), '0.70');
    $this->medianInvocationIds[] = (string) $sample->getKey();
    Cache::store('database')->forget(app(ModelCostMedianService::class)->cacheKey());

    $workers = [
        BillingMedianConcurrencyWorker::start([['payload' => $fixture['payload']]]),
        BillingMedianConcurrencyWorker::start([['payload' => $fixture['payload']]]),
    ];
    $this->medianWorkers = $workers;

    DB::connection()->commit();

    foreach ($workers as $worker) {
        $worker->waitUntilReady();
    }

    foreach ($workers as $worker) {
        $worker->release();
    }

    $results = array_merge(...array_map(fn (BillingMedianConcurrencyWorker $worker): array => $worker->results(), $workers));

    expect($results)->toHaveCount(2)
        ->and(array_column($results, 'ok'))->toBe([true, true])
        ->and(array_unique(array_column($results, 'id')))->toHaveCount(1)
        ->and(BillingReservation::query()->count())->toBe(1)
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('reserved_amount'))
        ->toBe('0.700000000000');
});

it('serializes one hundred median hold attempts across two worker processes into one funded reservation', function (): void {
    $tenant = $this->billingMedianTenant();
    $this->medianCompanyIds[] = (string) $tenant['company']->getKey();
    $this->medianProjectIds[] = (string) $tenant['project']->getKey();
    $this->medianApiKeyIds[] = (string) $tenant['api_key']->getKey();
    $this->medianWorkspaceIds[] = (string) $tenant['workspace']->getKey();
    $modelId = 'model-c-'.(string) Str::ulid();
    LlmModel::factory()->create([
        'id' => $modelId,
        'provider' => 'openrouter',
        'context_length' => 1000,
        'max_completion_tokens' => 100,
        'pricing' => ['prompt' => '0.000001', 'completion' => '0.000002', 'request' => '0.001'],
    ]);
    $this->medianModelIds[] = $modelId;
    $sample = $this->billingMedianSample($tenant, $modelId, '0.70');
    $this->medianInvocationIds[] = (string) $sample->getKey();
    Cache::store('database')->forget(app(ModelCostMedianService::class)->cacheKey());
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($tenant['company'], '1.00'));

    $attempts = [];

    for ($index = 1; $index <= 100; $index++) {
        $turnId = 'tmc_'.$index.'_'.(string) Str::ulid();
        $invocation = $this->billingInvocation(
            $tenant['project'],
            $tenant['api_key'],
            $tenant['workspace'],
            $turnId,
            ['requested_model' => $modelId],
        );
        $this->medianInvocationIds[] = (string) $invocation->getKey();
        $attempts[] = [
            'company_id' => (string) $tenant['company']->getKey(),
            'project_id' => (string) $tenant['project']->getKey(),
            'api_key_id' => (string) $tenant['api_key']->getKey(),
            'workspace_id' => (string) $tenant['workspace']->getKey(),
            'turn_id' => $turnId,
            'invocation_id' => (string) $invocation->getKey(),
            'owner_token' => (string) $invocation->owner_token,
            'idempotency_key' => 'reserve:median:'.$index,
        ];
    }

    $workers = [
        BillingMedianConcurrencyWorker::start(array_slice($attempts, 0, 50)),
        BillingMedianConcurrencyWorker::start(array_slice($attempts, 50)),
    ];
    $this->medianWorkers = $workers;

    DB::connection()->commit();

    foreach ($workers as $worker) {
        $worker->waitUntilReady();
    }

    foreach ($workers as $worker) {
        $worker->release();
    }

    $results = array_merge(...array_map(fn (BillingMedianConcurrencyWorker $worker): array => $worker->results(), $workers));
    $successes = array_values(array_filter($results, fn (array $result): bool => $result['ok'] === true));
    $failures = array_values(array_filter($results, fn (array $result): bool => $result['ok'] === false));

    expect($successes)->toHaveCount(1)
        ->and($failures)->toHaveCount(99)
        ->and(array_unique(array_column($failures, 'code')))->toBe(['billing_wallet_insufficient'])
        ->and(BillingReservation::query()->count())->toBe(1)
        ->and(BillingReservation::query()->value('max_amount'))->toBe('0.700000000000')
        ->and(BillingWallet::query()->where('company_id', $tenant['company']->getKey())->value('reserved_amount'))
        ->toBe('0.700000000000')
        ->and(app(BillingLedger::class)->walletSnapshot((string) $tenant['company']->getKey())->available)
        ->toBe('0.300000000000');
});

it('uses only the selected reasoning P95 for a catalog managed model at ten samples', function (): void {
    $fixture = $this->billingInternalTurn(seedMedian: false);
    $fixture['model']->forceFill([
        'catalog_metadata' => [
            'revision' => str_repeat('b', 40),
            'routing_only' => ['example'],
            'rates_per_million' => ['prompt' => '1', 'completion' => '3'],
        ],
    ])->save();
    $fixture['invocation']->forceFill(['metadata' => [
        ...$fixture['invocation']->metadata,
        'reasoning_effort' => 'low',
    ]])->save();

    $model = $fixture['model']->getKey();

    foreach (range(1, 10) as $amount) {
        $high = $this->billingMedianSample($fixture, $model, '0.75');
        $high->forceFill(['metadata' => ['reasoning_effort' => 'high']])->save();

        if ($amount < 10) {
            $low = $this->billingMedianSample($fixture, $model, '0.0'.$amount);
            $low->forceFill(['metadata' => ['reasoning_effort' => 'low']])->save();
        }
    }

    $estimate = app(ModelCostEstimateService::class);
    $initial = $estimate->refresh()[$model];
    config()->set('billing.estimation.fallback_hold', '0.80');

    expect($initial['aggregate']['status'])->toBe('available')
        ->and($initial['by_reasoning']['low'])->toBe(['status' => 'insufficient_data'])
        ->and($initial['by_reasoning']['high']['p95'])->toBe('0.750000000000')
        ->and(app(InvocationQuoteService::class)->quote($fixture['invocation'])->maximumAmount)->toBe('0.800000000000');

    $this->billingMedianSample($fixture, $model, '0.11')->forceFill(['metadata' => ['reasoning_effort' => 'low']])->save();
    $observed = $estimate->refresh()[$model]['by_reasoning']['low'];

    expect($observed['status'])->toBe('available')
        ->and($observed['p25'])->toBe('0.030000000000')
        ->and($observed['p75'])->toBe('0.080000000000')
        ->and($observed['p95'])->toBe('0.110000000000');

    $response = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '0.110000000000');

    expect(get_object_vars(json_decode((string) $response->getContent(), flags: JSON_THROW_ON_ERROR)->data->max_price))->toBe([]);
});

it('freezes the catalog revision and charges exact rates only when OpenRouter bills', function (string $upstream, array $units, string $debit, string $balance): void {
    $fixture = $this->billingInternalTurn(seedMedian: false);
    $fixture['model']->forceFill([
        'catalog_metadata' => [
            'revision' => str_repeat('a', 40),
            'routing_only' => ['example'],
            'rates_per_million' => [
                'prompt' => '1000000',
                'completion' => '2000000',
                'input_cache_read' => '100000',
                'input_cache_write' => '400000',
            ],
        ],
    ])->save();

    $reservationId = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])
        ->assertSuccessful()
        ->assertJsonPath('data.max_amount', '1.000000000000')
        ->json('data.reservation_id');

    expect($fixture['invocation']->refresh()->metadata['billing_tariff']['revision'])->toBe(str_repeat('a', 40));

    $fixture['model']->forceFill([
        'catalog_metadata' => [
            'revision' => str_repeat('b', 40),
            'routing_only' => ['example'],
            'rates_per_million' => ['prompt' => '0', 'completion' => '0'],
        ],
    ])->save();

    $observed = $this->billingObservation($fixture['invocation'], $upstream, 'USD', 'provider_reported', 'actual-catalog');
    $observed->forceFill(['units' => $units])->save();

    $this->signedBillingPost(
        '/internal/v1/billing/reservations/'.$reservationId.'/settle',
        [...$fixture['payload'], 'observation_id' => (string) $observed->getKey()],
    )->assertSuccessful()->assertJsonPath('data.status', 'settled');

    $record = BillingReservation::query()->findOrFail($reservationId);
    expect($record->settled_amount)->toBe($debit)
        ->and($record->source_amount)->toBe($upstream)
        ->and($record->source_currency)->toBe('USD')
        ->and($observed->refresh()->amount)->toBe($upstream)
        ->and(BillingWallet::query()->where('company_id', $fixture['company']->getKey())->value('balance_amount'))->toBe($balance);
})->with([
    'positive upstream charges exact frozen rates including cached reads and writes' => [
        '0.010000000000',
        ['input_tokens' => 4, 'output_tokens' => 1, 'cached_read_tokens' => 1, 'cached_write_tokens' => 1],
        '4.500000000000',
        '-3.500000000000',
    ],
    'zero upstream does not charge, even with usable rates' => [
        '0.000000000000',
        ['input_tokens' => 4, 'output_tokens' => 1, 'cached_read_tokens' => 1, 'cached_write_tokens' => 1],
        '0.000000000000',
        '1.000000000000',
    ],
    'incomplete usage falls back to original upstream amount' => [
        '0.010000000000',
        ['input_tokens' => 4, 'output_tokens' => 1, 'cached_read_tokens' => 1],
        '0.010000000000',
        '0.990000000000',
    ],
]);
