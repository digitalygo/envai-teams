<?php

declare(strict_types=1);

use App\Models\AiUsageScope;
use App\Models\BillingReservation;
use App\Models\BillingWallet;
use App\Services\Billing\BillingException;
use App\Services\Billing\Internal\BillingInvocationBinder;
use App\Services\Billing\SourceBindingValidator;
use Illuminate\Support\Facades\DB;
use Tests\Support\BillingFixtures;
use Tests\Support\BillingInternalFixtures;
use Tests\Support\BillingInternalRequests;

uses(BillingFixtures::class, BillingInternalFixtures::class, BillingInternalRequests::class);

function nativeClassificationFixture(array $fixture, string $purpose = 'finite_choice_classification'): array
{
    $id = 'cls_'.substr(hash('sha256', $fixture['turn_id']), 0, 36);
    DB::table('execution_turn_journal')->where('turn_id', $fixture['turn_id'])->delete();
    AiUsageScope::query()->where('origin_id', $fixture['turn_id'])->update(['origin_type' => 'classification', 'origin_id' => $id]);
    $fixture['invocation']->forceFill(['origin_type' => 'classification', 'origin_id' => $id, 'purpose' => $purpose, 'phase' => $purpose === 'phase_classification' ? 'review' : ''])->save();
    $fixture['payload']['origin_type'] = 'classification';
    $fixture['payload']['origin_id'] = $id;
    $fixture['payload']['purpose'] = $purpose;
    $fixture['payload']['operation'] = 'decisions';
    unset($fixture['payload']['claim_token'], $fixture['payload']['claim_fence']);

    return $fixture;
}

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

it('reserves classification against its immutable project payer without a parent turn', function (string $purpose): void {
    $fixture = nativeClassificationFixture($this->billingInternalTurn(), $purpose);
    $bound = app(BillingInvocationBinder::class)->bind($fixture['payload']);
    expect($bound->context->turnId)->toBeNull()
        ->and($bound->context->projectId)->toBe($fixture['project']->id)
        ->and($bound->context->apiKeyId)->toBe($fixture['api_key']->id);
    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $reservation = BillingReservation::query()->sole();
    expect($reservation->origin_type)->toBe('classification')->and($reservation->turn_id)->toBeNull();
    $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    expect(BillingReservation::query()->count())->toBe(1);
})->with(['phase_classification', 'finite_choice_classification']);

it('rejects unbound revoked and cross-project classification billing', function (string $failure): void {
    $fixture = nativeClassificationFixture($this->billingInternalTurn());
    $payload = $fixture['payload'];
    if ($failure === 'closed') {
        AiUsageScope::query()->where('origin_id', $payload['origin_id'])->update(['close_requested_at' => now()]);
    } elseif ($failure === 'revoked') {
        DB::table('api_keys')->where('id', $fixture['api_key']->id)->update(['revoked_at' => now()]);
    } elseif ($failure === 'claim') {
        $payload['claim_token'] = 'forged';
        $payload['claim_fence'] = 1;
    } elseif ($failure === 'chat') {
        $payload['chat_id'] = 'foreign-chat';
    } else {
        $payload[$failure] = 'foreign';
    }
    expect(fn () => app(BillingInvocationBinder::class)->bind($payload))->toThrow(BillingException::class);
    expect(BillingReservation::query()->count())->toBe(0);
})->with(['closed', 'revoked', 'claim', 'chat', 'project_id', 'api_key_id', 'owner_token']);

it('allows a task own claim and denies new reservations once task authority is revoked', function (): void {
    $fixture = $this->billingInternalTurn();
    DB::table('execution_turn_journal')->where('turn_id', $fixture['turn_id'])->update(['execution_kind' => 'task']);
    $bound = app(BillingInvocationBinder::class)->bind($fixture['payload']);
    expect($bound->context->originId)->toBe($fixture['turn_id']);
    $forged = [...$fixture['payload'], 'claim_token' => 'parent-claim'];
    expect(fn () => app(BillingInvocationBinder::class)->bind($forged))->toThrow(BillingException::class);
    AiUsageScope::query()->where('origin_id', $fixture['turn_id'])->update(['close_requested_at' => now()]);
    expect(fn () => app(BillingInvocationBinder::class)->bind($fixture['payload']))->toThrow(BillingException::class);
    expect(fn () => DB::transaction(fn () => app(SourceBindingValidator::class)->assertReservable($bound->context, $bound->source)))->toThrow(BillingException::class);
});

it('rechecks classification admission before reserving after scope closure', function (): void {
    $fixture = nativeClassificationFixture($this->billingInternalTurn());
    $bound = app(BillingInvocationBinder::class)->bind($fixture['payload']);
    AiUsageScope::query()->where('origin_id', $fixture['payload']['origin_id'])->update(['close_requested_at' => now()]);
    expect(fn () => DB::transaction(fn () => app(SourceBindingValidator::class)->assertReservable($bound->context, $bound->source)))->toThrow(BillingException::class);
});

it('rejects classification after parent deletion before reservation', function (string $table): void {
    $fixture = nativeClassificationFixture($this->billingInternalTurn());
    $bound = app(BillingInvocationBinder::class)->bind($fixture['payload']);
    $id = $table === 'chats' ? $bound->context->chatId : $bound->context->workspaceId;
    DB::table($table)->where('id', $id)->update(['deleted_at' => now()]);
    expect(fn () => app(BillingInvocationBinder::class)->bind($fixture['payload']))->toThrow(BillingException::class);
    expect(fn () => DB::transaction(fn () => app(SourceBindingValidator::class)->assertReservable($bound->context, $bound->source)))->toThrow(BillingException::class);
})->with(['chats', 'workspaces']);

it('settles classification once after closure and revoked key', function (): void {
    $fixture = nativeClassificationFixture($this->billingInternalTurn());
    $reserve = $this->signedBillingPost('/internal/v1/billing/reservations', $fixture['payload'])->assertSuccessful();
    $id = $reserve->json('data.reservation_id');
    $observation = $this->billingObservation($fixture['invocation'], '0.003000000000', 'USD', 'provider_reported', 'provider');
    $fixture['api_key']->forceFill(['revoked_at' => now()])->save();
    AiUsageScope::query()->where('origin_id', $fixture['payload']['origin_id'])->update(['status' => 'closed', 'close_requested_at' => now()]);
    $fixture['invocation']->forceFill(['status' => 'completed', 'lease_expires_at' => now()->subSecond()])->save();
    unset($fixture['payload']['purpose'], $fixture['payload']['operation']);
    foreach ([1, 2] as $attempt) {
        $this->signedBillingPost('/internal/v1/billing/reservations/'.$id.'/settle', [...$fixture['payload'], 'observation_id' => (string) $observation->getKey()])
            ->assertSuccessful()->assertJsonPath('data.status', 'settled');
    }
    expect(BillingWallet::query()->where('company_id', $fixture['company']->id)->value('balance_amount'))->toBe('0.997000000000')
        ->and(BillingReservation::query()->whereKey($id)->value('settled_amount'))->toBe('0.003000000000');
});
