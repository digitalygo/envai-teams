<?php

declare(strict_types=1);

use App\Models\AiInvocation;
use App\Models\AiUsageScope;
use App\Models\ApiKey;
use App\Models\FileConversionJob;
use App\Services\Auth\ApiKeyService;
use App\Services\Wiki\Conversion\ConversionAttempts;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionSpool;
use Illuminate\Support\Facades\Http;
use Tests\Support\WikiFixtures;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

it('rejects native retries without inventing conversion work', function (): void {
    $source = uploadChatAttachment($this);
    $this->withHeader('Idempotency-Key', 'retry-native')->postJson($this->base.'/'.$source->id.'/retry')->assertConflict()->assertJsonPath('error.code', 'attachment_retry_not_permitted');
    expect(FileConversionJob::query()->count())->toBe(0)->and(AiUsageScope::query()->count())->toBe(0)->and($source->fresh()->metadata)->not->toHaveKey('retries');
});

it('retries only a known failed legacy file and preserves successful conversions', function (): void {
    $source = legacyChatAttachment($this);
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    $job->update(['status' => 'failed', 'error_code' => 'conversion_infrastructure_failure']);
    $source->update(['conversion_status' => 'failed']);
    $this->withHeader('Idempotency-Key', 'retry-one')->postJson($this->base.'/'.$source->id.'/retry')->assertAccepted()->assertJsonPath('data.conversion.status', 'queued');
    $this->postJson($this->base.'/'.$source->id.'/retry')->assertAccepted();
    expect(count($source->fresh()->metadata['usage_scope_ids']))->toBe(2);
    convertChatAttachment($source);
    $this->withHeader('Idempotency-Key', 'retry-two')->postJson($this->base.'/'.$source->id.'/retry')->assertConflict();
    expect($source->fresh()->lifecycle)->toBe('ready');
});

it('never resubmits an uncertain provider outcome', function (): void {
    $source = legacyChatAttachment($this);
    FileConversionJob::query()->where('chat_attachment_id', $source->id)->update(['status' => 'outcome_unknown']);
    $this->withHeader('Idempotency-Key', 'retry-unknown')->postJson($this->base.'/'.$source->id.'/retry')->assertConflict();
});

it('retries publication from a received OCR result without a second provider invocation', function (): void {
    config(['wiki_conversion.mistral.account_id' => 'synthetic-account']);
    $source = legacyChatAttachment($this);
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    $claim = app(ConversionClaims::class)->acquire($job->id);
    $attempt = app(ConversionAttempts::class)->prepare($source, $claim, 'mistral', []);
    app(ConversionAttempts::class)->begin($source, $claim, $attempt);
    $payload = json_encode(['ocr_response' => ['model' => 'mistral-ocr-latest', 'pages' => [['index' => 0, 'markdown' => 'Complete recovered OCR']], 'usage_info' => ['pages_processed' => 1]], 'provider_request_id' => 'known-request'], JSON_THROW_ON_ERROR);
    $stored = app(ConversionSpool::class)->store($source, $attempt, $payload);
    $attempt->update(['status' => 'result_received', 'callback_storage_key' => $stored['key'], 'callback_sha256' => $stored['sha256']]);
    $job->refresh()->update(['status' => 'failed', 'error_code' => 'conversion_infrastructure_failure', 'claim_token' => null, 'lease_expires_at' => null, 'metadata' => ['technical_retry_exhausted' => true]]);
    $source->update(['conversion_status' => 'failed']);
    $this->withHeader('Idempotency-Key', 'retry-publication')->postJson($this->base.'/'.$source->id.'/retry')->assertAccepted();
    Http::preventStrayRequests();
    convertChatAttachment($source);
    expect($source->fresh()->lifecycle)->toBe('ready')->and(AiInvocation::query()->count())->toBe(1)->and(AiUsageScope::query()->where('origin_type', 'upload')->count())->toBe(1);
    Http::assertNothingSent();
});

it('keeps the original payer on retry with another valid key of the same project', function (): void {
    $source = legacyChatAttachment($this);
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    $job->update(['status' => 'failed', 'error_code' => 'conversion_infrastructure_failure']);
    $source->update(['conversion_status' => 'failed']);
    [, $secondToken] = WikiFixtures::secondKey($this->workspace);
    $this->app['auth']->forgetGuards();
    $this->flushHeaders()->withHeader('X-Envai-Contract-Version', '3')->withToken($secondToken);
    $this->withHeader('Idempotency-Key', 'retry-other-key')->postJson($this->base.'/'.$source->id.'/retry')->assertAccepted();
    $scopeId = $source->fresh()->metadata['current_usage_scope'];

    expect(AiUsageScope::query()->where('origin_id', $scopeId)->value('api_key_id'))->toBe($source->api_key_id)
        ->and($source->fresh()->api_key_id)->toBe($source->api_key_id);
});

it('refuses a new paid retry when the original key was revoked', function (): void {
    $source = legacyChatAttachment($this);
    $job = FileConversionJob::query()->where('chat_attachment_id', $source->id)->firstOrFail();
    $job->update(['status' => 'failed', 'error_code' => 'conversion_infrastructure_failure']);
    $source->update(['conversion_status' => 'failed']);
    app(ApiKeyService::class)->revoke(ApiKey::query()->findOrFail($source->api_key_id));
    [, $secondToken] = WikiFixtures::secondKey($this->workspace);
    $this->app['auth']->forgetGuards();
    $this->flushHeaders()->withHeader('X-Envai-Contract-Version', '3')->withToken($secondToken);
    $this->withHeader('Idempotency-Key', 'retry-revoked')->postJson($this->base.'/'.$source->id.'/retry')->assertStatus(403)->assertJsonPath('error.code', 'forbidden_scope');
});
