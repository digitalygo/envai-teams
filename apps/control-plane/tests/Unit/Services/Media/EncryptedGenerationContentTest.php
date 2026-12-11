<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\Media\Casts\EncryptedGenerationJson;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\MediaEncryptionException;
use App\Services\Media\Exceptions\MediaKeyNotFoundException;
use App\Services\Media\MediaClock;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Support\Facades\DB;
use Tests\Support\InMemoryMediaKeyStore;

beforeEach(function (): void {
    $this->keys = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $this->keys);
});

function putGenerationKey(InMemoryMediaKeyStore $keys, string $requestId, string $key): void
{
    $keys->put('generation:'.$requestId, $key, now()->addHours(2));
}

function scopedEncryptedGenerationRecord(?string $id = null): ImageGenerationRequestRecord
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();
    $record = new ImageGenerationRequestRecord;
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();

    if ($id !== null) {
        $record->id = $id;
    }

    return $record;
}

it('encrypts request content fields at rest and decrypts through the generation key', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    putGenerationKey($this->keys, $requestId, random_bytes(32));

    $record = scopedEncryptedGenerationRecord($requestId);
    $record->model = 'test/model';
    $record->webhook_url = 'https://hooks.example.com/secret-target';
    $record->request_payload = ['prompt' => 'secret-prompt-marker'];
    $record->effective_payload = ['prompt' => 'secret-prompt-marker'];
    $record->routing_snapshot = ['provider' => 'replicate'];
    $record->expires_at = now()->addHours(2);
    $record->save();

    $raw = DB::table('image_generation_requests')->where('id', $requestId)->first();

    expect($raw->request_payload)->toBeString()->not->toContain('secret-prompt-marker');
    expect($raw->effective_payload)->toBeString()->not->toContain('secret-prompt-marker');
    expect($raw->routing_snapshot)->toBeString()->not->toContain('replicate');
    expect($raw->webhook_url)->not->toContain('hooks.example.com');

    $record->refresh();

    expect($record->request_payload['prompt'])->toBe('secret-prompt-marker');
    expect($record->effective_payload['prompt'])->toBe('secret-prompt-marker');
    expect($record->routing_snapshot)->toBe(['provider' => 'replicate']);
    expect($record->webhook_url)->toBe('https://hooks.example.com/secret-target');
});

it('roundtrips a maximum length encrypted webhook target through the widened column', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    putGenerationKey($this->keys, $requestId, random_bytes(32));

    $url = 'https://example.com/'.str_repeat('a', 2048 - strlen('https://example.com/'));

    $record = scopedEncryptedGenerationRecord($requestId);
    $record->model = 'test/model';
    $record->webhook_url = $url;
    $record->expires_at = now()->addHours(2);
    $record->save();

    $raw = DB::table('image_generation_requests')->where('id', $requestId)->first();

    expect(strlen($raw->webhook_url))->toBeGreaterThan(255);
    expect($raw->webhook_url)->not->toContain('example.com');

    $record->refresh();

    expect(strlen($url))->toBe(2048);
    expect($record->webhook_url)->toBe($url);
});

it('encrypts attempt content under the parent request scope and keeps error_code plaintext', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    putGenerationKey($this->keys, $requestId, random_bytes(32));

    $request = scopedEncryptedGenerationRecord($requestId);
    $request->model = 'test/model';
    $request->expires_at = now()->addHours(2);
    $request->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = $requestId;
    $attempt->attempt_number = 1;
    $attempt->status = 'failed';
    $attempt->request_payload = ['prompt' => 'attempt-secret-prompt'];
    $attempt->effective_payload = ['prompt' => 'attempt-secret-prompt'];
    $attempt->error_payload = ['code' => 'provider_5xx', 'message' => 'raw body secret'];
    $attempt->error_code = 'provider_5xx';
    $attempt->save();

    $raw = DB::table('image_generation_attempts')->where('id', $attempt->getKey())->first();

    expect($raw->request_payload)->toBeString()->not->toContain('attempt-secret-prompt');
    expect($raw->error_payload)->toBeString()->not->toContain('raw body secret');
    expect($raw->error_code)->toBe('provider_5xx');

    $attempt->refresh();

    expect($attempt->request_payload['prompt'])->toBe('attempt-secret-prompt');
    expect($attempt->error_payload['code'])->toBe('provider_5xx');
    expect($attempt->error_code)->toBe('provider_5xx');
});

it('fails closed when the generation key is missing for encrypted content', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    putGenerationKey($this->keys, $requestId, random_bytes(32));

    $record = scopedEncryptedGenerationRecord($requestId);
    $record->model = 'test/model';
    $record->request_payload = ['prompt' => 'secret'];
    $record->expires_at = now()->addHours(2);
    $record->save();

    $this->keys->delete('generation:'.$requestId);

    expect(fn () => $record->refresh()->request_payload)->toThrow(MediaKeyNotFoundException::class);
    expect(fn () => $record->refresh()->getAttribute('request_payload'))->toThrow(MediaKeyNotFoundException::class);
});

it('preserves plaintext casts when encryption is disabled', function (): void {
    config()->set('envai.media.encryption_enabled', false);

    $record = scopedEncryptedGenerationRecord();
    $record->model = 'test/model';
    $record->webhook_url = 'https://hooks.example.com/local-target';
    $record->request_payload = ['prompt' => 'local-prompt'];
    $record->expires_at = now()->addHours(2);
    $record->save();

    $raw = DB::table('image_generation_requests')->where('id', $record->getKey())->first();

    expect($raw->request_payload)->toContain('local-prompt');
    expect($raw->webhook_url)->toBe('https://hooks.example.com/local-target');

    $record->refresh();

    expect($record->request_payload)->toBe(['prompt' => 'local-prompt']);
    expect($record->webhook_url)->toBe('https://hooks.example.com/local-target');
});

it('rejects a model without a generation scope before encrypting', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $cast = new EncryptedGenerationJson;
    $model = new class extends Model {};

    expect(fn () => $cast->set($model, 'request_payload', ['prompt' => 'x'], []))
        ->toThrow(MediaEncryptionException::class, 'requires a generation scope');
});

it('requires the generation scope before storing encrypted content', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $record = new ImageGenerationRequestRecord;
    $record->model = 'test/model';

    expect(fn () => $record->request_payload = ['prompt' => 'x'])
        ->toThrow(MediaEncryptionException::class, 'scope is required');
});

it('rejects a non array generation payload', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    putGenerationKey($this->keys, $requestId, random_bytes(32));

    $record = scopedEncryptedGenerationRecord($requestId);
    $record->model = 'test/model';

    expect(fn () => $record->request_payload = 'not-an-array')
        ->toThrow(MediaEncryptionException::class, 'must be an array');
});

it('fails closed when the stored ciphertext is not a string envelope', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    putGenerationKey($this->keys, $requestId, random_bytes(32));

    $record = scopedEncryptedGenerationRecord($requestId);
    $record->model = 'test/model';
    $record->expires_at = now()->addHours(2);
    $record->save();

    DB::table('image_generation_requests')->where('id', $requestId)->update([
        'request_payload' => json_encode(['plain' => 'object']),
    ]);

    expect(fn () => $record->refresh()->request_payload)
        ->toThrow(MediaEncryptionException::class, 'not a string envelope');
});

it('encrypts provider event payloads and keeps lookup metadata plaintext', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    putGenerationKey($this->keys, $requestId, random_bytes(32));

    $request = scopedEncryptedGenerationRecord($requestId);
    $request->model = 'test/model';
    $request->expires_at = now()->addHours(2);
    $request->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = $requestId;
    $attempt->attempt_number = 1;
    $attempt->status = 'submitted';
    $attempt->save();

    $event = new ImageGenerationProviderEvent;
    $event->request_id = $requestId;
    $event->attempt_id = (string) $attempt->getKey();
    $event->provider = 'replicate';
    $event->event_kind = 'webhook';
    $event->payload_hash = 'hash-plaintext';
    $event->payload = ['prompt' => 'provider-event-secret'];
    $event->save();

    $raw = DB::table('image_generation_provider_events')->where('id', $event->getKey())->first();

    expect($raw->payload)->toBeString()->not->toContain('provider-event-secret');
    expect($raw->provider)->toBe('replicate');
    expect($raw->payload_hash)->toBe('hash-plaintext');
    expect($raw->event_kind)->toBe('webhook');

    expect($event->refresh()->payload['prompt'])->toBe('provider-event-secret');
});

it('encrypts delivery payloads and target urls and fails closed without the key', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    putGenerationKey($this->keys, $requestId, random_bytes(32));

    $request = scopedEncryptedGenerationRecord($requestId);
    $request->model = 'test/model';
    $request->expires_at = now()->addHours(2);
    $request->save();

    $delivery = new ImageGenerationDeliveryEvent;
    $delivery->request_id = $requestId;
    $delivery->event_name = 'image_generation_finalized';
    $delivery->target_url = 'https://hooks.example.com/delivery-target';
    $delivery->payload = ['prompt' => 'delivery-secret'];
    $delivery->save();

    $raw = DB::table('image_generation_delivery_events')->where('id', $delivery->getKey())->first();

    expect($raw->payload)->toBeString()->not->toContain('delivery-secret');
    expect($raw->target_url)->not->toContain('hooks.example.com');

    $delivery->refresh();

    expect($delivery->target_url)->toBe('https://hooks.example.com/delivery-target');
    expect($delivery->payload['prompt'])->toBe('delivery-secret');

    $this->keys->delete('generation:'.$requestId);

    expect(fn () => $delivery->refresh()->target_url)->toThrow(MediaKeyNotFoundException::class);
});

it('does not persist provider events without a matched active attempt', function (): void {
    config()->set('envai.media.encryption_enabled', false);

    $recorder = app(ProviderEventRecorder::class);

    $recorder->recordWebhook(
        requestId: null,
        attemptId: null,
        provider: 'replicate',
        providerEventId: 'evt-unmatched',
        providerJobId: null,
        payload: ['prompt' => 'unmatched-secret'],
    );

    expect(ImageGenerationProviderEvent::query()->count())->toBe(0);

    $request = scopedEncryptedGenerationRecord();
    $request->model = 'test/model';
    $request->expires_at = now()->subMinute();
    $request->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $request->getKey();
    $attempt->attempt_number = 1;
    $attempt->status = 'submitted';
    $attempt->save();

    $recorder->recordWebhook(
        requestId: (string) $request->getKey(),
        attemptId: (string) $attempt->getKey(),
        provider: 'replicate',
        providerEventId: 'evt-expired',
        providerJobId: null,
        payload: ['prompt' => 'expired-secret'],
    );

    expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
});

it('does not record a provider event at the exact deadline boundary', function (): void {
    config()->set('envai.media.encryption_enabled', false);

    $recorder = app(ProviderEventRecorder::class);
    $boundary = app(MediaClock::class)->now();

    $request = scopedEncryptedGenerationRecord();
    $request->model = 'test/model';
    $request->expires_at = $boundary;
    $request->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $request->getKey();
    $attempt->attempt_number = 1;
    $attempt->status = 'submitted';
    $attempt->save();

    $recorder->recordWebhook(
        requestId: (string) $request->getKey(),
        attemptId: (string) $attempt->getKey(),
        provider: 'replicate',
        providerEventId: 'evt-boundary',
        providerJobId: null,
        payload: ['prompt' => 'boundary-secret'],
    );

    expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
});

it('does not record a provider event for a superseded attempt', function (): void {
    config()->set('envai.media.encryption_enabled', false);

    $recorder = app(ProviderEventRecorder::class);

    $request = scopedEncryptedGenerationRecord();
    $request->model = 'test/model';
    $request->expires_at = now()->addHour();
    $request->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $request->getKey();
    $attempt->attempt_number = 1;
    $attempt->status = 'submitted';
    $attempt->superseded_at = now();
    $attempt->save();

    $recorder->recordWebhook(
        requestId: (string) $request->getKey(),
        attemptId: (string) $attempt->getKey(),
        provider: 'replicate',
        providerEventId: 'evt-superseded',
        providerJobId: null,
        payload: ['prompt' => 'superseded-secret'],
    );

    expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
});

it('returns no payload hash and records nothing when the generation key is lost', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $recorder = app(ProviderEventRecorder::class);

    $request = scopedEncryptedGenerationRecord();
    $request->model = 'test/model';
    $request->expires_at = now()->addHour();
    $request->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $request->getKey();
    $attempt->attempt_number = 1;
    $attempt->status = 'submitted';
    $attempt->save();

    expect($recorder->payloadHash((string) $request->getKey(), ['prompt' => 'lost-key-secret']))->toBeNull();

    $recorder->recordWebhook(
        requestId: (string) $request->getKey(),
        attemptId: (string) $attempt->getKey(),
        provider: 'replicate',
        providerEventId: 'evt-lost-key',
        providerJobId: null,
        payload: ['prompt' => 'lost-key-secret'],
    );

    expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
});

it('encrypts provider identifiers at rest and stores deterministic lookup hashes', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    putGenerationKey($this->keys, $requestId, random_bytes(32));

    $request = scopedEncryptedGenerationRecord($requestId);
    $request->model = 'test/model';
    $request->callback_token = 'callback-secret-token';
    $request->provider_request_id = 'provider-request-secret';
    $request->provider_job_id = 'provider-job-secret';
    $request->expires_at = now()->addHours(2);
    $request->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = $requestId;
    $attempt->attempt_number = 1;
    $attempt->callback_token = 'callback-secret-token';
    $attempt->provider_request_id = 'provider-request-secret';
    $attempt->provider_job_id = 'provider-job-secret';
    $attempt->status = 'submitted';
    $attempt->save();

    $event = new ImageGenerationProviderEvent;
    $event->request_id = $requestId;
    $event->attempt_id = (string) $attempt->getKey();
    $event->provider = 'replicate';
    $event->provider_event_id = 'provider-event-secret';
    $event->provider_job_id = 'provider-job-secret';
    $event->event_kind = 'webhook';
    $event->payload_hash = 'hash';
    $event->payload = ['status' => 'succeeded'];
    $event->save();

    $secret = (string) config('envai.media.identifier_lookup_secret');

    $rawRequest = DB::table('image_generation_requests')->where('id', $requestId)->first();
    $rawAttempt = DB::table('image_generation_attempts')->where('id', $attempt->getKey())->first();
    $rawEvent = DB::table('image_generation_provider_events')->where('id', $event->getKey())->first();

    expect($rawRequest->callback_token)->not->toContain('callback-secret-token');
    expect($rawRequest->provider_request_id)->not->toContain('provider-request-secret');
    expect($rawRequest->provider_job_id)->not->toContain('provider-job-secret');
    expect($rawAttempt->callback_token)->not->toContain('callback-secret-token');
    expect($rawAttempt->provider_job_id)->not->toContain('provider-job-secret');
    expect($rawEvent->provider_event_id)->not->toContain('provider-event-secret');
    expect($rawEvent->provider_job_id)->not->toContain('provider-job-secret');

    expect($rawRequest->callback_token_lookup)->toBe(hash_hmac('sha256', 'callback-secret-token', $secret));
    expect($rawRequest->provider_request_id_lookup)->toBe(hash_hmac('sha256', 'provider-request-secret', $secret));
    expect($rawAttempt->provider_job_id_lookup)->toBe(hash_hmac('sha256', 'provider-job-secret', $secret));
    expect($rawEvent->provider_event_id_lookup)->toBe(hash_hmac('sha256', 'provider-event-secret', $secret));

    $request->refresh();
    expect($request->provider_job_id)->toBe('provider-job-secret');
    expect($attempt->refresh()->provider_request_id)->toBe('provider-request-secret');
    expect($event->refresh()->provider_event_id)->toBe('provider-event-secret');

    expect($request->toArray())->not->toHaveKey('provider_job_id_lookup');
    expect($attempt->toArray())->not->toHaveKey('callback_token_lookup');
    expect($event->toArray())->not->toHaveKey('provider_event_id_lookup');
});

it('fails closed without decrypting when the generation key is lost but keeps the lookup hash', function (): void {
    config()->set('envai.media.encryption_enabled', true);

    $requestId = (new ImageGenerationRequestRecord)->newUniqueId();
    putGenerationKey($this->keys, $requestId, random_bytes(32));

    $request = scopedEncryptedGenerationRecord($requestId);
    $request->model = 'test/model';
    $request->provider_job_id = 'provider-job-secret';
    $request->expires_at = now()->addHours(2);
    $request->save();

    $this->keys->delete('generation:'.$requestId);

    expect(fn () => $request->refresh()->provider_job_id)->toThrow(MediaKeyNotFoundException::class);
    expect(DB::table('image_generation_requests')->where('id', $requestId)->value('provider_job_id_lookup'))
        ->toBe(hash_hmac('sha256', 'provider-job-secret', (string) config('envai.media.identifier_lookup_secret')));
});

it('matches attempts through the deterministic lookup hash without exposing the plaintext', function (): void {
    config()->set('envai.media.encryption_enabled', false);

    $request = scopedEncryptedGenerationRecord();
    $request->model = 'test/model';
    $request->expires_at = now()->addHour();
    $request->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $request->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->callback_token = 'lookup-match-token';
    $attempt->provider_job_id = 'lookup-match-job';
    $attempt->status = 'submitted';
    $attempt->save();

    $byToken = ImageGenerationAttemptRecord::query()
        ->where('callback_token_lookup', hash_hmac('sha256', 'lookup-match-token', (string) config('envai.media.identifier_lookup_secret')))
        ->first();
    $byJob = ImageGenerationAttemptRecord::query()
        ->where('provider_job_id_lookup', hash_hmac('sha256', 'lookup-match-job', (string) config('envai.media.identifier_lookup_secret')))
        ->first();

    expect($byToken?->getKey())->toBe($attempt->getKey());
    expect($byJob?->getKey())->toBe($attempt->getKey());
});
