<?php

declare(strict_types=1);

require_once __DIR__.'/../../../Support/ConversionFixtures.php';
require_once __DIR__.'/../../../Support/ChatAttachmentFixtures.php';

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiInvocation;
use App\Models\AiUsageScope;
use App\Models\ApiKey;
use App\Models\BillingReservation;
use App\Models\BillingSpendPeriod;
use App\Models\BillingWallet;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Models\Project;
use App\Models\UsageCostObservation;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\BillingWalletService;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\Integration\BillingIntegrationService;
use App\Services\Wiki\Conversion\ConversionAttempts;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConversionRunner;
use App\Services\Wiki\ManagedFilesystem;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Tests\Support\BillingFixtures;

uses(BillingFixtures::class);

beforeEach(function (): void {
    config()->set('billing.enabled', true);
    config()->set('wiki_conversion.mistral.api_key', 'test-api-key');
    config()->set('wiki_conversion.mistral.account_id', 'test-account');
    config()->set('wiki_conversion.mistral.limits_verified', true);
    config()->set('wiki_conversion.mistral.tariff', null);
    Storage::fake('s3');
    Http::preventStrayRequests();
});

function mistralNoHoldTariff(array $overrides = []): array
{
    return array_merge([
        'id' => 'mistral-ocr-4-1-pages',
        'version' => 'ocr41-standard-2026-11-v1',
        'provider_account' => 'test-account',
        'model' => 'mistral-ocr-4-1',
        'unit' => 'pages_processed',
        'currency' => 'USD',
        'unit_price' => '0.004',
        'minimum_units' => '1',
        'rounding_step' => '1',
    ], $overrides);
}

function mistralNoHoldConfigure(array $overrides = []): void
{
    config()->set('wiki_conversion.mistral.tariff', mistralNoHoldTariff($overrides));
}

function mistralNoHoldSource(string $format = 'docx', string $content = 'docx bytes'): array
{
    [$source, $job] = conversionSource($content, $format);

    return [$source, $job, Project::query()->with('company')->findOrFail($source->project_id)];
}

function mistralNoHoldPrepare(WikiSource $source, FileConversionJob $job, ?int $expectedPages = null): array
{
    $claim = app(ConversionClaims::class)->acquire($job->getKey());
    $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', ['expected_pdf_pages' => $expectedPages]);

    return [$claim, $attempt];
}

function mistralNoHoldContext(Project $project, WikiSource $source, FileConversionJob $claim, AiInvocation $invocation): array
{
    return [
        new ReservationContext(
            (string) $project->company_id,
            (string) $source->project_id,
            (string) $source->api_key_id,
            (string) $source->workspace_id,
            null,
            null,
            'upload',
            (string) $source->getKey(),
        ),
        new ReservationSource(
            'ai_invocation',
            (string) $invocation->getKey(),
            (string) $invocation->owner_token,
            (string) $claim->claim_token,
            (int) $claim->fence,
        ),
    ];
}

function mistralNoHoldExpireOwner(FileConversionJob $job, FileConversionAttempt $attempt): void
{
    $expiredAt = now()->subMinute();
    DB::table('file_conversion_jobs')->where('id', $job->getKey())->update(['lease_expires_at' => $expiredAt]);
    DB::table('ai_invocations')->where('id', $attempt->invocation_id)->update(['lease_expires_at' => $expiredAt]);
}

function mistralNoHoldAdditionalSource(WikiSource $template, string $content): array
{
    $source = WikiSource::query()->create([
        'workspace_id' => $template->workspace_id,
        'project_id' => $template->project_id,
        'api_key_id' => $template->api_key_id,
        'created_by_user_id' => null,
        'original_name' => 'source.docx',
        'mime_type' => 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
        'byte_size' => strlen($content),
        'original_sha256' => hash('sha256', $content),
        'storage_disk' => 's3',
        'storage_key' => 'wiki-originals/'.$template->project_id.'/'.$template->workspace_id.'/'.Str::ulid().'/original',
        'canonical_raw_path' => 'raw/pending.md',
        'metadata' => ['format' => 'docx'],
    ]);
    $source->update(['canonical_raw_path' => 'raw/'.$source->id.'.md']);
    AiUsageScope::query()->create([
        'project_id' => $source->project_id,
        'api_key_id' => $source->api_key_id,
        'actor_user_id' => null,
        'workspace_id' => $source->workspace_id,
        'chat_id' => null,
        'origin_type' => 'upload',
        'origin_id' => $source->id,
    ]);
    Storage::disk('s3')->put($source->storage_key, $content);
    $job = FileConversionJob::query()->create(['file_id' => $source->id, 'converter' => 'native_text', 'converter_version' => '1', 'mutation_id' => 'wmut_'.Str::ulid()]);

    return [$source, $job];
}

it('admits PDF and DOCX Mistral OCR without a monetary hold or page maximum', function (string $format, ?int $pages, array $overrides): void {
    mistralNoHoldConfigure($overrides);
    [$source, $job, $project] = mistralNoHoldSource($format);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [, $attempt] = mistralNoHoldPrepare($source, $job, $pages);
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();
    $wallet = BillingWallet::query()->where('company_id', $project->company_id)->firstOrFail();

    expect($reservation->max_amount)->toBe('0.000000000000')
        ->and($reservation->admission_mode)->toBe(BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD)
        ->and($reservation->status)->toBe(BillingReservation::STATUS_HELD)
        ->and($wallet->reserved_amount)->toBe('0.000000000000')
        ->and($wallet->balance_amount)->toBe('1.000000000000');

    Http::assertNothingSent();
})->with([
    'pdf without a maximum' => ['pdf', 2, []],
    'docx without a maximum' => ['docx', null, []],
    'pdf with an invalid maximum below its pages' => ['pdf', 2, ['max_units' => '0']],
    'docx with an invalid maximum' => ['docx', null, ['max_units' => 'not-a-number']],
]);

it('settles the full OCR actual cost above the wallet and both caps', function (): void {
    mistralNoHoldConfigure(['unit_price' => '0.01']);
    [$source, $job, $project] = mistralNoHoldSource();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($project->company, '0.01'));
    $admin = $this->billingAdmin($project->company);
    $ledger->setLimit((string) $project->getKey(), null, '0.005', null, $admin);
    $ledger->setLimit((string) $project->getKey(), (string) $source->api_key_id, '0.005', null, $admin);
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();

    app(ConversionAttempts::class)->begin($source, $claim, $attempt);
    app(ConversionAttempts::class)->recordResult($attempt, ['pages_processed' => 3], 'mistral-ocr-4-1');

    $reservation->refresh();
    $wallet = BillingWallet::query()->where('company_id', $project->company_id)->firstOrFail();
    $projectPeriod = BillingSpendPeriod::query()->findOrFail($reservation->project_period_id);
    $keyPeriod = BillingSpendPeriod::query()->findOrFail($reservation->api_key_period_id);

    expect($reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($reservation->settled_amount)->toBe('0.030000000000')
        ->and($reservation->max_amount)->toBe('0.000000000000')
        ->and($wallet->balance_amount)->toBe('-0.020000000000')
        ->and($wallet->reserved_amount)->toBe('0.000000000000')
        ->and($projectPeriod->spent_amount)->toBe('0.030000000000')
        ->and($keyPeriod->spent_amount)->toBe('0.030000000000');
});

it('runs DOCX OCR through the conversion runner without a page bound and settles reported pages', function (): void {
    mistralNoHoldConfigure(['unit_price' => '0.01']);
    [$source, $job, $project] = mistralNoHoldSource();
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '0.10'));
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn (): string => 'https://signed.example/document.docx');
    app()->instance(ManagedFilesystem::class, new ConversionTestFilesystem);
    Http::fake(['api.mistral.ai/*' => Http::response([
        'model' => 'mistral-ocr-4-1',
        'pages' => [
            ['index' => 0, 'markdown' => 'first page', 'images' => []],
            ['index' => 1, 'markdown' => 'second page', 'images' => []],
            ['index' => 2, 'markdown' => 'third page', 'images' => []],
        ],
        'usage_info' => ['pages_processed' => 3],
    ], 200, ['x-request-id' => 'mistral-nohold-request'])]);

    (new ConvertWikiSource($job->getKey()))->handle(app(ConversionRunner::class));

    $attempt = FileConversionAttempt::query()->where('conversion_job_id', $job->getKey())->firstOrFail();
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();

    expect([
        $job->fresh()->status,
        $job->fresh()->error_code,
        $attempt->fresh()->status,
        AiInvocation::query()->findOrFail($attempt->invocation_id)->status,
        AiInvocation::query()->findOrFail($attempt->invocation_id)->error_code,
    ])->toBe(['completed', null, 'completed', 'completed', null]);

    expect($attempt->metadata['expected_pdf_pages'])->toBeNull()
        ->and($attempt->metadata['tariff'])->not->toHaveKey('max_units')
        ->and($job->fresh()->status)->toBe('completed')
        ->and($reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($reservation->settled_amount)->toBe('0.030000000000')
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('balance_amount'))->toBe('0.070000000000')
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('reserved_amount'))->toBe('0.000000000000');

    Http::assertSent(fn ($request): bool => $request['model'] === 'mistral-ocr-4-1' && ! isset($request['pages']));
    Http::assertSentCount(1);
});

it('keeps unknown OCR outcomes uncharged and reconciles later known usage without replay', function (): void {
    mistralNoHoldConfigure(['unit_price' => '0.01']);
    [$source, $job, $project] = mistralNoHoldSource();
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '0.10'));
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn (): string => 'https://signed.example/document.docx');
    app()->instance(ManagedFilesystem::class, new ConversionTestFilesystem);
    $providerRequests = 0;
    Http::fake(['api.mistral.ai/*' => function () use (&$providerRequests): never {
        $providerRequests++;

        throw new ConnectionException('synthetic unknown submission outcome');
    }]);

    (new ConvertWikiSource($job->getKey()))->handle(app(ConversionRunner::class));

    $attempt = FileConversionAttempt::query()->where('conversion_job_id', $job->getKey())->firstOrFail();
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();

    expect($reservation->status)->toBe(BillingReservation::STATUS_UNKNOWN)
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('balance_amount'))->toBe('0.100000000000')
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('reserved_amount'))->toBe('0.000000000000');

    expect($providerRequests)->toBe(1);
    (new ConvertWikiSource($job->getKey()))->handle(app(ConversionRunner::class));
    expect($providerRequests)->toBe(1);

    app(ConversionAttempts::class)->recordResult($attempt->fresh(), ['pages_processed' => 3], 'mistral-ocr-4-1');
    app(ConversionAttempts::class)->recordResult($attempt->fresh(), ['pages_processed' => 3], 'mistral-ocr-4-1');

    $reservation->refresh();
    expect($reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($reservation->settled_amount)->toBe('0.030000000000')
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('balance_amount'))->toBe('0.070000000000')
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('reserved_amount'))->toBe('0.000000000000')
        ->and(DB::table('billing_transactions')->where('reservation_id', $reservation->getKey())->where('kind', 'consumption')->count())->toBe(1);
});

it('refreshes ownership for expired prepared OCR admissions without changing admission economics', function (bool $legacy): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($project->company, '1.00'));
    $admin = $this->billingAdmin($project->company);
    $ledger->setLimit((string) $project->getKey(), null, '0.50', null, $admin);
    $ledger->setLimit((string) $project->getKey(), (string) $source->api_key_id, '0.50', null, $admin);
    [$oldClaim, $attempt] = mistralNoHoldPrepare($source, $job);
    $invocation = AiInvocation::query()->findOrFail($attempt->invocation_id);

    if ($legacy) {
        BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->delete();
        [$context, $admissionSource] = mistralNoHoldContext($project, $source, $oldClaim, $invocation);
        $ledger->reserve($context, $admissionSource, '0.005', 'invocation:'.$attempt->invocation_id);
    }

    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();
    $preservedReservation = [
        'id' => (string) $reservation->getKey(),
        'admission_mode' => $reservation->admission_mode,
        'max_amount' => (string) $reservation->max_amount,
        'status' => $reservation->status,
        'project_period_id' => $reservation->project_period_id,
        'api_key_period_id' => $reservation->api_key_period_id,
        'currency' => $reservation->currency,
        'idempotency_key' => $reservation->idempotency_key,
        'held_at' => $reservation->held_at->format('Y-m-d H:i:s.uP'),
        'company_id' => $reservation->company_id,
        'project_id' => $reservation->project_id,
        'api_key_id' => $reservation->api_key_id,
        'workspace_id' => $reservation->workspace_id,
    ];
    $tariff = $attempt->fresh()->metadata['tariff'];
    $reservedBefore = BillingWallet::query()->where('company_id', $project->company_id)->value('reserved_amount');
    mistralNoHoldExpireOwner($job, $attempt);

    $claim = app(ConversionClaims::class)->acquire($job->getKey());
    $invocation->refresh();
    $reservation->refresh();

    expect($claim)->not->toBeNull()
        ->and($claim->claim_token)->not->toBe($oldClaim->claim_token)
        ->and($claim->fence)->toBe($oldClaim->fence + 1)
        ->and($invocation->owner_token)->toBe($claim->claim_token)
        ->and($invocation->lease_expires_at->equalTo($claim->lease_expires_at))->toBeTrue()
        ->and($reservation->owner_token)->toBe($claim->claim_token)
        ->and($reservation->claim_token)->toBe($claim->claim_token)
        ->and($reservation->fence)->toBe($claim->fence)
        ->and([
            'id' => (string) $reservation->getKey(),
            'admission_mode' => $reservation->admission_mode,
            'max_amount' => (string) $reservation->max_amount,
            'status' => $reservation->status,
            'project_period_id' => $reservation->project_period_id,
            'api_key_period_id' => $reservation->api_key_period_id,
            'currency' => $reservation->currency,
            'idempotency_key' => $reservation->idempotency_key,
            'held_at' => $reservation->held_at->format('Y-m-d H:i:s.uP'),
            'company_id' => $reservation->company_id,
            'project_id' => $reservation->project_id,
            'api_key_id' => $reservation->api_key_id,
            'workspace_id' => $reservation->workspace_id,
        ])->toBe($preservedReservation)
        ->and($attempt->fresh()->metadata['tariff'])->toBe($tariff)
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('reserved_amount'))->toBe($reservedBefore);

    expect(fn () => app(ConversionAttempts::class)->begin($source, $oldClaim, $attempt))
        ->toThrow(ConversionException::class, 'conversion_claim_lost');

    app(ConversionAttempts::class)->begin($source, $claim, $attempt);

    expect($attempt->fresh()->status)->toBe('submitting')
        ->and(AiInvocation::query()->findOrFail($attempt->invocation_id)->status)->toBe('submitting');

    Http::assertNothingSent();
})->with(['no-hold admission' => [false], 'legacy nonzero reservation' => [true]]);

it('rejects a forged current claim when refreshing prepared OCR ownership', function (): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$previousClaim, $attempt] = mistralNoHoldPrepare($source, $job);
    mistralNoHoldExpireOwner($job, $attempt);
    $previous = $job->fresh();

    $databaseNow = now()->toImmutable();
    $currentClaimToken = (string) Str::uuid();
    DB::table('file_conversion_jobs')->where('id', $job->getKey())->update([
        'claim_token' => $currentClaimToken,
        'lease_expires_at' => $databaseNow->addMinutes(10),
        'fence' => $previousClaim->fence + 1,
        'status' => 'running',
    ]);

    $current = $job->fresh();
    $forgedCurrent = clone $current;
    $forgedCurrent->claim_token = 'forged-current-claim';

    DB::transaction(fn () => app(BillingIntegrationService::class)->refreshPreparedMistralOcrOwnership(
        $source,
        $previous,
        $forgedCurrent,
        $databaseNow,
    ));

    $invocation = AiInvocation::query()->findOrFail($attempt->invocation_id);
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();

    expect($invocation->owner_token)->toBe($previousClaim->claim_token)
        ->and($invocation->status)->toBe('prepared')
        ->and($attempt->fresh()->status)->toBe('prepared')
        ->and($reservation->owner_token)->toBe($previousClaim->claim_token)
        ->and($reservation->claim_token)->toBe($previousClaim->claim_token)
        ->and($reservation->fence)->toBe($previousClaim->fence)
        ->and($reservation->status)->toBe(BillingReservation::STATUS_HELD);

    Http::assertNothingSent();
});

it('does not refresh prepared OCR ownership when submission or accounting evidence exists', function (string $evidence): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$oldClaim, $attempt] = mistralNoHoldPrepare($source, $job);
    $invocation = AiInvocation::query()->findOrFail($attempt->invocation_id);
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();

    if ($evidence === 'submitting') {
        DB::table('file_conversion_attempts')->where('id', $attempt->getKey())->update(['status' => 'submitting']);
        DB::table('ai_invocations')->where('id', $invocation->getKey())->update(['status' => 'submitting']);
    } elseif ($evidence === 'unknown') {
        DB::table('file_conversion_attempts')->where('id', $attempt->getKey())->update(['status' => 'outcome_unknown']);
        DB::table('ai_invocations')->where('id', $invocation->getKey())->update(['status' => 'outcome_unknown']);
    } elseif ($evidence === 'provider request id') {
        DB::table('file_conversion_attempts')->where('id', $attempt->getKey())->update(['request_id' => 'mistral-request']);
        DB::table('ai_invocations')->where('id', $invocation->getKey())->update(['provider_request_id' => 'mistral-request']);
    } elseif ($evidence === 'callback receipt') {
        DB::table('file_conversion_attempts')->where('id', $attempt->getKey())->update([
            'callback_storage_key' => 'wiki-conversion-spool/receipt.json',
            'callback_sha256' => str_repeat('a', 64),
            'callback_received_at' => now(),
        ]);
    } elseif ($evidence === 'spool receipt') {
        Storage::disk('s3')->put(
            'wiki-conversion-spool/'.$source->workspace_id.'/'.$source->getKey().'/'.$attempt->getKey().'/'.str_repeat('b', 64).'.json',
            '{}',
        );
    } elseif ($evidence === 'usage observation') {
        UsageCostObservation::query()->create([
            'invocation_id' => $invocation->getKey(),
            'observation_key' => 'recovery-proof',
            'payload_hash' => str_repeat('c', 64),
            'provenance' => 'unknown',
            'reason' => 'provider_submission_outcome_unknown',
            'observed_at' => now(),
        ]);
    } else {
        throw new InvalidArgumentException('unknown evidence case');
    }

    mistralNoHoldExpireOwner($job, $attempt);
    $claim = app(ConversionClaims::class)->acquire($job->getKey());
    $invocation->refresh();
    $reservation->refresh();

    expect($claim)->not->toBeNull()
        ->and($invocation->owner_token)->toBe($oldClaim->claim_token)
        ->and($reservation->owner_token)->toBe($oldClaim->claim_token)
        ->and($reservation->claim_token)->toBe($oldClaim->claim_token)
        ->and($reservation->fence)->toBe($oldClaim->fence);

    if (in_array($evidence, ['submitting', 'unknown'], true)) {
        expect(fn () => app(ConversionAttempts::class)->begin($source, $claim, $attempt))
            ->toThrow(ConversionException::class, 'provider_submission_not_permitted');
    } else {
        expect($this->billingException(fn () => app(ConversionAttempts::class)->begin($source, $claim, $attempt))->errorCode)
            ->toBe('billing_source_unbound');
    }

    Http::assertNothingSent();
})->with([
    'submitting' => ['submitting'],
    'unknown' => ['unknown'],
    'provider request id' => ['provider request id'],
    'callback receipt' => ['callback receipt'],
    'spool receipt' => ['spool receipt'],
    'usage observation' => ['usage observation'],
]);

it('replays an OCR admission and repeated settlement without switching mode or double debiting', function (): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();
    [$context, $admissionSource] = mistralNoHoldContext($project, $source, $claim, AiInvocation::query()->findOrFail($attempt->invocation_id));
    $replayed = app(BillingLedger::class)->admitMistralOcr($context, $admissionSource, 'invocation:'.$attempt->invocation_id);

    $replayedBySource = app(BillingLedger::class)->admitMistralOcr($context, $admissionSource, 'different-key');
    expect($replayed->id)->toBe((string) $reservation->getKey())
        ->and(DB::table('billing_reservations')->where('id', $replayed->id)->value('admission_mode'))->toBe(BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD)
        ->and(array_key_exists('admission_mode', $replayed->toArray()))->toBeFalse()
        ->and($replayedBySource->id)->toBe((string) $reservation->getKey())
        ->and($this->billingException(fn (): mixed => app(BillingLedger::class)->admitMistralOcr($context, $admissionSource, ''))->errorCode)->toBe('billing_reservation_conflict');

    app(ConversionAttempts::class)->begin($source, $claim, $attempt);
    app(ConversionAttempts::class)->recordResult($attempt, ['pages_processed' => 2], 'mistral-ocr-4-1');
    app(ConversionAttempts::class)->recordResult($attempt, ['pages_processed' => 2], 'mistral-ocr-4-1');

    expect(BillingReservation::query()->count())->toBe(1)
        ->and(BillingReservation::query()->whereKey($reservation->getKey())->value('status'))->toBe(BillingReservation::STATUS_SETTLED)
        ->and(BillingReservation::query()->whereKey($reservation->getKey())->value('settled_amount'))->toBe('0.008000000000')
        ->and(BillingReservation::query()->whereKey($reservation->getKey())->value('admission_mode'))->toBe(BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD)
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('balance_amount'))->toBe('0.992000000000');
});

it('admits two OCR jobs without holding funds and lets their settlement exhaust the next admission', function (): void {
    mistralNoHoldConfigure(['unit_price' => '0.01']);
    [$source, $job, $project] = mistralNoHoldSource();
    [$secondSource, $secondJob] = mistralNoHoldAdditionalSource($source, 'second docx bytes');
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '0.02'));
    [$firstClaim, $firstAttempt] = mistralNoHoldPrepare($source, $job);
    [$secondClaim, $secondAttempt] = mistralNoHoldPrepare($secondSource, $secondJob);

    expect(BillingReservation::query()->count())->toBe(2)
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('reserved_amount'))->toBe('0.000000000000')
        ->and(BillingReservation::query()->whereIn('status', [BillingReservation::STATUS_HELD])->count())->toBe(2);

    app(ConversionAttempts::class)->begin($source, $firstClaim, $firstAttempt);
    app(ConversionAttempts::class)->begin($secondSource, $secondClaim, $secondAttempt);
    app(ConversionAttempts::class)->recordResult($firstAttempt, ['pages_processed' => 2], 'mistral-ocr-4-1');
    app(ConversionAttempts::class)->recordResult($secondAttempt, ['pages_processed' => 2], 'mistral-ocr-4-1');

    expect(BillingWallet::query()->where('company_id', $project->company_id)->value('balance_amount'))->toBe('-0.020000000000');

    [$thirdSource, $thirdJob] = mistralNoHoldAdditionalSource($source, 'third docx bytes');
    $thirdClaim = app(ConversionClaims::class)->acquire($thirdJob->getKey());

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->prepare($thirdSource, $thirdClaim, 'mistral', []))->errorCode)
        ->toBe('billing_wallet_insufficient');
});

it('rejects a zero or negative available wallet', function (bool $negative): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    $ledger = app(BillingLedger::class);

    if ($negative) {
        $ledger->creditTopup($this->verifiedTopup($project->company, '1.00'));
        BillingWallet::query()->where('company_id', $project->company_id)->update(['balance_amount' => '-0.010000000000']);
    }

    $claim = app(ConversionClaims::class)->acquire($job->getKey());

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', []))->errorCode)
        ->toBe('billing_wallet_insufficient')
        ->and(BillingReservation::query()->count())->toBe(0);
})->with(['zero' => [false], 'negative' => [true]]);

it('rejects a positive wallet whose available credit is held by another provider', function (): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($project->company, '1.00'));
    $apiKey = ApiKey::query()->findOrFail($source->api_key_id);
    $workspace = Workspace::query()->findOrFail($source->workspace_id);
    $turnId = 'turn_'.Str::ulid();
    $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
    $ledger->reserve($this->billingContext($project->company, $project, $apiKey, $workspace, $turnId), $this->billingSource($invocation), '1.00');
    $claim = app(ConversionClaims::class)->acquire($job->getKey());

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', []))->errorCode)
        ->toBe('billing_wallet_insufficient')
        ->and(BillingReservation::query()->count())->toBe(1);
});

it('rejects zero and exhausted project caps', function (bool $exhausted): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($project->company, '1.00'));
    $admin = $this->billingAdmin($project->company);
    $ledger->setLimit((string) $project->getKey(), null, $exhausted ? '0.005' : '0', null, $admin);

    if ($exhausted) {
        $apiKey = ApiKey::query()->findOrFail($source->api_key_id);
        $workspace = Workspace::query()->findOrFail($source->workspace_id);
        $turnId = 'turn_'.Str::ulid();
        $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
        $ledger->reserve($this->billingContext($project->company, $project, $apiKey, $workspace, $turnId), $this->billingSource($invocation), '0.005');
    }

    $claim = app(ConversionClaims::class)->acquire($job->getKey());

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', []))->errorCode)
        ->toBe('billing_project_limit_reached');
})->with(['zero' => [false], 'exhausted' => [true]]);

it('rejects zero and exhausted api key caps', function (bool $exhausted): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($project->company, '1.00'));
    $admin = $this->billingAdmin($project->company);
    $ledger->setLimit((string) $project->getKey(), (string) $source->api_key_id, $exhausted ? '0.005' : '0', null, $admin);

    if ($exhausted) {
        $apiKey = ApiKey::query()->findOrFail($source->api_key_id);
        $workspace = Workspace::query()->findOrFail($source->workspace_id);
        $turnId = 'turn_'.Str::ulid();
        $invocation = $this->billingInvocation($project, $apiKey, $workspace, $turnId);
        $ledger->reserve($this->billingContext($project->company, $project, $apiKey, $workspace, $turnId), $this->billingSource($invocation), '0.005');
    }

    $claim = app(ConversionClaims::class)->acquire($job->getKey());

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', []))->errorCode)
        ->toBe('billing_api_key_limit_reached');
})->with(['zero' => [false], 'exhausted' => [true]]);

it('rejects a financial review and a missing OCR tariff', function (): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($project->company, '1.00'));
    app(BillingWalletService::class)->requireFinancialReview((string) $project->company_id, 'test_review');
    $claim = app(ConversionClaims::class)->acquire($job->getKey());

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', []))->errorCode)
        ->toBe('billing_financial_review_required')
        ->and(BillingReservation::query()->count())->toBe(0);

    app(BillingWalletService::class)->clearFinancialReview((string) $project->company_id, 'test_resolved');
    config()->set('wiki_conversion.mistral.tariff', null);
    [$missingSource, $missingJob] = mistralNoHoldAdditionalSource($source, 'unpriced docx');
    $missingClaim = app(ConversionClaims::class)->acquire($missingJob->getKey());

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->prepare($missingSource, $missingClaim, 'mistral', []))->errorCode)
        ->toBe('billing_quote_unavailable')
        ->and(BillingReservation::query()->count())->toBe(0)
        ->and(AiInvocation::query()->where('origin_id', $missingSource->getKey())->count())->toBe(0);
});

it('fails closed on an invalid frozen OCR tariff', function (array $overrides): void {
    mistralNoHoldConfigure($overrides);
    [$source, $job, $project] = mistralNoHoldSource();
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    $claim = app(ConversionClaims::class)->acquire($job->getKey());

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', []))->errorCode)
        ->toBe('billing_quote_unavailable')
        ->and(BillingReservation::query()->count())->toBe(0);
})->with([
    'account' => [['provider_account' => 'other-account']],
    'model' => [['model' => 'mistral-ocr-latest']],
    'unit' => [['unit' => 'audio_duration_secs']],
    'currency' => [['currency' => 'GBP']],
    'version' => [['version' => '']],
    'price' => [['unit_price' => '0']],
    'denominator' => [['price_unit_denominator' => '0']],
]);

it('keeps the tariff frozen after admission despite a later config change', function (): void {
    mistralNoHoldConfigure(['unit_price' => '0.004']);
    [$source, $job, $project] = mistralNoHoldSource();
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);

    config()->set('wiki_conversion.mistral.tariff', mistralNoHoldTariff(['unit_price' => '0.5']));
    app(ConversionAttempts::class)->begin($source, $claim, $attempt);
    app(ConversionAttempts::class)->recordResult($attempt, ['pages_processed' => 2], 'mistral-ocr-4-1');

    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();

    expect($reservation->settled_amount)->toBe('0.008000000000')
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('balance_amount'))->toBe('0.992000000000')
        ->and($attempt->metadata['tariff']['unit_price'])->toBe('0.004');
});

it('skips billing admission and settlement when billing is disabled', function (): void {
    config()->set('billing.enabled', false);
    config()->set('wiki_conversion.mistral.tariff', null);
    [$source, $job] = mistralNoHoldSource();
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);

    app(ConversionAttempts::class)->begin($source, $claim, $attempt);
    app(ConversionAttempts::class)->recordResult($attempt, ['pages_processed' => 1], 'mistral-ocr-4-1');

    expect(BillingReservation::query()->count())->toBe(0)
        ->and(BillingWallet::query()->count())->toBe(0)
        ->and(AiInvocation::query()->findOrFail($attempt->invocation_id)->status)->toBe('completed');
});

it('rejects forged provider purpose origin source and tenant bindings', function (): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);
    $invocation = AiInvocation::query()->findOrFail($attempt->invocation_id);
    [$context, $admissionSource] = mistralNoHoldContext($project, $source, $claim, $invocation);
    $ledger = app(BillingLedger::class);

    $ledger->admitMistralOcr($context, $admissionSource, 'invocation:'.$attempt->invocation_id);

    DB::table('ai_invocations')->where('id', $invocation->getKey())->update(['provider' => 'elevenlabs']);
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr($context, $admissionSource, 'invocation:'.$attempt->invocation_id))->errorCode)
        ->toBe('billing_source_unbound');

    DB::table('ai_invocations')->where('id', $invocation->getKey())->update(['provider' => 'mistral', 'purpose' => 'transcription']);
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr($context, $admissionSource, 'invocation:'.$attempt->invocation_id))->errorCode)
        ->toBe('billing_source_mismatch');

    DB::table('ai_invocations')->where('id', $invocation->getKey())->update(['purpose' => 'ocr', 'origin_type' => 'turn']);
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr($context, $admissionSource, 'invocation:'.$attempt->invocation_id))->errorCode)
        ->toBe('billing_source_mismatch');

    DB::table('ai_invocations')->where('id', $invocation->getKey())->update(['origin_type' => 'upload', 'attempt_id' => 'wca_missing']);
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr($context, $admissionSource, 'invocation:'.$attempt->invocation_id))->errorCode)
        ->toBe('billing_source_unbound');

    DB::table('ai_invocations')->where('id', $invocation->getKey())->update(['attempt_id' => $attempt->getKey()]);
    $otherCompany = $this->billingCompany();
    $foreignContext = new ReservationContext(
        (string) $otherCompany->getKey(),
        (string) $project->getKey(),
        (string) $source->api_key_id,
        (string) $source->workspace_id,
        null,
        null,
        'upload',
        (string) $source->getKey(),
    );
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr($foreignContext, $admissionSource, 'invocation:'.$attempt->invocation_id))->errorCode)
        ->toBe('billing_source_mismatch');

    $forgedSource = new ReservationSource('ai_invocation', 'ainv_forged', 'owner_forged', 'claim_forged', 1);
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr($context, $forgedSource, 'invocation:forged'))->errorCode)
        ->toBe('billing_source_mismatch');

    $unboundSource = new ReservationSource('ai_invocation', (string) $invocation->getKey(), null, null, null);
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr($context, $unboundSource, 'invocation:unbound'))->errorCode)
        ->toBe('billing_source_unbound');

    DB::table('file_conversion_attempts')->where('id', $attempt->getKey())->update(['provider_account' => 'other-account']);
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr($context, $admissionSource, 'invocation:'.$attempt->invocation_id))->errorCode)
        ->toBe('billing_source_unbound');
});

it('rejects stale claims withdrawn sources and revoked keys on recheck', function (): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);
    $invocation = AiInvocation::query()->findOrFail($attempt->invocation_id);
    [, $admissionSource] = mistralNoHoldContext($project, $source, $claim, $invocation);
    $ledger = app(BillingLedger::class);

    DB::table('file_conversion_jobs')->where('id', $job->getKey())->update(['claim_token' => 'stale-claim']);
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr(
        mistralNoHoldContext($project, $source, $job->fresh(), $invocation)[0],
        $admissionSource,
        'invocation:'.$attempt->invocation_id,
    ))->errorCode)->toBe('billing_source_unbound');

    DB::table('file_conversion_jobs')->where('id', $job->getKey())->update(['claim_token' => $claim->claim_token]);
    DB::table('wiki_sources')->where('id', $source->getKey())->update(['lifecycle' => 'outbox', 'withdrawn_at' => now()]);
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr(
        mistralNoHoldContext($project, $source, $job->fresh(), $invocation)[0],
        $admissionSource,
        'invocation:'.$attempt->invocation_id,
    ))->errorCode)->toBe('billing_source_unbound');

    DB::table('wiki_sources')->where('id', $source->getKey())->update(['lifecycle' => 'uploaded', 'withdrawn_at' => null]);
    DB::table('api_keys')->where('id', $source->api_key_id)->update(['revoked_at' => now()]);
    expect($this->billingException(fn (): mixed => $ledger->admitMistralOcr(
        mistralNoHoldContext($project, $source, $job->fresh(), $invocation)[0],
        $admissionSource,
        'invocation:'.$attempt->invocation_id,
    ))->errorCode)->toBe('billing_api_key_not_found');
});

it('rejects missing or released OCR admissions before provider submission', function (): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    config()->set('billing.enabled', false);
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);
    config()->set('billing.enabled', true);

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->begin($source, $claim, $attempt))->errorCode)
        ->toBe('billing_reservation_required')
        ->and($attempt->fresh()->status)->toBe('prepared');

    [$releasedSource, $releasedJob] = mistralNoHoldAdditionalSource($source, 'released admission source');
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$releasedClaim, $releasedAttempt] = mistralNoHoldPrepare($releasedSource, $releasedJob);
    $reservation = BillingReservation::query()->where('invocation_id', $releasedAttempt->invocation_id)->firstOrFail();
    DB::table('billing_reservations')->where('id', $reservation->getKey())->update([
        'status' => BillingReservation::STATUS_RELEASED,
        'released_at' => now(),
    ]);

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->begin($releasedSource, $releasedClaim, $releasedAttempt))->errorCode)
        ->toBe('billing_reservation_required')
        ->and($releasedAttempt->fresh()->status)->toBe('prepared');

    Http::assertNothingSent();
});

it('rejects forged caller attempts and corrupted persisted OCR admission identity', function (): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);
    $invocation = AiInvocation::query()->findOrFail($attempt->invocation_id);
    $forgedInvocation = clone $invocation;
    $forgedInvocation->provider = 'elevenlabs';
    $forgedInvocation->purpose = 'transcription';

    expect($this->billingException(fn (): mixed => app(BillingIntegrationService::class)->reserveConversion($forgedInvocation, $attempt, $claim))->errorCode)
        ->toBe('billing_source_mismatch');

    $forgedAttempt = clone $attempt;
    $forgedAttempt->invocation_id = 'ainv_forged';

    expect($this->billingException(fn (): mixed => app(BillingIntegrationService::class)->assertConversionSubmissionAdmission($forgedAttempt, $claim))->errorCode)
        ->toBe('billing_source_mismatch');

    $forgedClaim = clone $claim;
    $forgedClaim->id = 'fcj_forged';
    expect($this->billingException(fn (): mixed => app(BillingIntegrationService::class)->assertConversionSubmissionAdmission($attempt, $forgedClaim))->errorCode)
        ->toBe('billing_source_mismatch');

    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();
    DB::table('billing_reservations')->where('id', $reservation->getKey())->update(['claim_token' => 'different-claim']);
    [$context, $admissionSource] = mistralNoHoldContext(
        $project,
        $source,
        $claim,
        AiInvocation::query()->findOrFail($attempt->invocation_id),
    );

    expect($this->billingException(fn (): mixed => app(BillingLedger::class)->recheckMistralOcrAdmission($context, $admissionSource))->errorCode)
        ->toBe('billing_reservation_conflict')
        ->and($attempt->fresh()->status)->toBe('prepared');

    Http::assertNothingSent();
});

it('rechecks the no-hold admission immediately before submission', function (): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);

    BillingWallet::query()->where('company_id', $project->company_id)->update(['balance_amount' => '0.000000000000']);
    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->begin($source, $claim, $attempt))->errorCode)
        ->toBe('billing_wallet_insufficient');

    expect($attempt->fresh()->status)->toBe('prepared')
        ->and(AiInvocation::query()->findOrFail($attempt->invocation_id)->status)->toBe('prepared');
    Http::assertNothingSent();

    BillingWallet::query()->where('company_id', $project->company_id)->update(['balance_amount' => '1.000000000000']);
    $admin = $this->billingAdmin($project->company);
    $ledger->setLimit((string) $project->getKey(), null, '0', null, $admin);

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->begin($source, $claim, $attempt))->errorCode)
        ->toBe('billing_project_limit_reached');
    expect($attempt->fresh()->status)->toBe('prepared');

    $ledger->setLimit((string) $project->getKey(), null, null, null, $admin);
    $ledger->setLimit((string) $project->getKey(), (string) $source->api_key_id, '0', null, $admin);

    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->begin($source, $claim, $attempt))->errorCode)
        ->toBe('billing_api_key_limit_reached')
        ->and($attempt->fresh()->status)->toBe('prepared');

    $ledger->setLimit((string) $project->getKey(), (string) $source->api_key_id, null, null, $admin);
    DB::table('api_keys')->where('id', $source->api_key_id)->update(['revoked_at' => now()]);
    expect($this->billingException(fn (): mixed => app(ConversionAttempts::class)->begin($source, $claim, $attempt))->errorCode)
        ->toBe('billing_api_key_not_found');
    expect($attempt->fresh()->status)->toBe('prepared');
});

it('locks the wallet before the OCR reservation during rechecks, including legacy holds', function (bool $legacy): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);
    $invocation = AiInvocation::query()->findOrFail($attempt->invocation_id);

    if ($legacy) {
        BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->delete();
        $ledger->reserve(
            mistralNoHoldContext($project, $source, $claim, $invocation)[0],
            new ReservationSource(
                'ai_invocation',
                (string) $invocation->getKey(),
                (string) $invocation->owner_token,
                (string) $claim->claim_token,
                (int) $claim->fence,
            ),
            '0.005',
            'legacy:'.$attempt->invocation_id,
        );
    }

    [$context, $admissionSource] = mistralNoHoldContext($project, $source, $claim, $invocation);
    DB::flushQueryLog();
    DB::enableQueryLog();

    try {
        $ledger->recheckMistralOcrAdmission($context, $admissionSource);
        $lockOrder = collect(DB::getQueryLog())
            ->filter(fn (array $query): bool => str_contains(strtolower($query['query']), 'for update'))
            ->map(function (array $query): ?string {
                $sql = strtolower($query['query']);

                return match (true) {
                    str_contains($sql, 'billing_wallets') => 'wallet',
                    str_contains($sql, 'billing_reservations') => 'reservation',
                    default => null,
                };
            })
            ->filter()
            ->values()
            ->all();
    } finally {
        DB::disableQueryLog();
        DB::flushQueryLog();
    }

    expect($lockOrder)->toBe(['wallet', 'reservation']);
})->with(['no-hold admission' => [false], 'legacy reservation' => [true]]);

it('preserves historical nonzero OCR hold release and settlement semantics', function (): void {
    mistralNoHoldConfigure();
    [$source, $job, $project] = mistralNoHoldSource();
    $ledger = app(BillingLedger::class);
    $ledger->creditTopup($this->verifiedTopup($project->company, '1.00'));
    [$claim, $attempt] = mistralNoHoldPrepare($source, $job);
    $invocation = AiInvocation::query()->findOrFail($attempt->invocation_id);
    [$context, $admissionSource] = mistralNoHoldContext($project, $source, $claim, $invocation);

    BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->delete();
    $historical = $ledger->reserve($context, $admissionSource, '0.005', 'historical:'.$attempt->invocation_id);
    $ledger->recheckMistralOcrAdmission($context, $admissionSource);

    app(ConversionAttempts::class)->begin($source, $claim, $attempt);
    app(ConversionAttempts::class)->recordResult($attempt, ['pages_processed' => 1], 'mistral-ocr-4-1');

    $historical = BillingReservation::query()->findOrFail($historical->id);
    expect($historical->admission_mode)->toBe(BillingReservation::ADMISSION_MODE_RESERVED)
        ->and($historical->max_amount)->toBe('0.005000000000')
        ->and($historical->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and($historical->settled_amount)->toBe('0.004000000000')
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('balance_amount'))->toBe('0.996000000000')
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('reserved_amount'))->toBe('0.000000000000');

    [$releaseSource, $releaseJob] = mistralNoHoldAdditionalSource($source, 'release docx');
    [$releaseClaim, $releaseAttempt] = mistralNoHoldPrepare($releaseSource, $releaseJob);
    $releaseInvocation = AiInvocation::query()->findOrFail($releaseAttempt->invocation_id);
    [$releaseContext, $releaseAdmission] = mistralNoHoldContext($project, $releaseSource, $releaseClaim, $releaseInvocation);
    BillingReservation::query()->where('invocation_id', $releaseAttempt->invocation_id)->delete();
    $releaseHistorical = $ledger->reserve($releaseContext, $releaseAdmission, '0.005', 'historical:'.$releaseAttempt->invocation_id);
    app(ConversionAttempts::class)->cancelUnsubmitted($releaseJob->fresh());

    $releaseHistorical = BillingReservation::query()->findOrFail($releaseHistorical->id);
    expect($releaseHistorical->admission_mode)->toBe(BillingReservation::ADMISSION_MODE_RESERVED)
        ->and($releaseHistorical->status)->toBe(BillingReservation::STATUS_RELEASED)
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('reserved_amount'))->toBe('0.000000000000');
});

it('admits a chat attachment OCR source from persisted attachment state', function (): void {
    setupChatAttachments($this);
    mistralNoHoldConfigure();
    $source = legacyChatAttachment($this, 'mistral-attachment');
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($this->project->company, '1.00'));
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->getKey())->firstOrFail();
    $claim = app(ConversionClaims::class)->acquire($job->getKey());
    $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', []);
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();

    expect($reservation->max_amount)->toBe('0.000000000000')
        ->and($reservation->admission_mode)->toBe(BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD)
        ->and(BillingWallet::query()->where('company_id', $this->project->company_id)->value('reserved_amount'))->toBe('0.000000000000');
});

it('keeps ElevenLabs conversion reservations and holds unchanged', function (): void {
    config()->set('wiki_conversion.elevenlabs.account_id', 'test-account');
    config()->set('wiki_conversion.elevenlabs.tariff', [
        'id' => 'elevenlabs-scribe-v2-file',
        'version' => 'scribe-v2-file-2026-11-v1',
        'provider_account' => 'test-account',
        'model' => 'scribe_v2',
        'unit' => 'audio_duration_secs',
        'currency' => 'USD',
        'unit_price' => '0.001',
        'minimum_units' => '1',
        'rounding_step' => '1',
        'max_units' => '10',
    ]);
    [$source, $job, $project] = mistralNoHoldSource('mp3', 'audio bytes');
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    $claim = app(ConversionClaims::class)->acquire($job->getKey());
    $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'elevenlabs', []);
    $reservation = BillingReservation::query()->where('invocation_id', $attempt->invocation_id)->firstOrFail();
    $invocation = AiInvocation::query()->findOrFail($attempt->invocation_id);
    $replayed = app(BillingIntegrationService::class)->reserveConversion($invocation, $attempt, $claim);

    expect($replayed->id)->toBe((string) $reservation->getKey())
        ->and($reservation->admission_mode)->toBe(BillingReservation::ADMISSION_MODE_RESERVED)
        ->and($reservation->max_amount)->toBe('0.010000000000')
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('reserved_amount'))->toBe('0.010000000000');
});
