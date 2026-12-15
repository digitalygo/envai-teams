<?php

declare(strict_types=1);

use App\Models\BillingMediaAggregate;
use App\Models\BillingReservation;
use App\Models\BillingTransaction;
use App\Models\ImageGenerationRequestRecord;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ReservationSource;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
});

function mediaSource(ImageGenerationRequestRecord $request): ReservationSource
{
    return new ReservationSource('media_generation', (string) $request->getKey(), null, null, null);
}

it('posts a known media delta to wallet, periods, and the aggregate only', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $attempt = $this->mediaAttempt($request, 3000, 'USD');
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        mediaSource($request),
        '0.005',
    );
    $settled = $ledger->settle($reservation->id, null, null, (string) $attempt->getKey());

    $aggregate = BillingMediaAggregate::query()
        ->where('project_id', $project->getKey())
        ->where('api_key_id', $apiKey->getKey())
        ->firstOrFail();

    expect($settled->chargedAmount)->toBe('0.003000000000')
        ->and($settled->sourceCurrency)->toBe('USD')
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.997000000000')
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.000000000000')
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0)
        ->and($aggregate->currency)->toBe('EUR')
        ->and($aggregate->cost_category)->toBe('image_generation')
        ->and($aggregate->priced_total)->toBe('0.003000000000')
        ->and($aggregate->priced_observations)->toBe(1)
        ->and($aggregate->unknown_observations)->toBe(0)
        ->and($aggregate->held_observations)->toBe(0);
});

it('settles a submitted media attempt with no currency as an unknown cost', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $attempt = $this->mediaAttempt($request, null, null);
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        mediaSource($request),
        '0.005',
    );
    $settled = $ledger->settle($reservation->id, null, null, (string) $attempt->getKey());

    expect($settled->unknown)->toBeTrue()
        ->and($settled->sourceAmount)->toBeNull()
        ->and($settled->sourceCurrency)->toBeNull()
        ->and($settled->reason)->toBe('unknown_media_cost')
        ->and($settled->reservation->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.005000000000');
});

it('absorbs a known media reservation once and never writes a per-generation transaction', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $attempt = $this->mediaAttempt($request, 3000, 'USD');
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        mediaSource($request),
        '0.005',
    );
    $ledger->settle($reservation->id, null, null, (string) $attempt->getKey());

    $first = $ledger->absorbMediaGeneration((string) $request->getKey());
    $second = $ledger->absorbMediaGeneration((string) $request->getKey());
    $request->delete();

    $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->firstOrFail();

    expect($first->absorbed)->toBe(1)
        ->and($first->pricedTotal)->toBe('0.003000000000')
        ->and($second->absorbed)->toBe(0)
        ->and(BillingReservation::query()->whereKey($reservation->id)->exists())->toBeFalse()
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0)
        ->and($aggregate->priced_total)->toBe('0.003000000000')
        ->and($aggregate->priced_observations)->toBe(1)
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('0.997000000000');
});

it('keeps an unknown media hold reserved after purge without any source identifier', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        mediaSource($request),
        '0.005',
    );
    $settled = $ledger->settle($reservation->id);

    expect($settled->unknown)->toBeTrue()
        ->and($settled->reservation->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0);

    $absorbed = $ledger->absorbMediaGeneration((string) $request->getKey());
    $request->delete();

    $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->firstOrFail();

    expect($absorbed->unknownCount)->toBe(1)
        ->and($absorbed->heldTotal)->toBe('0.005000000000')
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and($aggregate->unknown_observations)->toBe(1)
        ->and($aggregate->held_observations)->toBe(1)
        ->and($aggregate->held_total)->toBe('0.005000000000')
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0);
});

it('keeps a historical hold unknown when an attempt price exists without an attestation', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $this->mediaAttempt($request, 2000, 'USD');
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        mediaSource($request),
        '0.005',
    );

    $absorbed = $ledger->absorbMediaGeneration((string) $request->getKey());
    $request->delete();

    expect($absorbed->pricedTotal)->toBe('0.000000000000')
        ->and($absorbed->unknownCount)->toBe(1)
        ->and($absorbed->heldTotal)->toBe('0.005000000000')
        ->and(BillingReservation::query()->whereKey($reservation->id)->exists())->toBeFalse()
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('1.000000000000')
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.005000000000')
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0);
});

it('sums media attempts beyond the php integer range exactly and normalizes to euro', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $this->mediaAttempt($request, PHP_INT_MAX, 'USD');
    $this->mediaAttempt($request, PHP_INT_MAX, 'EUR', 2);
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        mediaSource($request),
        '0.005',
    );

    $result = $ledger->settle($reservation->id);
    $aggregate = BillingMediaAggregate::query()->where('project_id', $project->getKey())->firstOrFail();

    expect($result->unknown)->toBeFalse()
        ->and($result->chargedAmount)->toBe('18446744073709.551614000000')
        ->and($result->sourceCurrency)->toBe('EUR')
        ->and($aggregate->priced_total)->toBe('18446744073709.551614000000')
        ->and($aggregate->priced_observations)->toBe(1)
        ->and($ledger->walletSnapshot((string) $company->getKey())->balance)->toBe('-18446744073708.551614000000')
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.000000000000');
});

it('never blocks a media graph purge on the reservation foreign key', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '1.00'));

    $request = $this->mediaRequest($project, $apiKey);
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        mediaSource($request),
        '0.005',
    );

    $request->delete();

    expect(BillingReservation::query()->whereKey($reservation->id)->exists())->toBeFalse()
        ->and($ledger->walletSnapshot((string) $company->getKey())->reserved)->toBe('0.005000000000');
});
