<?php

declare(strict_types=1);

require_once __DIR__.'/../../../Support/ConversionFixtures.php';

use App\Jobs\Wiki\ConvertWikiSource;
use App\Models\AiInvocation;
use App\Models\Company;
use App\Models\Project;
use App\Models\Workspace;
use App\Services\Wiki\Conversion\ConversionAttempts;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConversionRunner;
use App\Services\Wiki\Conversion\ElevenLabsCallbackService;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\UsageRecorder;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;

beforeEach(function () {
    config(['queue.default' => 'database']);
    Storage::fake('s3');
    Queue::fake();
    Http::preventStrayRequests();
    config(['wiki_conversion.elevenlabs.api_key' => 'test-key', 'wiki_conversion.elevenlabs.account_id' => 'account-one', 'wiki_conversion.elevenlabs.webhook_id' => 'webhook-one', 'wiki_conversion.elevenlabs.webhook_secret' => 'callback-secret']);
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

it('bounds a signed Scribe v3 word timeline before spooling and renders the accepted transcript', function () {
    [$source, $job] = conversionSource('audio', 'mp3');
    $attempt = submittedConversionAttempt($source, $job);
    [$body] = callbackForConversion($source, $attempt);
    $payload = json_decode($body, true, 64, JSON_THROW_ON_ERROR);
    $transcript = &$payload['data']['transcription'];
    $transcript['model_id'] = 'scribe_v3';
    $transcript['words'] = [];
    for ($i = 0; $i < 100; $i++) {
        $transcript['words'][] = ['text' => 'example', 'start' => $i / 10, 'end' => ($i + 1) / 10];
    }
    $body = json_encode($payload, JSON_THROW_ON_ERROR);
    $timestamp = time();
    $signature = 't='.$timestamp.',v0='.hash_hmac('sha256', $timestamp.'.'.$body, 'callback-secret');
    $request = fn () => $this->call('POST', '/api/v1/wiki/providers/elevenlabs/callback', [], [], [], ['CONTENT_TYPE' => 'application/json', 'HTTP_ELEVENLABS_SIGNATURE' => $signature], $body);

    config(['wiki_conversion.callback_max_bytes' => strlen($body) - 1]);
    $request()->assertStatus(413)->assertJsonPath('error.code', 'callback_body_too_large');
    expect($attempt->fresh()->callback_storage_key)->toBeNull();

    config(['wiki_conversion.callback_max_bytes' => strlen($body)]);
    $request()->assertSuccessful();
    expect($attempt->fresh()->callback_storage_key)->not->toBeNull();
    app(ConversionRunner::class)->run($job->id);
    expect($source->fresh()->lifecycle)->toBe('inbox')
        ->and($this->filesystem->writes[0]['content'])->toContain('Provider word timeline')
        ->and(AiInvocation::query()->findOrFail($attempt->invocation_id)->resolved_model)->toBe('scribe_v3');
    Http::assertNothingSent();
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

it('never publishes wiki content after its workspace project or company was deleted', function (string $parent): void {
    [$source, $job] = conversionSource();
    match ($parent) {
        'workspace' => Workspace::query()->whereKey($source->workspace_id)->delete(),
        'project' => Project::query()->whereKey($source->project_id)->delete(),
        'company' => Company::query()->whereKey(Project::query()->findOrFail($source->project_id)->company_id)->delete(),
    };

    expect(fn () => app(ConversionRunner::class)->run($job->id))->toThrow(ModelNotFoundException::class);
    expect($source->fresh()->lifecycle)->toBe('uploaded')->and($job->fresh()->status)->not->toBe('completed')->and($this->filesystem->writes)->toBe([]);
})->with(['workspace', 'project', 'company']);
