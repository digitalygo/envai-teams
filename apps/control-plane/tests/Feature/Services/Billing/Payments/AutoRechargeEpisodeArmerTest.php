<?php

declare(strict_types=1);

use App\Events\Billing\CompanyPostedBalanceChanged;
use App\Jobs\ProcessAutoRechargeJob;
use App\Jobs\ProcessAutoRechargeTriggerJob;
use App\Listeners\Billing\ArmAutoRechargeOnPostedBalanceChange;
use App\Models\BillingAutoRechargeSetting;
use App\Models\BillingTransaction;
use App\Models\BillingWallet;
use App\Models\Company;
use App\Models\ImageGenerationRequestRecord;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\BillingWalletService;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\Money;
use App\Services\Billing\Payments\AutoRechargeEpisodeArmer;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;
use Tests\Support\StripePaymentsFixtures;

uses(BillingFixtures::class, StripePaymentsFixtures::class);

beforeEach(function (): void {
    $this->enablePayments();
    Queue::fake();
});

function idleSetting(Company $company, array $overrides = []): BillingAutoRechargeSetting
{
    return BillingAutoRechargeSetting::query()->create(array_replace([
        'id' => 'bar_'.(string) Str::ulid(),
        'company_id' => (string) $company->getKey(),
        'enabled' => true,
        'amount' => '10.000000000000',
        'threshold' => '5.000000000000',
        'state' => BillingAutoRechargeSetting::STATE_IDLE,
        'armed' => false,
        'config_version' => 1,
        'consent_version' => 'consent',
        'consent_at' => now(),
    ], $overrides));
}

function armerMediaSource(ImageGenerationRequestRecord $request): ReservationSource
{
    return new ReservationSource('media_generation', (string) $request->getKey(), null, null, null);
}

it('emits a posted balance event only when the posted amount changes', function (): void {
    Event::fake([CompanyPostedBalanceChanged::class]);

    $company = $this->billingCompany();
    $wallet = $this->walletWithCustomer($company, true);
    $wallet->forceFill(['balance_amount' => '4.000000000000', 'revision' => 2])->save();

    DB::transaction(function () use ($wallet): void {
        app(BillingWalletService::class)->apply(
            $wallet,
            Money::fromDecimal('-1.000000000000'),
            Money::zero(),
        );
    });

    Event::assertDispatched(CompanyPostedBalanceChanged::class, function (CompanyPostedBalanceChanged $event) use ($company): bool {
        return $event->companyId === (string) $company->getKey()
            && $event->before === '4.000000000000'
            && $event->after === '3.000000000000'
            && $event->revision === '3';
    });

    Event::fake([CompanyPostedBalanceChanged::class]);

    DB::transaction(function () use ($wallet): void {
        app(BillingWalletService::class)->apply(
            $wallet->refresh(),
            Money::zero(),
            Money::fromDecimal('1.000000000000'),
        );
    });

    Event::assertNotDispatched(CompanyPostedBalanceChanged::class);
});

it('opens one episode only when the posted balance crosses below the threshold', function (): void {
    $company = $this->billingCompany();
    $wallet = $this->walletWithCustomer($company, true);
    $wallet->forceFill(['balance_amount' => '4.000000000000', 'revision' => 2])->save();
    $setting = idleSetting($company);

    $companyId = app(AutoRechargeEpisodeArmer::class)->armForPostedBalance(
        (string) $company->getKey(),
        '5.000000000000',
        '4.000000000000',
        '2',
    );

    expect($companyId)->toBe((string) $company->getKey())
        ->and($setting->refresh()->state)->toBe(BillingAutoRechargeSetting::STATE_ARMED)
        ->and($setting->armed)->toBeTrue()
        ->and($setting->episode_id)->toStartWith('arep_')
        ->and($setting->episode_opened_at)->not->toBeNull()
        ->and($setting->episode_closed_at)->toBeNull();

    Queue::assertPushed(ProcessAutoRechargeJob::class, 1);
    Queue::assertPushed(ProcessAutoRechargeJob::class, fn (ProcessAutoRechargeJob $job): bool => $job->companyId === (string) $company->getKey());
});

it('does not open a second episode when the balance was already below the threshold', function (): void {
    $company = $this->billingCompany();
    $wallet = $this->walletWithCustomer($company, true);
    $wallet->forceFill(['balance_amount' => '3.000000000000', 'revision' => 2])->save();
    $setting = idleSetting($company);

    expect(app(AutoRechargeEpisodeArmer::class)->armForPostedBalance(
        (string) $company->getKey(),
        '4.000000000000',
        '3.000000000000',
        '2',
    ))->toBeNull()
        ->and($setting->refresh()->state)->toBe(BillingAutoRechargeSetting::STATE_IDLE)
        ->and($setting->armed)->toBeFalse()
        ->and($setting->episode_id)->toBeNull();

    Queue::assertNotPushed(ProcessAutoRechargeJob::class);
});

it('does not arm a second episode while one is already armed', function (): void {
    $company = $this->billingCompany();
    $wallet = $this->walletWithCustomer($company, true);
    $wallet->forceFill(['balance_amount' => '4.000000000000', 'revision' => 2])->save();
    $setting = idleSetting($company);

    app(AutoRechargeEpisodeArmer::class)->armForPostedBalance((string) $company->getKey(), '5.000000000000', '4.000000000000', '2');
    $episodeId = $setting->refresh()->episode_id;

    expect(app(AutoRechargeEpisodeArmer::class)->armForPostedBalance(
        (string) $company->getKey(),
        '5.000000000000',
        '4.000000000000',
        '3',
    ))->toBeNull()
        ->and($setting->refresh()->episode_id)->toBe($episodeId)
        ->and($setting->state)->toBe(BillingAutoRechargeSetting::STATE_ARMED);

    Queue::assertPushed(ProcessAutoRechargeJob::class, 1);
});

it('ignores posted credits and reserved-only wallet changes', function (): void {
    $company = $this->billingCompany();
    $wallet = $this->walletWithCustomer($company, true);
    $wallet->forceFill(['balance_amount' => '100.000000000000', 'revision' => 2])->save();
    idleSetting($company);

    expect(app(AutoRechargeEpisodeArmer::class)->armForPostedBalance(
        (string) $company->getKey(),
        '99.000000000000',
        '100.000000000000',
        '3',
    ))->toBeNull();

    Queue::assertNotPushed(ProcessAutoRechargeJob::class);
});

it('arms from a media posted cross without any individual consumption transaction', function (): void {
    $company = $this->billingCompany();
    $admin = $this->billingAdmin($company);
    [$project, $apiKey, $workspace] = $this->billingProject($company, $admin);
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($company, '6.00'));
    $setting = idleSetting($company);

    $request = $this->mediaRequest($project, $apiKey);
    $attempt = $this->mediaAttempt($request, 1_500_000, 'USD');
    $turnId = 'turn_'.(string) Str::ulid();
    $reservation = $ledger->reserve(
        $this->billingContext($company, $project, $apiKey, $workspace, $turnId),
        armerMediaSource($request),
        '1.500',
    );
    $ledger->settle($reservation->id, null, null, (string) $attempt->getKey());

    $wallet = BillingWallet::query()->where('company_id', $company->getKey())->sole();
    $companyId = app(AutoRechargeEpisodeArmer::class)->armForPostedBalance(
        (string) $company->getKey(),
        '6.000000000000',
        (string) $wallet->balance_amount,
        (string) $wallet->revision,
    );

    expect($wallet->balance_amount)->toBe('4.500000000000')
        ->and(BillingTransaction::query()->where('kind', 'consumption')->count())->toBe(0)
        ->and($companyId)->toBe((string) $company->getKey())
        ->and($setting->refresh()->state)->toBe(BillingAutoRechargeSetting::STATE_ARMED);

    Queue::assertPushed(ProcessAutoRechargeJob::class, 1);
});

it('does not arm while the wallet requires financial review', function (): void {
    $company = $this->billingCompany();
    $wallet = $this->walletWithCustomer($company, true);
    $wallet->forceFill([
        'balance_amount' => '4.000000000000',
        'revision' => 2,
        'financial_state' => 'review_required',
        'financial_review_reason' => 'refund_partial',
    ])->save();
    $setting = idleSetting($company);

    expect(app(AutoRechargeEpisodeArmer::class)->armForPostedBalance(
        (string) $company->getKey(),
        '5.000000000000',
        '4.000000000000',
        '2',
    ))->toBeNull()
        ->and($setting->refresh()->state)->toBe(BillingAutoRechargeSetting::STATE_IDLE);

    Queue::assertNotPushed(ProcessAutoRechargeJob::class);
});

it('queues the automatic threshold trigger from the posted balance event', function (): void {
    $company = $this->billingCompany();
    $event = new CompanyPostedBalanceChanged(
        (string) $company->getKey(),
        '5.000000000000',
        '4.000000000000',
        '2',
    );

    app(ArmAutoRechargeOnPostedBalanceChange::class)->handle($event);

    Queue::assertPushed(ProcessAutoRechargeTriggerJob::class, function (ProcessAutoRechargeTriggerJob $job) use ($company): bool {
        return $job->companyId === (string) $company->getKey()
            && $job->before === '5.000000000000'
            && $job->after === '4.000000000000'
            && $job->revision === '2';
    });
});
