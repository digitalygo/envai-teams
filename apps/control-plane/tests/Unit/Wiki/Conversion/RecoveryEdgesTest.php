<?php

declare(strict_types=1);

require_once __DIR__.'/../../../Support/ConversionFixtures.php';

use App\Models\AiInvocation;
use App\Models\FileConversionAttempt;
use App\Services\Wiki\Conversion\ConversionAttempts;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConversionRunner;
use App\Services\Wiki\Conversion\ConversionSpool;
use App\Services\Wiki\Conversion\ElevenLabsCallbackService;
use App\Services\Wiki\Conversion\OriginalSourceStorage;
use App\Services\Wiki\Conversion\XlsxConverter;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\WikiException;
use Aws\Result;
use GuzzleHttp\Psr7\Utils;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

beforeEach(function () {
    config(['queue.default' => 'database']);
    Storage::fake('s3');
    Queue::fake();
    Http::preventStrayRequests();
    config(['wiki_conversion.elevenlabs.api_key' => 'test-key', 'wiki_conversion.elevenlabs.account_id' => 'account-one', 'wiki_conversion.elevenlabs.webhook_id' => 'webhook-one', 'wiki_conversion.elevenlabs.webhook_secret' => 'callback-secret', 'wiki_conversion.elevenlabs.limits_verified' => true, 'wiki_conversion.mistral.api_key' => 'ocr-key', 'wiki_conversion.mistral.account_id' => 'ocr-account', 'wiki_conversion.mistral.limits_verified' => true]);
    $this->filesystem = new ConversionTestFilesystem;
    app()->instance(ManagedFilesystem::class, $this->filesystem);
});

it('retries recoverable native failures with backoff and stops at the configured technical budget', function () {
    [$source, $job] = conversionSource();
    $this->filesystem->onReceipt = fn () => throw new WikiException('storage_unavailable', 503);
    for ($attempt = 1; $attempt <= 3; $attempt++) {
        app(ConversionRunner::class)->run($job->id);
        expect($job->fresh()->metadata['failure_count'])->toBe($attempt);
        if ($attempt < 3) {
            expect($job->fresh()->next_retry_at)->not->toBeNull();
            $job->refresh()->update(['next_retry_at' => now()->subSecond()]);
        }
    }
    app(ConversionRunner::class)->run($job->id);
    expect($job->fresh()->metadata['failure_count'])->toBe(3);
    expect($job->fresh()->next_retry_at)->toBeNull()->and($job->fresh()->metadata['technical_retry_exhausted'])->toBeTrue()
        ->and(AiInvocation::query()->count())->toBe(0);
});

it('retrieves a known transcription id after a lost callback without a new paid call', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    app(ConversionAttempts::class)->acknowledge($attempt, ['request_id' => 'request-unique', 'transcription_id' => 'transcript-known']);
    $job->refresh()->update(['next_retry_at' => now()->subSecond(), 'transcription_id' => 'transcript-known']);
    Http::fake(['api.elevenlabs.io/v1/speech-to-text/transcripts/transcript-known' => Http::response(['text' => 'recovered spoken words', 'audio_duration_secs' => 7.25])]);
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('inbox')->and(AiInvocation::query()->count())->toBe(1)
        ->and($this->filesystem->writes[0]['content'])->toBe('recovered spoken words');
    Http::assertSentCount(1);
    Http::assertSent(fn ($request) => $request->method() === 'GET');
});

it('does not treat transcript 404 as an in-progress job or repeatedly poll it', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    app(ConversionAttempts::class)->acknowledge($attempt, ['request_id' => 'request-unique', 'transcription_id' => 'transcript-known']);
    Http::fake(['api.elevenlabs.io/*' => Http::response([], 404)]);
    app(ConversionRunner::class)->run($job->id);
    expect($job->fresh()->error_code)->toBe('transcript_not_retrievable')->and($job->fresh()->next_retry_at)->toBeNull();
    Queue::fake();
    $this->artisan('wiki:recover-conversions')->assertSuccessful();
    Queue::assertNothingPushed();
    Http::assertSentCount(1);
});

it('recovers the already spooled OCR result when cost checkpoint persistence fails', function () {
    [$source, $job] = conversionSource('docx-source', 'docx');
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn () => 'https://signed.example/private');
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'ocr-4-1', 'pages' => [['index' => 0, 'markdown' => 'complete OCR']], 'usage_info' => ['pages_processed' => 1]], 200, ['x-request-id' => 'ocr-request'])]);
    $failed = false;
    AiInvocation::updating(function (AiInvocation $invocation) use (&$failed): void {
        if (! $failed && $invocation->status === 'completed') {
            $failed = true;
            throw new RuntimeException('injected cost persistence failure');
        }
    });
    expect(fn () => app(ConversionRunner::class)->run($job->id))->toThrow(RuntimeException::class, 'injected cost persistence failure');
    $attempt = FileConversionAttempt::query()->first();
    expect($attempt->status)->toBe('result_received')->and($attempt->callback_storage_key)->not->toBeNull();
    $job->refresh()->update(['next_retry_at' => now()->subSecond()]);
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('inbox')->and(AiInvocation::query()->count())->toBe(1)
        ->and($this->filesystem->writes[0]['content'])->toBe('complete OCR');
    Http::assertSentCount(1);
});

it('recovers a provider response spooled before its first database checkpoint failed', function () {
    [$source, $job] = conversionSource('docx-source', 'docx');
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn () => 'https://signed.example/private');
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'ocr-4-1', 'pages' => [['index' => 0, 'markdown' => 'durably spooled']], 'usage_info' => ['pages_processed' => 1]])]);
    $failed = false;
    FileConversionAttempt::updating(function (FileConversionAttempt $attempt) use (&$failed): void {
        if (! $failed && $attempt->status === 'result_received') {
            $failed = true;
            throw new RuntimeException('injected response checkpoint failure');
        }
    });
    expect(fn () => app(ConversionRunner::class)->run($job->id))->toThrow(RuntimeException::class, 'injected response checkpoint failure');
    expect(FileConversionAttempt::query()->first()->callback_storage_key)->toBeNull();
    $job->refresh()->update(['next_retry_at' => now()->subSecond()]);
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('inbox')->and($this->filesystem->writes[0]['content'])->toBe('durably spooled');
    Http::assertSentCount(1);
});

it('cleans a completed callback transport payload after a crash between completion and cleanup', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    [$body, $signature] = callbackForConversion($source, $attempt);
    app(ElevenLabsCallbackService::class)->receive($body, $signature);
    $key = $attempt->fresh()->callback_storage_key;
    $attempt->refresh()->update(['status' => 'completed']);
    $job->refresh()->update(['status' => 'completed']);
    $this->artisan('wiki:recover-conversions')->assertSuccessful();
    Storage::disk('s3')->assertMissing($key);
    expect($attempt->fresh()->callback_storage_key)->toBeNull()->and($this->filesystem->writes)->toBe([]);
});

it('recovers and deletes an undiscovered FFS commit after source deletion without provider replay', function () {
    [$source, $job] = conversionSource();
    $this->filesystem->onMutation = function (array $payload) use ($source, $job): void {
        if ($payload['operation'] === 'create') {
            $job->refresh()->update(['claim_token' => 'replacement', 'fence' => 9, 'lease_expires_at' => now()->subSecond()]);
            $source->update(['lifecycle' => 'deleted', 'indexing_status' => 'withdrawn', 'withdrawn_at' => now(), 'deleted_at' => now()]);
            Storage::disk('s3')->delete($source->storage_key);
        }
    };
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->ffs_handle)->toBeNull();
    $this->filesystem->onMutation = null;
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('deleted')->and($source->fresh()->markdown_deleted_at)->not->toBeNull()
        ->and(array_column($this->filesystem->writes, 'operation'))->toBe(['create', 'delete']);
    Http::assertNothingSent();
});

it('uses the exact immutable S3 version for original reads and signed OCR URLs', function () {
    [$source, $job] = conversionSource();
    $source->update(['storage_version_id' => 'specific-version']);
    $body = Utils::streamFor('versioned bytes');
    $client = Mockery::mock();
    $client->shouldReceive('getObject')->once()->with(['Bucket' => 'private-bucket', 'Key' => 'root/'.$source->storage_key, 'VersionId' => 'specific-version'])->andReturn(new Result(['Body' => $body]));
    $disk = Mockery::mock(AwsS3V3Adapter::class);
    $disk->shouldReceive('getConfig')->andReturn(['bucket' => 'private-bucket']);
    $disk->shouldReceive('path')->with($source->storage_key)->andReturn('root/'.$source->storage_key);
    $disk->shouldReceive('getClient')->andReturn($client);
    $disk->shouldReceive('temporaryUrl')->once()->with($source->storage_key, Mockery::any(), ['VersionId' => 'specific-version'])->andReturn('https://signed.example/versioned');
    Storage::shouldReceive('disk')->with('s3')->andReturn($disk);
    $stream = app(OriginalSourceStorage::class)->readStream($source);
    expect(stream_get_contents($stream))->toBe('versioned bytes')->and(app(OriginalSourceStorage::class)->temporaryUrl($source))->toBe('https://signed.example/versioned');
    fclose($stream);
});

it('fails clearly before allocating or sending an oversized FFS JSON body', function () {
    [$source, $job] = conversionSource('large-content');
    config(['wiki_conversion.ffs_document_max_bytes' => 4]);
    app(ConversionRunner::class)->run($job->id);
    expect($job->fresh()->error_code)->toBe('ffs_document_resource_limit')->and($job->fresh()->metadata['recoverable'])->toBeTrue()
        ->and($source->fresh()->conversion_status)->toBe('failed')->and($this->filesystem->writes)->toBe([]);
});

it('rejects oversized OOXML nodes and indexes explicitly without partial complete results', function (string $setting, int $limit, string $reason) {
    config([$setting => $limit]);
    $path = conversionXlsx();
    expect(fn () => app(XlsxConverter::class)->convert($path))->toThrow(ConversionException::class, $reason);
    unlink($path);
})->with([
    ['wiki_conversion.xlsx.max_cells_per_sheet', 1, 'xlsx_cell_index_resource_limit'],
    ['wiki_conversion.xlsx.max_shared_strings', 0, 'xlsx_shared_string_resource_limit'],
    ['wiki_conversion.xlsx.max_shared_string_bytes', 1, 'xlsx_shared_string_resource_limit'],
    ['wiki_conversion.xlsx.max_sheets', 1, 'xlsx_sheet_resource_limit'],
    ['wiki_conversion.xlsx.max_node_bytes', 10, 'xlsx_node_resource_limit'],
]);

it('recovers an authenticated callback spool acquired before its database transaction failed', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    [$body, $signature] = callbackForConversion($source, $attempt);
    app(ConversionSpool::class)->store($source, $attempt, $body);
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('inbox')->and($attempt->fresh()->request_id)->toBe('provider-request')
        ->and($attempt->fresh()->transcription_id)->toBe('transcript-distinct')->and($this->filesystem->writes[0]['content'])->toBe('Spoken words.');
    Http::assertNothingSent();
});

it('rejects corrupted incomplete and oversized transport payloads', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    $spool = app(ConversionSpool::class);
    expect(fn () => $spool->read($source, $attempt))->toThrow(ConversionException::class, 'conversion_result_unavailable');
    $stored = $spool->store($source, $attempt, '{}');
    $attempt->update(['callback_storage_key' => $stored['key'], 'callback_sha256' => str_repeat('0', 64)]);
    expect(fn () => $spool->read($source, $attempt))->toThrow(ConversionException::class, 'conversion_spool_checksum_mismatch');
    $stored = $spool->store($source, $attempt, '{');
    $attempt->update(['callback_storage_key' => $stored['key'], 'callback_sha256' => $stored['sha256']]);
    expect(fn () => $spool->read($source, $attempt))->toThrow(ConversionException::class, 'conversion_spool_invalid');
    config(['wiki_conversion.provider_response_max_bytes' => 0]);
    expect(fn () => $spool->read($source, $attempt))->toThrow(ConversionException::class, 'conversion_spool_resource_limit');
});

it('rejects ambiguous orphan responses rather than choosing a paid result blindly', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    $spool = app(ConversionSpool::class);
    $spool->store($source, $attempt, '{}');
    $spool->store($source, $attempt, '{"different":true}');
    expect(fn () => $spool->recover($source, $attempt))->toThrow(ConversionException::class, 'conversion_spool_result_conflict');
});

it('never regresses a newer lifecycle revision when an old conversion receipt is recovered', function () {
    [$source, $job] = conversionSource();
    $source->update(['lifecycle' => 'outbox', 'withdrawn_at' => now(), 'indexing_status' => 'withdrawn', 'ffs_handle' => 'same-handle', 'ffs_revision' => 7, 'ffs_checksum' => hash('sha256', 'original')]);
    $this->filesystem->receipts[$source->workspace_id][$job->mutation_id] = ['mutation_id' => $job->mutation_id, 'status' => 'applied', 'path' => 'inbox/'.$source->id.'.md', 'handle' => 'same-handle', 'kind' => 'raw', 'revision' => 1, 'checksum' => hash('sha256', 'original'), 'deleted' => false];
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->ffs_revision)->toBe(7)->and($this->filesystem->writes[0]['expected_revision'])->toBe(7)
        ->and($source->fresh()->lifecycle)->toBe('outbox');
});

it('records partial provider usage on failure without converting it into a fabricated final cost', function () {
    [$source, $job] = conversionSource('docx-source', 'docx');
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn () => 'https://signed.example/private');
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'ocr-resolved', 'usage_info' => ['pages_processed' => 2, 'doc_size_bytes' => 12]], 422)]);
    app(ConversionRunner::class)->run($job->id);
    expect($job->fresh()->status)->toBe('failed')->and(AiInvocation::query()->first()->usage['pages_processed'])->toBe('2')
        ->and(AiInvocation::query()->first()->status)->toBe('failed')->and($source->fresh()->conversion_status)->toBe('failed');
    app(ConversionRunner::class)->run($job->id);
    expect($job->fresh()->error_code)->toBe('mistral_ocr_http_422');
    $job->refresh()->update(['status' => 'queued']);
    app(ConversionRunner::class)->run($job->id);
    expect($job->fresh()->error_code)->toBe('provider_attempt_failed_requires_explicit_retry');
    Http::assertSentCount(1);
});

it('sends the prepared private PDF to OCR while preserving the original upload', function (): void {
    $original = "\xEF\xBB\xBF\r\n".preparationPdf();
    [$source, $job] = conversionSource($original, 'pdf');
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn (string $key) => 'https://signed.example/'.rawurlencode($key));
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'mistral-ocr-latest', 'pages' => [['index' => 0, 'markdown' => 'complete synthetic PDF']], 'usage_info' => ['pages_processed' => 1]])]);
    app(ConversionRunner::class)->run($job->id);
    expect($job->fresh()->status)->toBe('completed')->and(Storage::disk('s3')->get($source->storage_key))->toBe($original);
    $prepared = $source->fresh()->metadata['prepared_objects'];
    expect($prepared)->toHaveCount(1);
    $key = array_key_first($prepared);
    expect(Storage::disk('s3')->get($key))->toStartWith('%PDF-');
    Http::assertSent(fn ($request) => $request['document']['document_url'] === 'https://signed.example/'.rawurlencode($key));
    Http::assertSentCount(1);
    app(ConversionRunner::class)->run($job->id);
    Http::assertSentCount(1);
});

it('cleans the new OCR attempt spool immediately after an explicit fresh retry', function () {
    [$source, $job] = conversionSource('docx-source', 'docx');
    $job->update(['metadata' => ['new_attempt' => true]]);
    Storage::disk('s3')->buildTemporaryUrlsUsing(fn () => 'https://signed.example/private');
    Http::fake(['api.mistral.ai/*' => Http::response(['model' => 'ocr-4-1', 'pages' => [['index' => 0, 'markdown' => 'complete OCR']], 'usage_info' => ['pages_processed' => 1]])]);
    app(ConversionRunner::class)->run($job->id);
    expect($job->fresh()->status)->toBe('completed')->and(FileConversionAttempt::query()->sole()->callback_storage_key)->toBeNull();
    expect(Storage::disk('s3')->allFiles('wiki-conversion-spool'))->toBe([]);
    Http::assertSentCount(1);
});
