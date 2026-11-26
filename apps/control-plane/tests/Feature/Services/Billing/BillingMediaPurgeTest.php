<?php

declare(strict_types=1);

use App\Models\BillingMediaAggregate;
use App\Models\BillingReservation;
use App\Models\BillingTransaction;
use App\Models\BillingWallet;
use App\Models\ImageGenerationRequestRecord;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Media\GenerationPurgeService;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

function purgeBillingSource(ImageGenerationRequestRecord $request): ReservationSource
{
    return new ReservationSource('media_generation', (string) $request->getKey(), null, null, null);
}

it('posts known media cost before graph purge and retains only the content-free aggregate', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $this->travelTo(now()->subHours(2)->subSecond());
    $request = $this->mediaRequest($project, $apiKey);
    $request->forceFill(['request_payload' => ['prompt' => 'private media request']])->save();
    $this->mediaAttempt($request, 3000, 'USD');
    $context = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        null,
        null,
        null,
        'media_generation',
        (string) $request->getKey(),
    );
    $reservation = $ledger->reserve($context, purgeBillingSource($request), '0.005');
    $this->travelBack();

    expect(app(GenerationPurgeService::class)->purgeExpiredRequests())->toBe(1)
        ->and(ImageGenerationRequestRecord::query()->whereKey($request->getKey())->exists())->toBeFalse()
        ->and(BillingReservation::query()->whereKey($reservation->id)->exists())->toBeFalse()
        ->and(BillingWallet::query()->where('company_id', $company->getKey())->value('balance_amount'))->toBe('0.997000000000')
        ->and(BillingWallet::query()->where('company_id', $company->getKey())->value('reserved_amount'))->toBe('0.000000000000')
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0);

    $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->firstOrFail();

    expect($aggregate->priced_total)->toBe('0.003000000000')
        ->and($aggregate->priced_observations)->toBe(1)
        ->and($aggregate->unknown_observations)->toBe(0)
        ->and(array_intersect(['request_id', 'generation_id', 'opaque_id'], array_keys($aggregate->getAttributes())))->toBe([])
        ->and(app(GenerationPurgeService::class)->purgeExpiredRequests())->toBe(0);
});

it('preserves only an unknown aggregate hold when purging an unpriced generation', function (): void {
    $company = $this->billingCompany();
    [$project, $apiKey] = $this->billingProject($company);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));
    $this->travelTo(now()->subHours(2)->subSecond());
    $request = $this->mediaRequest($project, $apiKey);
    $context = new ReservationContext(
        (string) $company->getKey(),
        (string) $project->getKey(),
        (string) $apiKey->getKey(),
        null,
        null,
        null,
        'media_generation',
        (string) $request->getKey(),
    );
    $reservation = $ledger->reserve($context, purgeBillingSource($request), '0.005');
    $this->travelBack();

    expect(app(GenerationPurgeService::class)->purgeExpiredRequests())->toBe(1)
        ->and(ImageGenerationRequestRecord::query()->whereKey($request->getKey())->exists())->toBeFalse()
        ->and(BillingReservation::query()->whereKey($reservation->id)->exists())->toBeFalse()
        ->and(BillingWallet::query()->where('company_id', $company->getKey())->value('balance_amount'))->toBe('1.000000000000')
        ->and(BillingWallet::query()->where('company_id', $company->getKey())->value('reserved_amount'))->toBe('0.005000000000')
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0);

    $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->firstOrFail();

    expect($aggregate->priced_total)->toBe('0.000000000000')
        ->and($aggregate->priced_observations)->toBe(0)
        ->and($aggregate->unknown_observations)->toBe(1)
        ->and($aggregate->held_total)->toBe('0.005000000000')
        ->and($aggregate->held_observations)->toBe(1)
        ->and(array_intersect(['request_id', 'generation_id', 'opaque_id'], array_keys($aggregate->getAttributes())))->toBe([]);
});
