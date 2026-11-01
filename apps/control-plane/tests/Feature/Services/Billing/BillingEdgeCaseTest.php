<?php

declare(strict_types=1);

use App\Models\BillingMediaAggregate;
use App\Models\BillingReservation;
use App\Models\BillingTopup;
use App\Models\BillingTransaction;
use App\Models\Chat;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Workspace;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\NoticeRequest;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSource;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('checks admission without writing a reservation', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $context = $this->billingContext($company, $project, $apiKey, $workspace, $turnId);
    $source = $this->billingSource($invocation);

    $allowed = $ledger->checkAdmission($context, $source, '0.500');
    $denied = $ledger->checkAdmission($context, $source, '2.000');

    expect($allowed->allowed)->toBeTrue()
        ->and($allowed->available)->toBe('1.000000000000')
        ->and($denied->allowed)->toBeFalse()
        ->and($denied->reason)->toBe('billing_wallet_insufficient')
        ->and(BillingReservation::query()->count())->toBe(0);

    $admin = $this->billingAdmin($company);
    $ledger->setLimit((string) $project->getKey(), null, '0.100', null, $admin);

    expect($ledger->checkAdmission($context, $source, '0.200')->reason)->toBe('billing_project_limit_reached');

    $ledger->setLimit((string) $project->getKey(), null, null, null, $admin);
    $ledger->setLimit((string) $project->getKey(), (string) $apiKey->getKey(), '0.100', null, $admin);

    expect($ledger->checkAdmission($context, $source, '0.200')->reason)->toBe('billing_api_key_limit_reached');

    config()->set('billing.enabled', false);

    expect($ledger->checkAdmission($context, $source, '0.100')->reason)->toBe('billing_disabled');
});

it('admits a pre-turn context without creating any record', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $project->getKey()]);
    $context = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        (string) $workspace->getKey(),
        (string) $chat->getKey(),
        null,
        'chat',
        (string) $chat->getKey(),
    );

    $allowed = $ledger->checkContextAdmission($context, '0.100');
    $denied = $ledger->checkContextAdmission($context, '2.000');

    expect($allowed->allowed)->toBeTrue()
        ->and($allowed->available)->toBe('1.000000000000')
        ->and($denied->allowed)->toBeFalse()
        ->and($denied->reason)->toBe('billing_wallet_insufficient')
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(DB::table('ai_invocations')->count())->toBe(0)
        ->and(DB::table('execution_turn_journal')->count())->toBe(0)
        ->and(DB::table('completions')->count())->toBe(0);

    [$otherProject] = $this->billingProject($company);
    $foreignProjectContext = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        (string) Workspace::query()->where('project_id', $otherProject->getKey())->firstOrFail()->getKey(),
        null,
        null,
        'chat',
        (string) $chat->getKey(),
    );

    expect($this->billingException(fn (): mixed => $ledger->checkContextAdmission($foreignProjectContext, '0.100'))->errorCode)
        ->toBe('billing_context_mismatch');

    $otherWorkspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
    $foreignChat = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        (string) $otherWorkspace->getKey(),
        (string) $chat->getKey(),
        null,
        'chat',
        (string) $chat->getKey(),
    );

    expect($this->billingException(fn (): mixed => $ledger->checkContextAdmission($foreignChat, '0.100'))->errorCode)
        ->toBe('billing_context_mismatch');

    $wrongCompany = $this->billingCompany();
    $orphan = new ReservationContext(
        (string) $wrongCompany->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        (string) $workspace->getKey(),
        null,
        null,
        'chat',
        (string) $chat->getKey(),
    );

    expect($this->billingException(fn (): mixed => $ledger->checkContextAdmission($orphan, '0.100'))->errorCode)
        ->toBe('billing_context_mismatch');

    $apiKey->forceFill(['revoked_at' => now()])->save();

    expect($this->billingException(fn (): mixed => $ledger->checkContextAdmission($context, '0.100'))->errorCode)
        ->toBe('billing_api_key_not_found');

    config()->set('billing.enabled', false);

    expect($ledger->checkContextAdmission($context, '0.100')->reason)->toBe('billing_disabled');
});

it('fails closed on unbound source details', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $wrongOwner = new ReservationSource('ai_invocation', (string) $invocation->getKey(), 'wrong-owner', null, null);
    $context = $this->billingContext($company, $project, $apiKey, $workspace, $turnId);

    expect($this->billingException(fn (): mixed => $ledger->reserve($context, $wrongOwner, '0.005'))->errorCode)
        ->toBe('billing_source_mismatch');

    $wrongOrigin = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        (string) $workspace->getKey(),
        null,
        'other_turn',
        'turn',
        'other_turn',
    );

    expect($this->billingException(fn (): mixed => $ledger->reserve($wrongOrigin, $this->billingSource($invocation), '0.005'))->errorCode)
        ->toBe('billing_source_mismatch');

    $expired = ImageGenerationRequestRecord::factory()->expired()->create([
        'project_id' => (string) $project->getKey(),
        'api_key_id' => (string) $apiKey->getKey(),
        'status' => GenerationStatus::Accepted,
    ]);

    expect($this->billingException(fn (): mixed => $ledger->reserve(
        $context,
        new ReservationSource('media_generation', (string) $expired->getKey(), null, null, null),
        '0.005',
    ))->errorCode)->toBe('billing_source_expired');

    $terminal = $this->mediaRequest($project, $apiKey);
    $terminal->forceFill(['status' => GenerationStatus::Succeeded])->save();

    expect($this->billingException(fn (): mixed => $ledger->reserve(
        $context,
        new ReservationSource('media_generation', (string) $terminal->getKey(), null, null, null),
        '0.005',
    ))->errorCode)->toBe('billing_source_terminal');
});

it('binds a turn source to a persisted claim and fence', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $project->getKey()]);

    DB::table('execution_turn_journal')->insert([
        'turn_id' => $turnId,
        'project_id' => (string) $project->getKey(),
        'api_key_id' => (string) $apiKey->getKey(),
        'actor_user_id' => null,
        'chat_id' => (string) $chat->getKey(),
        'workspace_id' => (string) $workspace->getKey(),
        'team_id' => (string) $chat->team_id,
        'status' => 'running',
        'claim_token' => 'claim-1',
        'fence' => 2,
        'lease_expires_at' => now()->addMinutes(5),
        'started_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $context = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        (string) $workspace->getKey(),
        (string) $chat->getKey(),
        $turnId,
        'turn',
        $turnId,
    );
    $source = new ReservationSource('ai_invocation', (string) $invocation->getKey(), (string) $invocation->owner_token, 'claim-1', 2);

    $reservation = $ledger->reserve($context, $source, '0.005');

    expect($reservation->status)->toBe(BillingReservation::STATUS_HELD);

    $wrongFence = new ReservationSource('ai_invocation', (string) $invocation->getKey(), (string) $invocation->owner_token, 'claim-1', 3);

    expect($this->billingException(fn (): mixed => $ledger->reserve($context, $wrongFence, '0.005'))->errorCode)
        ->toBe('billing_source_unbound');
});

it('requires a live lease and exact scope for a provided turn claim', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $project->getKey()]);

    DB::table('execution_turn_journal')->insert([
        'turn_id' => $turnId,
        'project_id' => (string) $project->getKey(),
        'api_key_id' => (string) $apiKey->getKey(),
        'actor_user_id' => null,
        'chat_id' => (string) $chat->getKey(),
        'workspace_id' => (string) $workspace->getKey(),
        'team_id' => (string) $chat->team_id,
        'status' => 'running',
        'claim_token' => 'claim-live',
        'fence' => 1,
        'lease_expires_at' => now()->addMinutes(5),
        'started_at' => now(),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $context = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        (string) $workspace->getKey(),
        (string) $chat->getKey(),
        $turnId,
        'turn',
        $turnId,
    );
    $source = new ReservationSource('ai_invocation', (string) $invocation->getKey(), (string) $invocation->owner_token, 'claim-live', 1);

    expect($ledger->reserve($context, $source, '0.005')->status)->toBe(BillingReservation::STATUS_HELD);

    DB::table('execution_turn_journal')->where('turn_id', $turnId)->update(['lease_expires_at' => now()->subSecond()]);

    expect($this->billingException(fn (): mixed => $ledger->reserve($context, $source, '0.005'))->errorCode)
        ->toBe('billing_source_unbound');

    DB::table('execution_turn_journal')->where('turn_id', $turnId)->update(['lease_expires_at' => now()->addMinutes(5)]);

    $otherWorkspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
    $foreignContext = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        (string) $otherWorkspace->getKey(),
        (string) $chat->getKey(),
        $turnId,
        'turn',
        $turnId,
    );

    expect($this->billingException(fn (): mixed => $ledger->reserve($foreignContext, $source, '0.005'))->errorCode)
        ->toBe('billing_source_mismatch');

    $otherChat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $project->getKey()]);
    $foreignChatContext = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        (string) $workspace->getKey(),
        (string) $otherChat->getKey(),
        $turnId,
        'turn',
        $turnId,
    );

    expect($this->billingException(fn (): mixed => $ledger->reserve($foreignChatContext, $source, '0.005'))->errorCode)
        ->toBe('billing_source_unbound');
});

it('binds a wiki operation claim like the recorder scope check', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $operationId = 'wop_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $operationId, [
        'origin_type' => 'wiki_operation',
        'origin_id' => $operationId,
    ]);

    DB::table('wiki_operations')->insert([
        'id' => $operationId,
        'project_id' => (string) $project->getKey(),
        'api_key_id' => (string) $apiKey->getKey(),
        'workspace_id' => (string) $workspace->getKey(),
        'actor_user_id' => null,
        'kind' => 'inbox',
        'status' => 'running',
        'queue_sequence' => 1,
        'idempotency_key' => 'wiki:'.$operationId,
        'payload_hash' => hash('sha256', $operationId),
        'webhook_url' => 'https://wiki.internal/hook',
        'phase' => 'inbox',
        'claim_token' => 'wclaim-1',
        'fence' => 3,
        'lease_expires_at' => now()->addMinutes(5),
        'created_at' => now(),
        'updated_at' => now(),
    ]);

    $context = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        (string) $workspace->getKey(),
        null,
        null,
        'wiki_operation',
        $operationId,
    );
    $source = new ReservationSource('ai_invocation', (string) $invocation->getKey(), (string) $invocation->owner_token, 'wclaim-1', 3);

    expect($ledger->reserve($context, $source, '0.005')->status)->toBe(BillingReservation::STATUS_HELD);

    $wrongFence = new ReservationSource('ai_invocation', (string) $invocation->getKey(), (string) $invocation->owner_token, 'wclaim-1', 4);

    expect($this->billingException(fn (): mixed => $ledger->reserve($context, $wrongFence, '0.005'))->errorCode)
        ->toBe('billing_source_unbound');

    DB::table('wiki_operations')->where('id', $operationId)->update(['status' => 'completed']);

    expect($this->billingException(fn (): mixed => $ledger->reserve($context, $source, '0.005'))->errorCode)
        ->toBe('billing_source_unbound');
});

it('keeps ownerless prepared invocations local and rejects an ownerless external invocation', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $external = $this->billingInvocation($project, $apiKey, $workspace, $turnId);

    expect($this->billingException(fn (): mixed => $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        new ReservationSource('ai_invocation', (string) $external->getKey(), null, null, null),
        '0.005',
    ))->errorCode)->toBe('billing_source_unbound');

    $localTurnId = 'turn_'.(string) Str::ulid();
    $prepared = $this->billingInvocation($project, $apiKey, $workspace, $localTurnId, ['owner_token' => null]);
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $localTurnId),
        new ReservationSource('ai_invocation', (string) $prepared->getKey(), null, null, null),
        '0.005',
    );

    expect($reservation->status)->toBe(BillingReservation::STATUS_HELD);
});

it('prefers the provider reported observation as the canonical settlement source', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        $this->billingSource($invocation),
        '0.010',
    );

    $tariff = $this->billingObservation($invocation, '0.009', 'USD', 'tariff_calculated', 'obs_tariff', CarbonImmutable::now('UTC')->addMinutes(2));
    $reported = $this->billingObservation($invocation, '0.003', 'USD', 'provider_reported', 'obs_reported', CarbonImmutable::now('UTC')->addMinute());

    $result = $ledger->settle($reservation->id, null, null, (string) $reported->getKey());

    expect($result->chargedAmount)->toBe('0.003000000000')
        ->and($result->reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.997000000000');

    expect($this->billingException(fn (): mixed => $ledger->settle($reservation->id, null, null, (string) $tariff->getKey()))->errorCode)
        ->toBe('billing_settlement_mismatch')
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.997000000000');

    $repeat = $ledger->settle($reservation->id);

    expect($repeat->chargedAmount)->toBe('0.000000000000')
        ->and(BillingTransaction::query()->whereIn('kind', ['consumption', 'consumption_adjustment'])->count())->toBe(1);
});

it('treats an unsupported provider currency as an unknown hold', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $turnId = 'turn_'.(string) Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        $this->billingSource($invocation),
        '0.005',
    );
    $observation = $this->billingObservation($invocation, '0.003', 'GBP');
    $result = $ledger->settle($reservation->id, null, null, (string) $observation->getKey());

    expect($result->unknown)->toBeTrue()
        ->and($result->reason)->toBe('unsupported_currency')
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0);
});

it('resolves an unknown media hold to a priced aggregate without double counting', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        new ReservationSource('media_generation', (string) $request->getKey(), null, null, null),
        '0.005',
    );
    $ledger->settle($reservation->id);
    $attempt = $this->mediaAttempt($request, 3000, 'USD');
    $resolved = $ledger->settle($reservation->id, null, null, (string) $attempt->getKey());

    $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->firstOrFail();

    expect($resolved->unknown)->toBeFalse()
        ->and($resolved->reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($aggregate->unknown_observations)->toBe(0)
        ->and($aggregate->held_observations)->toBe(0)
        ->and($aggregate->held_total)->toBe('0.000000000000')
        ->and($aggregate->priced_total)->toBe('0.003000000000')
        ->and($aggregate->priced_observations)->toBe(1)
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.997000000000')
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.000000000000');
});

it('sums supported mixed media currencies by numeric parity', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $this->mediaAttempt($request, 1000, 'USD');
    $this->mediaAttempt($request, 2000, 'EUR', 2);
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        new ReservationSource('media_generation', (string) $request->getKey(), null, null, null),
        '0.005',
    );
    $result = $ledger->settle($reservation->id);

    expect($result->chargedAmount)->toBe('0.003000000000')
        ->and($result->sourceCurrency)->toBe('EUR')
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.997000000000');
});

it('releases an unknown media hold with a persisted no-call proof', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        new ReservationSource('media_generation', (string) $request->getKey(), null, null, null),
        '0.005',
    );
    $ledger->settle($reservation->id);
    $request->forceFill(['status' => GenerationStatus::Cancelled])->save();

    $released = $ledger->release($reservation->id, 'provider_not_submitted');
    $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->firstOrFail();

    expect($released->status)->toBe(BillingReservation::STATUS_RELEASED)
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.000000000000')
        ->and($aggregate->unknown_observations)->toBe(0)
        ->and($aggregate->held_observations)->toBe(0)
        ->and($aggregate->held_total)->toBe('0.000000000000');
});

it('absorbs legacy media rows that were not marked by the new settlement path', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey, $workspace] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $attempt = $this->mediaAttempt($request, 3000, 'USD');
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        new ReservationSource('media_generation', (string) $request->getKey(), null, null, null),
        '0.005',
    );
    $ledger->settle($reservation->id, null, null, (string) $attempt->getKey());

    BillingMediaAggregate::query()->delete();
    BillingReservation::query()->whereKey($reservation->id)->update([
        'media_aggregate_state' => null,
        'media_aggregated_amount' => '0.000000000000',
    ]);

    $absorbed = $ledger->absorbMediaGeneration((string) $request->getKey());
    $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->firstOrFail();

    expect($absorbed->pricedTotal)->toBe('0.003000000000')
        ->and($aggregate->priced_total)->toBe('0.003000000000')
        ->and($aggregate->priced_observations)->toBe(1);
});

it('rejects reversing an uncredited topup and rejects a duplicate notice decision', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);

    $pending = BillingTopup::query()->create([
        'company_id' => (string) $company->getKey(),
        'currency' => 'EUR',
        'credit_amount' => '10.000000000000',
        'fee_amount' => '0.550000000000',
        'subtotal_amount' => '10.550000000000',
        'credit_minor' => 1000,
        'fee_minor' => 55,
        'subtotal_minor' => 1055,
        'fee_policy_version' => 'v1',
        'tax_status' => 'stripe_tax_pending',
        'status' => 'pending',
        'funding_source' => 'manual',
        'stripe_checkout_session_id' => 'cs_pending_'.(string) Str::ulid(),
        'idempotency_key' => 'pending:'.(string) Str::ulid(),
    ]);

    expect($this->billingException(fn (): mixed => $ledger->reverseTopup((string) $pending->getKey(), 'reverse', 'test'))->errorCode)
        ->toBe('billing_topup_not_credited');

    $notice = $ledger->recordNotice(new NoticeRequest(
        (string) $company->getKey(),
        (string) $project->getKey(),
        null,
        null,
        null,
        'billing.limit_reached',
        'reason_one',
        'project',
        'dedupe:conflict',
    ));

    expect($this->billingException(fn (): mixed => $ledger->recordNotice(new NoticeRequest(
        (string) $company->getKey(),
        (string) $project->getKey(),
        null,
        null,
        null,
        'billing.limit_reached',
        'reason_two',
        'project',
        'dedupe:conflict',
    )))->errorCode)->toBe('billing_notice_conflict')
        ->and($notice->status)->toBe('pending');
});
