<?php

declare(strict_types=1);

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiInvocation;
use App\Models\AiUsageScope;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use App\Models\Workspace;
use App\Services\Wiki\Conversion\ConversionAttempts;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConversionRunner;
use App\Services\Wiki\Conversion\ElevenLabsCallbackService;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\UsageRecorder;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;

final class ConversionTestFilesystem extends ManagedFilesystem
{
    public function registerScope(string $workspaceId): array
    {
        return ['workspace_id' => $workspaceId];
    }

    public array $receipts = [];

    public array $writes = [];

    public ?Closure $onMutation = null;

    public ?Closure $onReceipt = null;

    public function receipt(string $workspaceId, string $mutationId): ?array
    {
        if ($this->onReceipt !== null) {
            ($this->onReceipt)();
        }

        return $this->receipts[$workspaceId][$mutationId] ?? null;
    }

    public function leaseFence(string $workspaceId, string $resource): int
    {
        return 0;
    }

    public function mutate(string $workspaceId, array $payload, string $holder, string $operationId, string $priority = 'lifecycle', ?string $leaseRequestId = null, ?int $expectedFence = null): array
    {
        $this->writes[] = $payload;
        $receipt = ['mutation_id' => $payload['mutation_id'], 'status' => 'applied', 'handle' => $payload['handle'] ?? 'opaque-handle', 'path' => $payload['path'] ?? 'inbox/deleted.md', 'kind' => 'raw', 'revision' => isset($payload['expected_revision']) ? $payload['expected_revision'] + 1 : 1, 'checksum' => hash('sha256', $payload['content'] ?? ''), 'deleted' => $payload['operation'] === 'delete'];
        $this->receipts[$workspaceId][$payload['mutation_id']] = $receipt;
        if ($this->onMutation !== null) {
            ($this->onMutation)($payload);
        }

        return $receipt;
    }
}

function conversionSource(string $content = "exact\r\nRAW Ω", string $format = 'txt'): array
{
    $workspace = Workspace::factory()->create();
    $source = WikiSource::query()->create(['workspace_id' => $workspace->id, 'user_id' => $workspace->user_id, 'original_name' => 'source.'.$format, 'mime_type' => 'text/plain', 'byte_size' => strlen($content), 'original_sha256' => hash('sha256', $content), 'storage_disk' => 's3', 'storage_key' => 'original/'.Str::ulid(), 'canonical_raw_path' => 'raw/pending.md', 'metadata' => ['format' => $format]]);
    $source->update(['canonical_raw_path' => 'raw/'.$source->id.'.md']);
    AiUsageScope::query()->create(['user_id' => $source->user_id, 'workspace_id' => $source->workspace_id, 'origin_type' => 'upload', 'origin_id' => $source->id]);
    Storage::disk('s3')->put($source->storage_key, $content);
    $job = FileConversionJob::query()->create(['file_id' => $source->id, 'converter' => 'native_text', 'converter_version' => '1', 'mutation_id' => 'wmut_'.Str::ulid()]);

    return [$source, $job];
}

function submittedConversionAttempt(WikiSource $source, FileConversionJob $job): FileConversionAttempt
{
    $claim = app(ConversionClaims::class)->acquire($job->id);
    $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'elevenlabs', ['audio' => ['conversion_mode' => 'audio_only', 'visual_analysis' => false, 'duration_seconds' => '10']]);
    app(ConversionAttempts::class)->begin($source, $claim, $attempt);
    $job->refresh()->update(['claim_token' => null, 'lease_expires_at' => null]);

    return $attempt->fresh();
}

function callbackForConversion(WikiSource $source, FileConversionAttempt $attempt, string $requestId = 'provider-request', string $text = 'Spoken words.'): array
{
    $body = json_encode(['type' => 'speech_to_text_transcription', 'data' => ['request_id' => $requestId, 'transcription_id' => 'transcript-distinct', 'webhook_metadata' => ['conversion_attempt_id' => $attempt->id, 'file_id' => $source->id, 'invocation_id' => $attempt->invocation_id, 'nonce' => $attempt->metadata['callback_nonce']], 'transcription' => ['text' => $text, 'audio_duration_secs' => 10.5, 'words' => []]]], JSON_THROW_ON_ERROR);

    return [$body, 't='.time().',v0='.hash_hmac('sha256', time().'.'.$body, 'callback-secret')];
}

beforeEach(function () {
    config(['queue.default' => 'database']);
    Storage::fake('s3');
    Queue::fake();
    Http::preventStrayRequests();
    config(['wiki_conversion.elevenlabs.api_key' => 'test-key', 'wiki_conversion.elevenlabs.account_id' => 'account-one', 'wiki_conversion.elevenlabs.webhook_id' => 'webhook-one', 'wiki_conversion.elevenlabs.webhook_secret' => 'callback-secret', 'wiki_conversion.elevenlabs.limits_verified' => true]);
    $this->filesystem = new ConversionTestFilesystem;
    app()->instance(ManagedFilesystem::class, $this->filesystem);
});

it('converts native sources exactly once to inbox without indexing or AI invocations', function () {
    [$source, $job] = conversionSource();
    app(ConversionRunner::class)->run($job->id);
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('inbox')->and($source->fresh()->indexing_status)->toBe('pending')
        ->and($source->fresh()->canonical_raw_path)->toBe('raw/'.$source->id.'.md')
        ->and($job->fresh()->status)->toBe('completed')->and($this->filesystem->writes)->toHaveCount(1)
        ->and($this->filesystem->writes[0]['content'])->toBe("exact\r\nRAW Ω")
        ->and(AiInvocation::query()->count())->toBe(0);
    Queue::assertNothingPushed();
    Http::assertNothingSent();
});

it('recovers an FFS commit with lost acknowledgement before rereading or converting the original', function () {
    [$source, $job] = conversionSource();
    $this->filesystem->receipts[$source->workspace_id][$job->mutation_id] = ['mutation_id' => $job->mutation_id, 'status' => 'applied', 'path' => 'inbox/'.$source->id.'.md', 'handle' => 'recovered-handle', 'kind' => 'raw', 'revision' => 1, 'checksum' => hash('sha256', 'recovered'), 'deleted' => false];
    Storage::disk('s3')->delete($source->storage_key);
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->ffs_handle)->toBe('recovered-handle')->and($job->fresh()->status)->toBe('completed')->and($this->filesystem->writes)->toBe([]);
});

it('fences expired worker completions and recovers their already committed FFS receipt', function () {
    [$source, $job] = conversionSource();
    $this->filesystem->onMutation = function () use ($job): void {
        $job->refresh()->update(['claim_token' => 'replacement', 'fence' => 9, 'lease_expires_at' => now()->subSecond()]);
    };
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('uploaded');
    $this->filesystem->onMutation = null;
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('inbox')->and($this->filesystem->writes)->toHaveCount(1);
});

it('keeps a source withdrawn when staging races the FFS commit and cleans up the late output', function () {
    [$source, $job] = conversionSource();
    $this->filesystem->onMutation = function (array $payload) use ($source): void {
        if ($payload['operation'] === 'create') {
            $source->update(['lifecycle' => 'outbox', 'indexing_status' => 'withdrawn', 'withdrawn_at' => now()]);
        }
    };
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('outbox')->and($source->fresh()->indexing_status)->toBe('withdrawn')
        ->and($source->fresh()->ffs_handle)->toBe('opaque-handle')->and($source->fresh()->markdown_deleted_at)->not->toBeNull()
        ->and($job->fresh()->status)->toBe('withdrawn')->and(array_column($this->filesystem->writes, 'operation'))->toBe(['create', 'delete']);
});

it('accepts a callback before submit acknowledgement and deduplicates callbacks and cost evidence', function () {
    [$source, $job] = conversionSource('original audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    [$body, $signature] = callbackForConversion($source, $attempt);
    expect(app(ElevenLabsCallbackService::class)->receive($body, $signature)['duplicate'])->toBeFalse();
    app(ConversionAttempts::class)->acknowledge($attempt, ['request_id' => 'provider-request', 'transcription_id' => null]);
    expect($attempt->fresh()->status)->toBe('result_received')->and($attempt->fresh()->transcription_id)->toBe('transcript-distinct');
    app(ConversionRunner::class)->run($job->id);
    expect(app(ElevenLabsCallbackService::class)->receive($body, $signature)['duplicate'])->toBeTrue();
    app(ConversionRunner::class)->run($job->id);
    $usage = app(UsageRecorder::class)->project('upload', $source->id);
    expect($source->fresh()->lifecycle)->toBe('inbox')->and($this->filesystem->writes)->toHaveCount(1)
        ->and($usage['invocation_count'])->toBe(1)->and($usage['status'])->toBe('pending')
        ->and(AiInvocation::query()->first()->usage['audio_duration_secs'])->toBe('10.5')
        ->and($attempt->fresh()->callback_storage_key)->toBeNull();
    Http::assertNothingSent();
    Queue::assertPushed(ConvertWikiSource::class);
});

it('rejects signed callbacks with mismatched local correlation and conflicting results', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    [$body, $signature] = callbackForConversion($source, $attempt);
    app(ElevenLabsCallbackService::class)->receive($body, $signature);
    [$other, $otherSignature] = callbackForConversion($source, $attempt, 'provider-request', 'Different transcript');
    expect(fn () => app(ElevenLabsCallbackService::class)->receive($other, $otherSignature))->toThrow(ConversionException::class, 'callback_result_conflict')
        ->and(fn () => app(ConversionAttempts::class)->acknowledge($attempt, ['request_id' => 'different-request', 'transcription_id' => null]))->toThrow(ConversionException::class, 'provider_request_identity_conflict');
    $other = str_replace($attempt->metadata['callback_nonce'], 'wrong-nonce', $body);
    $otherSignature = 't='.time().',v0='.hash_hmac('sha256', time().'.'.$other, 'callback-secret');
    expect(fn () => app(ElevenLabsCallbackService::class)->receive($other, $otherSignature))->toThrow(ConversionException::class, 'callback_correlation_invalid');
});

it('never creates RAW from a late callback after source deletion but still records real provider usage', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    $source->update(['lifecycle' => 'deleted', 'indexing_status' => 'withdrawn', 'withdrawn_at' => now(), 'deleted_at' => now()]);
    [$body, $signature] = callbackForConversion($source, $attempt);
    app(ElevenLabsCallbackService::class)->receive($body, $signature);
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('deleted')->and($job->fresh()->status)->toBe('withdrawn')
        ->and($this->filesystem->writes)->toBe([])->and(AiInvocation::query()->first()->usage['audio_duration_secs'])->toBe('10.5');
});

it('never blindly resubmits an attempt whose submission outcome is unknown', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    app(ConversionRunner::class)->run($job->id);
    app(ConversionRunner::class)->run($job->id);
    expect($job->fresh()->status)->toBe('outcome_unknown')->and($attempt->fresh()->status)->toBe('outcome_unknown')
        ->and(AiInvocation::query()->count())->toBe(1)->and(app(UsageRecorder::class)->project('upload', $source->id)['totals'])->toBeNull();
    Http::assertNothingSent();
});

it('refuses competing claims and rejects renewal after expiry', function () {
    [$source, $job] = conversionSource();
    $claim = app(ConversionClaims::class)->acquire($job->id);
    expect(app(ConversionClaims::class)->acquire($job->id))->toBeNull();
    $job->refresh()->update(['lease_expires_at' => now()->subSecond()]);
    expect(fn () => app(ConversionClaims::class)->renew($claim))->toThrow(ConversionException::class, 'conversion_claim_lost');
});

it('marks checksum mismatch as failure without creating text or paying a provider', function () {
    [$source, $job] = conversionSource();
    Storage::disk('s3')->put($source->storage_key, 'wrong');
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->conversion_status)->toBe('failed')->and($job->fresh()->error_code)->toBe('original_checksum_mismatch')
        ->and($this->filesystem->writes)->toBe([]);
    Http::assertNothingSent();
});

it('dispatches durable received callbacks after a crashed queue publish without polling providers', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    $attempt->update(['status' => 'result_received']);
    $this->artisan('wiki:recover-conversions')->assertSuccessful();
    Queue::assertPushed(ConvertWikiSource::class, fn (ConvertWikiSource $message) => $message->conversionJobId === $job->id);
    Http::assertNothingSent();
});
