<?php

declare(strict_types=1);

require_once __DIR__.'/../../../Support/ConversionFixtures.php';
require_once __DIR__.'/../../../Support/ChatAttachmentFixtures.php';

use App\Http\Resources\v1\Wiki\WikiSourceResource;
use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\ApiKey;
use App\Models\BillingNotice;
use App\Models\BillingReservation;
use App\Models\BillingWallet;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Models\Project;
use App\Models\Workspace;
use App\Services\Billing\BillingLedger;
use App\Services\Wiki\Conversion\ConversionAttempts;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionRunner;
use App\Services\Wiki\ManagedFilesystem;
use Illuminate\Http\Request;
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
    config()->set('wiki_conversion.mistral.tariff', [
        'id' => 'mistral-ocr-4-1-pages', 'version' => 'ocr41-standard-2026-11-v1',
        'provider_account' => 'test-account', 'model' => 'mistral-ocr-4-1',
        'unit' => 'pages_processed', 'currency' => 'USD', 'unit_price' => '0.01',
        'minimum_units' => '1', 'rounding_step' => '1',
    ]);
    Storage::fake('s3');
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn (): string => 'https://signed.example/document.docx');
    app()->instance(ManagedFilesystem::class, new ConversionTestFilesystem);
    Http::preventStrayRequests();
    Http::fake(['api.mistral.ai/*' => Http::response([
        'model' => 'mistral-ocr-4-1',
        'pages' => [['index' => 0, 'markdown' => 'page', 'images' => []]],
        'usage_info' => ['pages_processed' => 1],
    ])]);
});

function creditDenialPdf(): string
{
    $body = "%PDF-1.4\n";
    $objects = ['<< /Type /Catalog /Pages 2 0 R >>', '<< /Type /Pages /Kids [3 0 R] /Count 1 >>', '<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] >>'];
    $offsets = [];
    foreach ($objects as $index => $object) {
        $offsets[] = strlen($body);
        $body .= ($index + 1)." 0 obj\n".$object."\nendobj\n";
    }
    $xref = strlen($body);
    $body .= "xref\n0 4\n0000000000 65535 f \n";
    foreach ($offsets as $offset) {
        $body .= sprintf("%010d 00000 n \n", $offset);
    }

    return $body."trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n".$xref."\n%%EOF\n";
}

it('refuses exhausted OCR through the runner without calling Mistral', function (string $case, bool $attachment, string $format): void {
    $content = $format === 'pdf' ? creditDenialPdf() : 'docx bytes';
    if ($attachment) {
        setupChatAttachments($this);
        Storage::disk('attachment-test')->buildTemporaryUrlsUsing(fn (): string => 'https://signed.example/document.docx');
        $source = legacyChatAttachment($this, 'ocr-denial', $content);
        $source->update(['original_name' => 'notes.'.$format, 'mime_type' => $format === 'pdf' ? 'application/pdf' : 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', 'metadata' => ['format' => $format]]);
        $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    } else {
        [$source, $job] = conversionSource($content, $format);
    }

    $project = Project::query()->with('company')->findOrFail($source->project_id);
    $ledger = app(BillingLedger::class);
    if ($case !== 'zero') {
        $ledger->creditTopup($this->verifiedTopup($project->company, '1.00'));
    }
    if ($case === 'negative') {
        BillingWallet::query()->where('company_id', $project->company_id)->update(['balance_amount' => '-0.010000000000']);
    }
    if ($case === 'held') {
        $key = ApiKey::query()->findOrFail($source->api_key_id);
        $workspace = Workspace::query()->findOrFail($source->workspace_id);
        $turn = 'turn_'.Str::ulid();
        $invocation = $this->billingInvocation($project, $key, $workspace, $turn);
        $ledger->reserve($this->billingContext($project->company, $project, $key, $workspace, $turn), $this->billingSource($invocation), '1.00');
    }
    if ($case === 'expired') {
        $claim = app(ConversionClaims::class)->acquire($job->id);
        $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', ['expected_pdf_pages' => null]);
        BillingWallet::query()->where('company_id', $project->company_id)->update(['balance_amount' => '0.000000000000']);
        DB::table('file_conversion_jobs')->where('id', $job->id)->update(['lease_expires_at' => now()->subMinute()]);
        DB::table('ai_invocations')->where('id', $attempt->invocation_id)->update(['lease_expires_at' => now()->subMinute()]);
    }

    (new ConvertWikiSource($job->id))->handle(app(ConversionRunner::class));
    $first = $job->fresh();
    expect($first->status)->toBe('failed')
        ->and($first->error_code)->toBe('billing_wallet_insufficient')
        ->and($first->next_retry_at)->toBeNull()
        ->and($first->output_handle)->toBeNull()
        ->and($source->fresh()->conversion_status)->toBe('failed');
    if ($attachment) {
        $this->getJson($this->base.'/'.$source->id)->assertSuccessful()
            ->assertJsonPath('data.conversion.error_code', 'billing_wallet_insufficient')
            ->assertJsonPath('data.conversion.recoverable', false);
    } else {
        $public = (new WikiSourceResource($source->fresh()))->toArray(Request::create('/'));
        expect($public['conversion']['error_code'])->toBe('billing_wallet_insufficient')
            ->and($public['conversion']['recoverable'])->toBeFalse();
    }
    $notice = BillingNotice::query()->sole();
    expect($notice->type)->toBe('billing.credit_exhausted')
        ->and($notice->reason)->toBe($case === 'held' ? 'credit_reserved' : 'credit_exhausted')
        ->and($notice->public_data)->toBe(['scope' => 'company', 'currency' => 'EUR'])
        ->and($notice->chat_id)->toBe($attachment ? $source->chat_id : null)
        ->and($notice->turn_id)->toBeNull();
    $attemptCount = FileConversionAttempt::query()->where('conversion_job_id', $job->id)->count();
    (new ConvertWikiSource($job->id))->handle(app(ConversionRunner::class));
    expect(FileConversionAttempt::query()->where('conversion_job_id', $job->id)->count())->toBe($attemptCount)
        ->and($job->fresh()->error_code)->toBe('billing_wallet_insufficient')
        ->and(BillingNotice::query()->count())->toBe(1)
        ->and($job->fresh()->metadata['failure_count'])->toBe(1);
    Http::assertNothingSent();
})->with([
    'wiki zero docx' => ['zero', false, 'docx'],
    'wiki negative pdf' => ['negative', false, 'pdf'],
    'wiki held docx' => ['held', false, 'docx'],
    'wiki expired prepared docx' => ['expired', false, 'docx'],
    'attachment zero pdf' => ['zero', true, 'pdf'],
    'attachment negative docx' => ['negative', true, 'docx'],
    'attachment held docx' => ['held', true, 'docx'],
    'attachment expired prepared docx' => ['expired', true, 'docx'],
]);

it('runs and settles a funded OCR conversion without a monetary hold', function (): void {
    [$source, $job] = conversionSource('docx bytes', 'docx');
    $project = Project::query()->with('company')->findOrFail($source->project_id);
    app(BillingLedger::class)->creditTopup($this->verifiedTopup($project->company, '1.00'));
    (new ConvertWikiSource($job->id))->handle(app(ConversionRunner::class));
    $reservation = BillingReservation::query()->sole();
    expect($job->fresh()->status)->toBe('completed')
        ->and($reservation->max_amount)->toBe('0.000000000000')
        ->and($reservation->settled_amount)->toBe('0.010000000000')
        ->and($reservation->status)->toBe(BillingReservation::STATUS_SETTLED)
        ->and(BillingWallet::query()->where('company_id', $project->company_id)->value('balance_amount'))->toBe('0.990000000000');
    Http::assertSent(fn ($request): bool => $request->method() === 'POST' && str_contains($request->url(), 'api.mistral.ai/'));
    Http::assertSentCount(1);
});
