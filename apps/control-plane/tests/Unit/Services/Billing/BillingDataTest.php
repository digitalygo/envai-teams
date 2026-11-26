<?php

declare(strict_types=1);

use App\Models\BillingNotice;
use App\Models\BillingReservation;
use App\Models\BillingTopup;
use App\Services\Billing\BillingException;
use App\Services\Billing\Data\AdmissionSnapshot;
use App\Services\Billing\Data\AutoRechargeSnapshot;
use App\Services\Billing\Data\MediaPurgeResult;
use App\Services\Billing\Data\NoticeRequest;
use App\Services\Billing\Data\NoticeSnapshot;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSnapshot;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\Data\ResetSchedule;
use App\Services\Billing\Data\SettlementEvidence;
use App\Services\Billing\Data\SettlementResult;
use App\Services\Billing\Data\SourceBinding;
use App\Services\Billing\Data\SpendLimitSnapshot;
use App\Services\Billing\Data\SpendPeriodSnapshot;
use App\Services\Billing\Data\TopupSnapshot;
use App\Services\Billing\Data\VerifiedTopup;
use App\Services\Billing\Data\WalletSnapshot;
use App\Services\Billing\Money;
use Carbon\CarbonImmutable;

it('validates and serializes reset schedules', function (): void {
    $schedule = ResetSchedule::fromArray([
        'unit' => 'month',
        'every' => 2,
        'anchor_at' => '2026-01-31T00:00:00+00:00',
        'timezone' => 'Europe/Rome',
    ]);

    expect($schedule->toArray())->toMatchArray([
        'unit' => 'month',
        'every' => 2,
        'timezone' => 'Europe/Rome',
    ])->and($schedule->equals(clone $schedule))->toBeTrue()
        ->and($schedule->equals(null))->toBeFalse();
});

it('rejects invalid reset schedules', function (array $data): void {
    expect(fn (): ResetSchedule => ResetSchedule::fromArray($data))->toThrow(BillingException::class);
})->with([
    [['unit' => 'year', 'every' => 1, 'anchor_at' => '2026-01-01T00:00:00+00:00', 'timezone' => 'UTC']],
    [['unit' => 'day', 'every' => 0, 'anchor_at' => '2026-01-01T00:00:00+00:00', 'timezone' => 'UTC']],
    [['unit' => 'day', 'every' => 1, 'anchor_at' => '2026-01-01T00:00:00+00:00', 'timezone' => 'Not/AZone']],
    [['unit' => 'day', 'every' => 1, 'anchor_at' => 'not-a-date', 'timezone' => 'UTC']],
    [['unit' => 'day', 'every' => 1, 'anchor_at' => '2026-01-01T00:00:00+00:00']],
]);

it('serializes reservation context and source guards', function (): void {
    $context = new ReservationContext('cmp_1', 'prj_1', 'key_1', 'wsp_1', 'cht_1', 'turn_1', 'turn', 'turn_1');
    $ai = new ReservationSource('ai_invocation', 'ainv_1', 'owner_1', 'claim_1', 2);
    $media = new ReservationSource('media_generation', 'igr_1', null, null, null);

    expect($context->toArray())->toMatchArray(['company_id' => 'cmp_1', 'turn_id' => 'turn_1'])
        ->and($ai->isAiInvocation())->toBeTrue()
        ->and($ai->isMediaGeneration())->toBeFalse()
        ->and($media->isMediaGeneration())->toBeTrue();

    expect(fn (): ReservationContext => new ReservationContext('', 'prj_1', 'key_1', null, null, null, 'turn', 'turn_1'))
        ->toThrow(BillingException::class)
        ->and(fn (): ReservationSource => new ReservationSource('unknown', 'id', null, null, null))->toThrow(BillingException::class)
        ->and(fn (): ReservationSource => new ReservationSource('ai_invocation', 'id', null, 'claim', null))->toThrow(BillingException::class);
});

it('renders typed billing errors without leaking context', function (): void {
    $response = (new BillingException('billing_wallet_insufficient', 402, ['secret' => 'hidden']))->render();
    $data = $response->getData(true);

    expect($response->getStatusCode())->toBe(402)
        ->and($data['error']['type'])->toBe('billing_error')
        ->and($data['error']['code'])->toBe('billing_wallet_insufficient')
        ->and($data)->not->toHaveKey('secret');
});

it('serializes wallet and auto recharge snapshots', function (): void {
    $auto = new AutoRechargeSnapshot(true, '10.000000000000', '5.000000000000', 'armed', 'v1', 2, 'arep_1', true);
    $wallet = new WalletSnapshot('cmp_1', 'EUR', '100.000000000000', '5.000000000000', '95.000000000000', 3, true, false, true, $auto);

    expect($auto->toArray())->toMatchArray(['enabled' => true, 'state' => 'armed', 'consent_version' => 'v1'])
        ->and($wallet->toArray())->toMatchArray(['company_id' => 'cmp_1', 'available' => '95.000000000000', 'auto_recharge' => $auto->toArray()]);
});

it('serializes spend limit and period snapshots', function (): void {
    $schedule = new ResetSchedule('day', 1, new DateTimeImmutable('2026-01-01T00:00:00+00:00'), 'UTC');
    $period = new SpendPeriodSnapshot('bsp_1', CarbonImmutable::parse('2026-01-01T00:00:00Z'), CarbonImmutable::parse('2026-01-02T00:00:00Z'), '1.000000000000', '0.500000000000', '8.500000000000', 1);
    $project = new SpendLimitSnapshot('cmp_1', 'prj_1', null, '10.000000000000', $schedule, $period, true);
    $key = new SpendLimitSnapshot('cmp_1', 'prj_1', 'key_1', null, null, null, false);

    expect($project->scope())->toBe('project')
        ->and($project->scopeId())->toBe('prj_1')
        ->and($project->toArray())->toMatchArray(['scope' => 'project', 'amount' => '10.000000000000', 'can_manage' => true])
        ->and($key->scope())->toBe('api_key')
        ->and($key->scopeId())->toBe('key_1')
        ->and($period->toArray())->toMatchArray(['spent' => '1.000000000000', 'remaining' => '8.500000000000']);
});

it('serializes admission and media purge results', function (): void {
    $admission = new AdmissionSnapshot(true, null, null, '10.000000000000', '8.000000000000', '5.000000000000');
    $purge = new MediaPurgeResult(2, '0.003000000000', 1, '0.005000000000');

    expect($admission->toArray())->toMatchArray(['allowed' => true, 'available' => '10.000000000000'])
        ->and($purge->toArray())->toMatchArray(['absorbed' => 2, 'priced_total' => '0.003000000000', 'unknown_count' => 1]);
});

it('validates notice requests and serializes notices', function (): void {
    expect(fn (): NoticeRequest => new NoticeRequest('cmp_1', null, null, null, null, 'unknown', 'reason', 'company', 'dedupe'))
        ->toThrow(BillingException::class)
        ->and(fn (): NoticeRequest => new NoticeRequest('cmp_1', null, null, null, null, 'billing.limit_reached', 'reason', 'invalid', 'dedupe'))
        ->toThrow(BillingException::class);

    $request = new NoticeRequest('cmp_1', 'prj_1', null, null, 'turn_1', 'billing.limit_reached', 'reason', 'project', 'dedupe', ['scope' => 'project']);
    $notice = (new BillingNotice)->forceFill([
        'id' => 'evt_01M00000000000000000000000',
        'company_id' => 'cmp_1',
        'project_id' => 'prj_1',
        'api_key_id' => null,
        'chat_id' => null,
        'turn_id' => 'turn_1',
        'type' => 'billing.limit_reached',
        'reason' => 'reason',
        'scope' => 'project',
        'public_data' => ['scope' => 'project'],
        'status' => 'pending',
        'wallet_revision' => 2,
        'dispatched_at' => null,
    ]);
    $snapshot = NoticeSnapshot::fromModel($notice);

    expect($request->publicData)->toBe(['scope' => 'project'])
        ->and($snapshot->toArray())->toMatchArray(['id' => 'evt_01M00000000000000000000000', 'wallet_revision' => 2]);
});

it('serializes reservation and settlement results', function (): void {
    $reservation = (new BillingReservation)->forceFill([
        'id' => 'bres_01M00000000000000000000000',
        'status' => 'settled',
        'company_id' => 'cmp_1',
        'project_id' => 'prj_1',
        'api_key_id' => 'key_1',
        'workspace_id' => 'wsp_1',
        'chat_id' => null,
        'turn_id' => 'turn_1',
        'source_kind' => 'ai_invocation',
        'source_id' => 'ainv_1',
        'max_amount' => '0.005000000000',
        'settled_amount' => '0.003000000000',
        'source_amount' => '0.003000000000',
        'source_currency' => 'USD',
        'currency' => 'EUR',
        'project_period_id' => 'bsp_1',
        'api_key_period_id' => null,
        'media_aggregate_state' => null,
        'media_admission_day' => '2026-01-01',
    ]);
    $snapshot = ReservationSnapshot::fromModel($reservation);
    $result = SettlementResult::make($snapshot, Money::fromDecimal('0.003'), Money::fromDecimal('0.002'), false, '0.003000000000', 'USD', null);

    expect($snapshot->toArray())->toMatchArray(['id' => 'bres_01M00000000000000000000000', 'settled_amount' => '0.003000000000'])
        ->and($result->toArray())->toMatchArray(['charged_amount' => '0.003000000000', 'released_amount' => '0.002000000000'])
        ->and($result->unknown)->toBeFalse();
});

it('serializes topup snapshots and validates verified topups', function (): void {
    $topup = (new BillingTopup)->forceFill([
        'id' => 'btop_01M00000000000000000000000',
        'company_id' => 'cmp_1',
        'currency' => 'EUR',
        'credit_amount' => '100.000000000000',
        'fee_amount' => '5.500000000000',
        'subtotal_amount' => '105.500000000000',
        'tax_amount' => null,
        'total_amount' => null,
        'status' => 'paid',
        'funding_source' => 'manual',
        'credited_at' => '2026-01-01T00:00:00+00:00',
        'reversed_at' => null,
        'stripe_checkout_session_id' => 'cs_1',
        'stripe_payment_intent_id' => 'pi_1',
        'stripe_livemode' => false,
        'tax_status' => 'stripe_tax_pending',
    ]);
    $snapshot = TopupSnapshot::fromModel($topup);
    $verified = new VerifiedTopup('cmp_1', 'EUR', '100.000000000000', '5.500000000000', '105.500000000000', null, null, 10000, 550, 10550, null, null, 550, 'v1', null, 'stripe_tax_pending', 'cs_1', 'pi_1', null, false, 'idem', null, null);

    expect($snapshot->toArray())->toMatchArray(['id' => 'btop_01M00000000000000000000000', 'credit_amount' => '100.000000000000'])
        ->and($verified->creditMinor)->toBe(10000);

    expect(fn (): VerifiedTopup => new VerifiedTopup('cmp_1', 'EUR', '1', '0', '1', null, null, 100, 0, 100, null, null, 550, 'v1', null, 'pending', null, null, null, false, 'idem', null, null))
        ->toThrow(BillingException::class);
});

it('exposes source binding and settlement evidence values', function (): void {
    $binding = new SourceBinding('cmp_1', 'prj_1', 'key_1', 'wsp_1', null, 'turn_1', 'turn', 'turn_1', 'media_generation', 'igr_1', '2026-01-01', 'image_generation');
    $known = SettlementEvidence::known(Money::fromDecimal('0.003'), '0.003000000000', 'USD', 'obs_1', 'usage:obs_1');
    $unknown = SettlementEvidence::unknown('USD', 'obs_1', 'usage:obs_1', 'unknown_cost');

    expect($binding->mediaCategory)->toBe('image_generation')
        ->and($known->known)->toBeTrue()
        ->and($known->amount?->toDecimalString())->toBe('0.003000000000')
        ->and($unknown->known)->toBeFalse()
        ->and($unknown->reason)->toBe('unknown_cost');

    expect(fn (): SettlementEvidence => new SettlementEvidence(true, null, null, null, null, 'key', null, null, null))
        ->toThrow(BillingException::class)
        ->and(fn (): SettlementEvidence => new SettlementEvidence(false, Money::zero(), null, null, null, 'key', null, null, null))->toThrow(BillingException::class);
});

it('covers money sign helpers', function (): void {
    expect(Money::zero()->isZero())->toBeTrue()
        ->and(Money::zero()->isPositive())->toBeFalse()
        ->and(Money::fromDecimal('-1')->isNegative())->toBeTrue()
        ->and(Money::fromDecimal('-1')->absolute()->toDecimalString())->toBe('1.000000000000')
        ->and(Money::fromDecimal('1')->compare(Money::fromDecimal('2')))->toBe(-1);
});
