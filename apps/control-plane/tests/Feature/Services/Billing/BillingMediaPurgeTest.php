<?php

declare(strict_types=1);

use App\Models\BillingMediaAggregate;
use App\Models\BillingReservation;
use App\Models\BillingSpendPeriod;
use App\Models\BillingTransaction;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSnapshot;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Billing\MediaChargeAttestation;
use App\Services\Cleanup\CleanupException;
use App\Services\Cleanup\MediaProjectCleanup;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\MediaClock;
use App\Services\Media\MediaObjectJournal;
use App\Services\Media\StagedUploadService;
use Illuminate\Database\Events\QueryExecuted;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
    config()->set('envai.media.encryption_enabled', false);
    Http::fake();
});

function reservePurgeGeneration(string $companyId, ImageGenerationRequestRecord $request): ReservationSnapshot
{
    return app(BillingLedger::class)->reserve(
        new ReservationContext($companyId, $request->project_id, $request->api_key_id, null, null, null, 'media_generation', $request->getKey()),
        new ReservationSource('media_generation', $request->getKey(), null, null, null),
        '0.005',
    );
}

function setMediaPurgeClock(DateTimeInterface $instant): void
{
    DB::statement(sprintf(
        <<<'SQL'
        create or replace function public.clock_timestamp() returns timestamptz language sql immutable as $body$ select timestamptz '%s' $body$
        SQL,
        $instant->format(DATE_ATOM),
    ));
    DB::statement('set local search_path = public, pg_catalog');
}

it('replays an ordinary attested EUR attempt without repricing it from mutable supplier data', function (int $micros, string $amount, string $balance, bool $pinned): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '3.00'));
    $ledger->setLimit($project->getKey(), null, '3.00', null, $admin);
    $ledger->setLimit($project->getKey(), $apiKey->getKey(), '3.00', null, $admin);
    $request = $this->mediaRequest($project, $apiKey);
    if ($pinned) {
        $request->update(['price_breakdown' => [FallbackBillingPolicy::POLICY_KEY => FallbackBillingPolicy::initialPin()]]);
    }
    $reservation = reservePurgeGeneration($company->getKey(), $request);
    $attempt = $this->mediaAttempt($request, $micros, 'EUR');
    $request->update(['status' => GenerationStatus::Succeeded]);

    $policy = app(FallbackBillingPolicy::class);
    expect($policy->freezeIfEligible($request))->toBeTrue();
    $request->refresh();
    $snapshot = $request->price_breakdown[MediaChargeAttestation::KEY];
    $held = BillingReservation::query()->findOrFail($reservation->id);
    expect($policy->hasPolicyPin($request))->toBe($pinned)
        ->and($policy->hasValidPolicyPin($request))->toBe($pinned)
        ->and($snapshot['currency'])->toBe('EUR')
        ->and($snapshot['frozen_at'])->toBeLessThan($request->expires_at->getTimestamp())
        ->and(MediaChargeAttestation::verifiedAmount($request, $held)?->toDecimalString())->toBe($amount);

    $posted = $ledger->settle($reservation->id);
    $periods = fn () => BillingSpendPeriod::query()->whereIn('id', [$reservation->projectPeriodId, $reservation->apiKeyPeriodId])->get();
    expect($posted->chargedAmount)->toBe($amount)
        ->and($posted->sourceAmount)->toBe($amount)
        ->and($posted->sourceCurrency)->toBe('EUR')
        ->and($periods()->pluck('spent_amount')->all())->toBe([$amount, $amount])
        ->and($ledger->walletSnapshot($company->getKey())->balance)->toBe($balance);

    $attempt->update(['price_amount_micros' => 2500000, 'price_currency' => 'USD']);
    $replay = $ledger->settle($reservation->id);
    $aggregate = BillingMediaAggregate::query()->sole();
    $held->refresh();
    expect($replay->chargedAmount)->toBe('0.000000000000')
        ->and($replay->sourceAmount)->toBe($posted->sourceAmount)
        ->and($replay->sourceCurrency)->toBe($posted->sourceCurrency)
        ->and($held->source_amount)->toBe($posted->sourceAmount)
        ->and($held->source_currency)->toBe($posted->sourceCurrency)
        ->and(BillingTransaction::query()->where('kind', 'consumption_adjustment')->count())->toBe(0)
        ->and($periods()->pluck('spent_amount')->all())->toBe([$amount, $amount])
        ->and($periods()->pluck('reserved_amount')->all())->toBe(['0.000000000000', '0.000000000000'])
        ->and($ledger->walletSnapshot($company->getKey())->balance)->toBe($balance)
        ->and($aggregate->priced_total)->toBe($amount)
        ->and($aggregate->priced_observations)->toBe(1)
        ->and($aggregate->unknown_observations)->toBe(0);
})->with([
    'ordinaryEUR' => [2_000_000, '2.000000000000', '1.000000000000'],
    'known zero' => [0, '0.000000000000', '3.000000000000'],
])->with(['unpinned' => false, 'valid pin' => true]);

it('keeps an ordinary per-attempt settlement correctable without a generation attestation', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $request = $this->mediaRequest($project, $apiKey);
    $reservation = reservePurgeGeneration($company->getKey(), $request);
    $attempt = $this->mediaAttempt($request, 3000, 'EUR');
    $request->update(['status' => GenerationStatus::Succeeded]);

    $posted = $ledger->settle($reservation->id, null, null, $attempt->getKey());
    expect($posted->chargedAmount)->toBe('0.003000000000')
        ->and($request->fresh()->price_breakdown[MediaChargeAttestation::KEY] ?? null)->toBeNull();

    $attempt->update(['price_amount_micros' => 5000]);
    $corrected = $ledger->settle($reservation->id, null, null, $attempt->getKey());
    expect($corrected->chargedAmount)->toBe('0.002000000000')
        ->and($ledger->walletSnapshot($company->getKey())->balance)->toBe('0.995000000000')
        ->and(BillingMediaAggregate::query()->sole()->priced_total)->toBe('0.005000000000');
});

it('keeps the default project purge behind active legacy writes and storage confirmation', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $ledger->setLimit($project->getKey(), null, '1.00', null, $admin);
    $ledger->setLimit($project->getKey(), $apiKey->getKey(), '1.00', null, $admin);
    $request = $this->mediaRequest($project, $apiKey);
    $reservation = reservePurgeGeneration($company->getKey(), $request);
    [$object] = app(MediaObjectJournal::class)->reserveOutput($request->getKey(), $request->getKey(), 'synthetic');
    setMediaPurgeClock($request->expires_at);
    $purge = fn () => app(MediaProjectCleanup::class)->purge($project->getKey());
    $disk = Mockery::mock();
    Storage::shouldReceive('disk')->with('synthetic')->twice()->andReturn($disk);
    $disk->shouldReceive('delete')->with($object->object_key)->twice()->andReturnTrue();
    $disk->shouldReceive('exists')->with($object->object_key)->twice()->andReturn(true, false);

    expect($object->send_state)->toBeNull()
        ->and($purge)->toThrow(CleanupException::class, 'cleanup_media_unconfirmed');
    $disk->shouldNotHaveReceived('delete');
    $object->forceFill(['delete_state' => MediaObjectJournal::STATE_WRITTEN, 'written_at' => now()])->save();
    expect($purge)->toThrow(CleanupException::class, 'cleanup_media_unconfirmed');
    expect($request->fresh())->not->toBeNull()
        ->and($object->fresh())->not->toBeNull()
        ->and(BillingReservation::query()->findOrFail($reservation->id)->status)->toBe(BillingReservation::STATUS_HELD)
        ->and($ledger->walletSnapshot($company->getKey())->balance)->toBe('1.000000000000')
        ->and($ledger->walletSnapshot($company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingMediaAggregate::query()->count())->toBe(0)
        ->and(BillingSpendPeriod::query()->whereIn('id', [$reservation->projectPeriodId, $reservation->apiKeyPeriodId])->pluck('reserved_amount')->all())
        ->toBe(['0.005000000000', '0.005000000000']);

    $purge();
    expect($request->fresh())->toBeNull()->and($object->fresh())->toBeNull()
        ->and(DB::table('pending_media_removals')->count())->toBe(0);
});

it('atomically charges only the live attestation and rolls back a failed graph deletion', function (bool $cleanup): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $ledger->setLimit($project->getKey(), null, '1.00', null, $admin);
    $ledger->setLimit($project->getKey(), $apiKey->getKey(), '1.00', null, $admin);
    config(['envai.media.synthetic_writer_epoch' => true]);
    DB::table('media_writer_epochs')->insert(['project_id' => $project->getKey(), 'covered_from_birth' => true]);
    $now = app(MediaClock::class)->now();
    setMediaPurgeClock($now);
    $this->travelTo($now->copy()->subHours(2)->addSeconds(2));
    $request = $this->mediaRequest($project, $apiKey);
    $request->forceFill(['request_payload' => ['prompt' => 'private media request']])->save();
    $attempt = $this->mediaAttempt($request, 3000, 'USD');
    $reservation = reservePurgeGeneration($company->getKey(), $request);
    $this->travelBack();
    $request->update(['status' => GenerationStatus::Succeeded]);
    app(FallbackBillingPolicy::class)->freezeIfEligible($request);
    $snapshot = $request->fresh()->price_breakdown[MediaChargeAttestation::KEY];
    expect($snapshot['amount'])->toBe('0.003000000000')
        ->and($snapshot['currency'])->toBe('USD')
        ->and($snapshot['frozen_at'])->toBeLessThan($request->expires_at->getTimestamp());
    $attempt->update(['price_amount_micros' => 99999, 'price_currency' => 'EUR']);
    app(FallbackBillingPolicy::class)->freezeIfEligible($request);
    expect($request->fresh()->price_breakdown[MediaChargeAttestation::KEY])->toBe($snapshot);
    [$object] = app(MediaObjectJournal::class)->reserveOutput($attempt->getKey(), $request->getKey(), 'synthetic');
    $object->forceFill(['send_state' => MediaObjectJournal::SEND_TERMINAL, 'delete_state' => MediaObjectJournal::STATE_WRITTEN, 'written_at' => $now])->save();
    setMediaPurgeClock($request->expires_at);

    config()->set('envai.media.encryption_enabled', true);
    $keys = $this->mock(MediaKeyStore::class);
    $keys->shouldNotReceive('get', 'put');
    $keys->shouldReceive('delete')->with(StagedUploadService::generationKeyId($request->getKey()))->once();
    $fail = true;
    DB::listen(function (QueryExecuted $query) use (&$fail): void {
        if (str_contains($query->sql, 'from "image_generation_attempts"')) {
            throw new LogicException('unexpected_attempt_read');
        }
        if ($fail && str_starts_with($query->sql, 'delete from "image_generation_requests"')) {
            $fail = false;
            throw new RuntimeException('synthetic_delete_failure');
        }
    });
    $purge = function () use ($cleanup, $project): void {
        if ($cleanup) {
            app(MediaProjectCleanup::class)->purge($project->getKey());
        } else {
            app(GenerationPurgeService::class)->purgeExpiredRequests();
        }
    };
    $periods = fn () => BillingSpendPeriod::query()->whereIn('id', [$reservation->projectPeriodId, $reservation->apiKeyPeriodId])->get();
    Storage::shouldReceive('disk')->never();
    expect($purge)->toThrow(RuntimeException::class, 'synthetic_delete_failure');
    expect($fail)->toBeFalse()
        ->and($object->fresh()->delete_state)->toBe(MediaObjectJournal::STATE_WRITTEN)
        ->and(DB::table('pending_media_removals')->sole()->media_storage_object_id)->toBe($object->getKey())
        ->and($request->fresh())->not->toBeNull()
        ->and(BillingReservation::query()->findOrFail($reservation->id)->status)->toBe(BillingReservation::STATUS_HELD)
        ->and($ledger->walletSnapshot($company->getKey())->balance)->toBe('1.000000000000')
        ->and($ledger->walletSnapshot($company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingMediaAggregate::query()->count())->toBe(0)
        ->and($periods()->pluck('reserved_amount')->all())->toBe(['0.005000000000', '0.005000000000']);
    expect(fn () => DB::transaction(function () use ($purge, $request, $keys): void {
        $purge();
        expect(ImageGenerationRequestRecord::query()->whereKey($request->getKey())->exists())->toBeFalse();
        $keys->shouldNotHaveReceived('delete');
        throw new RuntimeException('synthetic_outer_rollback');
    }))->toThrow(RuntimeException::class, 'synthetic_outer_rollback');
    expect($request->fresh())->not->toBeNull()
        ->and(BillingReservation::query()->findOrFail($reservation->id)->status)->toBe(BillingReservation::STATUS_HELD)
        ->and($ledger->walletSnapshot($company->getKey())->balance)->toBe('1.000000000000')
        ->and($ledger->walletSnapshot($company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingMediaAggregate::query()->count())->toBe(0)
        ->and($periods()->pluck('reserved_amount')->all())->toBe(['0.005000000000', '0.005000000000']);

    $purge();
    $purge();
    expect($object->fresh()->delete_state)->toBe(MediaObjectJournal::STATE_DELETE_PENDING)
        ->and(DB::table('pending_media_removals')->sole()->media_storage_object_id)->toBe($object->getKey())
        ->and(fn () => app(MediaProjectCleanup::class)->assertClear([$project->getKey()]))->toThrow(CleanupException::class, 'cleanup_media_unconfirmed');
    Http::assertNothingSent();
    expect($periods()->pluck('spent_amount')->all())->toBe(['0.003000000000', '0.003000000000'])
        ->and($periods()->pluck('reserved_amount')->all())->toBe(['0.000000000000', '0.000000000000'])
        ->and(ImageGenerationRequestRecord::query()->whereKey($request->getKey())->exists())->toBeFalse()
        ->and(BillingReservation::query()->whereKey($reservation->id)->exists())->toBeFalse()
        ->and($ledger->walletSnapshot($company->getKey())->balance)->toBe('0.997000000000')
        ->and($ledger->walletSnapshot($company->getKey())->reserved)->toBe('0.000000000000')
        ->and(BillingTransaction::query()->whereIn('kind', ['consumption', 'consumption_adjustment'])->count())->toBe(0);

    $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->sole();
    expect($aggregate->priced_total)->toBe('0.003000000000')
        ->and($aggregate->priced_observations)->toBe(1)
        ->and($aggregate->unknown_observations)->toBe(0)
        ->and(array_intersect(['request_id', 'generation_id', 'opaque_id'], array_keys($aggregate->getAttributes())))->toBe([])
        ->and($aggregate->toJson())->not->toContain($request->getKey(), $attempt->getKey(), $reservation->id, 'private media request')
        ->and(app(GenerationPurgeService::class)->purgeExpiredRequests())->toBe(0);
})->with(['scheduled purge' => false, 'project cleanup' => true]);

it('preserves only an unknown aggregate hold when purging an unpriced generation', function (bool $cleanup): void {
    $company = $this->billingCompany();
    [$project, $apiKey] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    config(['envai.media.synthetic_writer_epoch' => true]);
    DB::table('media_writer_epochs')->insert(['project_id' => $project->getKey(), 'covered_from_birth' => true]);
    $request = $this->mediaRequest($project, $apiKey);
    $reservation = reservePurgeGeneration($company->getKey(), $request);
    [$object] = app(MediaObjectJournal::class)->reserveOutput($request->getKey(), $request->getKey(), 'synthetic');
    $object->forceFill(['send_state' => MediaObjectJournal::SEND_UNKNOWN])->save();
    setMediaPurgeClock($request->expires_at);

    if ($cleanup) {
        app(MediaProjectCleanup::class)->purge($project->getKey());
    } else {
        expect(app(GenerationPurgeService::class)->purgeExpiredRequests())->toBe(1);
    }
    expect(ImageGenerationRequestRecord::query()->whereKey($request->getKey())->exists())->toBeFalse()
        ->and(DB::table('pending_media_removals')->sole()->media_storage_object_id)->toBe($object->getKey())
        ->and($object->fresh()->send_state)->toBe(MediaObjectJournal::SEND_UNKNOWN)
        ->and(BillingReservation::query()->whereKey($reservation->id)->exists())->toBeFalse()
        ->and($ledger->walletSnapshot($company->getKey())->balance)->toBe('1.000000000000')
        ->and($ledger->walletSnapshot($company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0);

    $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->sole();
    expect($aggregate->priced_total)->toBe('0.000000000000')
        ->and($aggregate->priced_observations)->toBe(0)
        ->and($aggregate->unknown_observations)->toBe(1)
        ->and($aggregate->held_total)->toBe('0.005000000000')
        ->and($aggregate->held_observations)->toBe(1)
        ->and(array_intersect(['request_id', 'generation_id', 'opaque_id'], array_keys($aggregate->getAttributes())))->toBe([]);
})->with(['scheduled purge' => false, 'project cleanup' => true]);

it('distinguishes a verified zero from missing, copied, tampered, and late evidence', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $now = app(MediaClock::class)->now();
    setMediaPurgeClock($now);
    $this->travelTo($now->copy()->subHours(2)->addSeconds(3));
    $policy = app(FallbackBillingPolicy::class);
    $first = null;
    foreach (['zero', 'copy', 'negative', 'currency', 'deadline', 'tampered', 'missing', 'late'] as $case) {
        $request = $this->mediaRequest($project, $apiKey);
        $reservation = reservePurgeGeneration($company->getKey(), $request);
        $attempt = $this->mediaAttempt($request, $case === 'zero' ? 0 : 3000, 'EUR');
        $request->update(['status' => GenerationStatus::Succeeded]);
        if ($case === 'late') {
            $request->update([
                'price_amount_micros' => 3000,
                'price_currency' => 'EUR',
                'usage' => [MediaChargeAttestation::KEY => $first],
                'request_payload' => ['billing' => ['customer_charge' => $first]],
            ]);
            BillingReservation::query()->whereKey($reservation->id)->update([
                'settlement_key' => 'media:'.$request->getKey().':all',
                'source_amount' => '0.003000000000',
                'source_currency' => 'EUR',
            ]);

            continue;
        }
        $policy->freezeIfEligible($request);
        $snapshot = $request->fresh()->price_breakdown[MediaChargeAttestation::KEY];
        $first ??= $snapshot;
        $changed = match ($case) {
            'copy' => $first,
            'negative' => ['amount' => '-1.000000000000'] + $snapshot,
            'currency' => ['currency' => 'JPY'] + $snapshot,
            'deadline' => ['frozen_at' => $request->expires_at->getTimestamp()] + $snapshot,
            'tampered' => ['amount' => '0.004000000000'] + $snapshot,
            'missing' => null,
            default => $snapshot,
        };
        $request->update(['price_breakdown' => [MediaChargeAttestation::KEY => $changed]]);
    }
    setMediaPurgeClock($request->expires_at);
    $policy->freezeIfEligible($request);
    expect($request->fresh()->price_breakdown)->toBeNull()
        ->and(fn () => $ledger->settle($reservation->id, '0.003', 'EUR', $attempt->getKey()))->toThrow(BillingException::class, 'billing source expired');
    $this->travelBack();

    expect(app(GenerationPurgeService::class)->purgeExpiredRequests())->toBe(8);
    $aggregate = BillingMediaAggregate::query()->sole();
    expect($aggregate->priced_total)->toBe('0.000000000000')
        ->and($aggregate->priced_observations)->toBe(1)
        ->and($aggregate->unknown_observations)->toBe(7)
        ->and($aggregate->held_observations)->toBe(7)
        ->and($aggregate->held_total)->toBe('0.035000000000')
        ->and($ledger->walletSnapshot($company->getKey())->reserved)->toBe('0.035000000000')
        ->and($ledger->walletSnapshot($company->getKey())->balance)->toBe('1.000000000000');
});
