<?php

declare(strict_types=1);

require_once __DIR__.'/../../../Support/ConversionFixtures.php';

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiInvocation;
use App\Models\BillingReservation;
use App\Models\BillingWallet;
use App\Models\FileConversionAttempt;
use App\Models\Project;
use App\Services\Billing\BillingLedger;
use App\Services\Wiki\Conversion\ConversionAttempts;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionRunner;
use App\Services\Wiki\ManagedFilesystem;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
    config()->set('wiki_conversion.mistral.api_key', 'test-api-key');
    config()->set('wiki_conversion.mistral.account_id', 'test-account');
    config()->set('wiki_conversion.mistral.limits_verified', true);
    config()->set('wiki_conversion.mistral.tariff', null);
    Storage::fake('s3');
    Http::fake();
});

it('admits OCR without a monetary hold, settles observed cost, and releases only a proven no-call', function (): void {
    [$source, $job] = conversionSource('docx bytes', 'docx');
    $project = Project::query()->findOrFail($source->project_id);
    $company = $project->company;
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));
    config()->set('wiki_conversion.mistral.tariff', [
        'id' => 'mistral-ocr-4-1-pages',
        'version' => '2026-10',
        'provider_account' => 'test-account',
        'model' => 'mistral-ocr-4-1',
        'unit' => 'pages_processed',
        'currency' => 'USD',
        'unit_price' => '0.001',
        'minimum_units' => '1',
        'rounding_step' => '1',
    ]);
    $claim = app(ConversionClaims::class)->acquire($job->getKey());
    $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', ['expected_pdf_pages' => null]);
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();

    expect($reservation->max_amount)->toBe('0.000000000000')
        ->and($reservation->admission_mode)->toBe(BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD)
        ->and($reservation->status)->toBe('held')
        ->and(BillingWallet::query()->where('company_id', $company->getKey())->value('reserved_amount'))->toBe('0.000000000000')
        ->and((string) AiInvocation::query()->findOrFail($attempt->invocation_id)->requested_model)->toBe('mistral-ocr-4-1');

    app(ConversionAttempts::class)->begin($source, $claim, $attempt);
    app(ConversionAttempts::class)->recordResult($attempt, ['pages_processed' => 5], 'mistral-ocr-4-1');

    expect(BillingReservation::query()->whereKey($reservation->getKey())->value('status'))->toBe('settled')
        ->and(BillingWallet::query()->where('company_id', $company->getKey())->value('balance_amount'))->toBe('0.995000000000')
        ->and(BillingWallet::query()->where('company_id', $company->getKey())->value('reserved_amount'))->toBe('0.000000000000');

    [$unsubmittedSource, $unsubmittedJob] = conversionSource('docx bytes', 'docx');
    $unsubmittedProject = Project::query()->findOrFail($unsubmittedSource->project_id);
    $unsubmittedCompany = $unsubmittedProject->company;
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($unsubmittedCompany, '1.00'));
    $unsubmittedClaim = app(ConversionClaims::class)->acquire($unsubmittedJob->getKey());
    $unsubmittedAttempt = app(ConversionAttempts::class)->prepare($unsubmittedSource, $unsubmittedClaim, 'mistral', ['expected_pdf_pages' => null]);
    $walletRevisionBeforeRelease = BillingWallet::query()->where('company_id', $unsubmittedCompany->getKey())->value('revision');
    app(ConversionAttempts::class)->cancelUnsubmitted($unsubmittedJob->fresh());

    expect(BillingReservation::query()->where('invocation_id', $unsubmittedAttempt->invocation_id)->value('status'))->toBe('released')
        ->and(BillingReservation::query()->where('invocation_id', $unsubmittedAttempt->invocation_id)->value('max_amount'))->toBe('0.000000000000')
        ->and(BillingWallet::query()->where('company_id', $unsubmittedCompany->getKey())->value('reserved_amount'))->toBe('0.000000000000')
        ->and(BillingWallet::query()->where('company_id', $unsubmittedCompany->getKey())->value('revision'))->toBe($walletRevisionBeforeRelease);
});

it('reserves the exact ceiling of a fractional ElevenLabs conversion rounding step', function (): void {
    [$source, $job] = conversionSource('audio bytes', 'mp3');
    $project = Project::query()->findOrFail($source->project_id);
    $company = $project->company;
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($company, '1.00'));
    config()->set('wiki_conversion.elevenlabs.account_id', 'account-one');
    config()->set('wiki_conversion.elevenlabs.tariff', [
        'id' => 'elevenlabs-scribe-v2-file',
        'version' => '2026-10',
        'provider_account' => 'account-one',
        'model' => 'scribe_v2',
        'unit' => 'audio_duration_secs',
        'currency' => 'USD',
        'unit_price' => '0.000000000001',
        'minimum_units' => '1',
        'rounding_step' => '2',
        'max_units' => '5.1',
    ]);
    $claim = app(ConversionClaims::class)->acquire($job->getKey());
    $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'elevenlabs', []);
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();

    expect($reservation->max_amount)->toBe('0.000000000006')
        ->and($reservation->admission_mode)->toBe(BillingReservation::ADMISSION_MODE_RESERVED)
        ->and($reservation->status)->toBe('held');
});

it('refuses an unpriced OCR dispatch before making an HTTP request', function (): void {
    [$source, $job] = conversionSource('docx bytes', 'docx');
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn (): string => 'https://signed.example/docx');
    app()->instance(ManagedFilesystem::class, new ConversionTestFilesystem);

    (new ConvertWikiSource($job->id))->handle(app(ConversionRunner::class));

    expect($job->fresh()->error_code)->toBe('billing_quote_unavailable')
        ->and($source->fresh()->conversion_status)->toBe('failed')
        ->and(AiInvocation::query()->count())->toBe(0)
        ->and(FileConversionAttempt::query()->count())->toBe(0)
        ->and(BillingReservation::query()->count())->toBe(0);

    Http::assertNothingSent();
});
