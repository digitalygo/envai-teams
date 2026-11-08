<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\MediaBillingAggregate;
use App\Models\Project;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\ProviderEventStatus;
use App\Services\Media\Contracts\MediaKeyStore;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Tests\Support\InMemoryMediaKeyStore;

beforeEach(function (): void {
    Http::fake();
    config()->set('services.replicate.webhook_secret', null);
    app()->detectEnvironment(fn () => 'testing');
});

function makeTestRecordAndAttempt(string $callbackToken, string $providerJobId, bool $withProviderIds = true, ?DateTimeInterface $expiresAt = null): array
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();
    $record = new ImageGenerationRequestRecord;
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
    $record->model = 'google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'replicate';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $record->status = GenerationStatus::Processing;
    $record->submitted_at = now();
    assignGenerationDeadline($record, $expiresAt);
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'replicate/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $attempt->callback_token = $callbackToken;
    $attempt->provider_job_id = $providerJobId;
    $attempt->provider_request_id = $withProviderIds ? $providerJobId : null;
    $attempt->status = GenerationStatus::Submitted;
    $attempt->submitted_at = now();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    return ['record' => $record, 'attempt' => $attempt];
}

describe('ProviderWebhook Handle action', function (): void {
    it('accepts webhook when callback token matches', function (): void {
        $setup = makeTestRecordAndAttempt('tok-consistent', 'job-matched');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-consistent',
            ['id' => 'job-matched', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', $setup['record']->getKey())
            ->first();

        expect($event)->not->toBeNull();
        expect($event->status)->toBe(ProviderEventStatus::Accepted->value);
    });

    it('accepts webhook when callback token matches and record has no provider IDs yet', function (): void {
        $setup = makeTestRecordAndAttempt('tok-no-ids-yet', '', false);

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-no-ids-yet',
            ['id' => 'job-new', 'status' => 'starting'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);
    });

    it('ignores a webhook for a superseded attempt', function (): void {
        $setup = makeTestRecordAndAttempt('tok-superseded', 'job-superseded');

        $setup['attempt']->update(['superseded_at' => now()]);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-superseded',
            ['id' => 'job-superseded', 'status' => 'processing'],
        )->assertStatus(200)->assertJson(['status' => 'ok']);

        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
    });

    it('ignores a webhook for a terminal attempt', function (): void {
        $setup = makeTestRecordAndAttempt('tok-terminal', 'job-terminal');

        $setup['attempt']->update(['status' => GenerationStatus::Succeeded->value]);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-terminal',
            ['id' => 'job-terminal', 'status' => 'processing'],
        )->assertStatus(200)->assertJson(['status' => 'ok']);

        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
    });

    it('ignores a webhook when the request points at another current attempt', function (): void {
        $setup = makeTestRecordAndAttempt('tok-noncurrent', 'job-noncurrent');

        $setup['record']->update(['current_attempt_id' => 'iga_01ARZ3NDEKTSV4RRFFQ69G5FAV']);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-noncurrent',
            ['id' => 'job-noncurrent', 'status' => 'processing'],
        )->assertStatus(200)->assertJson(['status' => 'ok']);

        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
    });

    it('acknowledges an unmatched webhook with 200 and persists nothing', function (): void {
        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-mismatch-job',
            ['id' => 'job-different', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
    });

    it('rejects a callback whose token matches but provider ids do not', function (): void {
        makeTestRecordAndAttempt('tok-mismatch-ids', 'job-real');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-mismatch-ids',
            ['id' => 'job-other', 'status' => 'processing'],
        );

        $response->assertStatus(200)->assertJson(['status' => 'ok']);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
    });

    it('acknowledges a webhook for an expired generation without persisting', function (): void {
        makeTestRecordAndAttempt('tok-expired', 'job-expired', true, now()->subMinute());

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-expired',
            ['id' => 'job-expired', 'status' => 'processing'],
        );

        $response->assertStatus(200)->assertJson(['status' => 'ok']);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(0);
    });

    it('finalizes a matched terminal failure webhook', function (): void {
        $setup = makeTestRecordAndAttempt('tok-fail', 'job-fail');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-fail',
            ['id' => 'job-fail', 'status' => 'failed', 'error' => 'boom'],
        );

        $response->assertStatus(200)->assertJson(['status' => 'ok']);
        expect($setup['record']->refresh()->status)->toBe(GenerationStatus::Failed);
        expect(ImageGenerationProviderEvent::query()->count())->toBe(1);
    });

    it('does not double count a duplicate terminal callback', function (): void {
        $setup = makeTestRecordAndAttempt('tok-duplicate-terminal', 'job-duplicate-terminal');
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-duplicate-terminal';
        $payload = ['id' => 'job-duplicate-terminal', 'status' => 'failed', 'error' => 'provider failure'];

        $this->postJson($url, $payload)->assertOk();
        $aggregate = MediaBillingAggregate::query()
            ->where('project_id', $setup['record']->project_id)
            ->where('api_key_id', $setup['record']->api_key_id)
            ->where('cost_category', 'image_generation')
            ->firstOrFail();

        $this->postJson($url, $payload)->assertOk();
        $aggregate->refresh();

        expect($aggregate->unknown_observations)->toBe(1)
            ->and($aggregate->priced_observations)->toBe(0)
            ->and($aggregate->priced_total)->toBe('0.000000000000')
            ->and(array_keys($aggregate->getAttributes()))->toContain('project_id', 'api_key_id', 'admission_day', 'currency', 'cost_category')
            ->and(array_keys($aggregate->getAttributes()))->not->toContain('generation_id', 'request_id', 'attempt_id', 'provider_id');
    });

    it('reconciles an already-paid success after key revocation and keeps duplicate callback accounting stable', function (): void {
        $setup = makeTestRecordAndAttempt('tok-revoked-success', 'job-revoked-success');
        ApiKey::query()->whereKey($setup['record']->api_key_id)->update(['revoked_at' => now()]);
        $url = '/api/v1/webhooks/providers/replicate?callback_token=tok-revoked-success';
        $payload = ['id' => 'job-revoked-success', 'status' => 'succeeded', 'output' => []];

        $this->postJson($url, $payload)->assertOk();
        expect($setup['record']->fresh()->status)->toBe(GenerationStatus::Succeeded);

        $aggregate = MediaBillingAggregate::query()
            ->where('project_id', $setup['record']->project_id)
            ->where('api_key_id', $setup['record']->api_key_id)
            ->where('cost_category', 'image_generation')
            ->firstOrFail();
        $before = $aggregate->getAttributes();

        $this->postJson($url, $payload)->assertOk();

        expect($aggregate->fresh()->getAttributes())->toBe($before)
            ->and($aggregate->priced_observations + $aggregate->unknown_observations)->toBe(1);
    });

    it('falls back to provider job ID lookup on attempt row', function (): void {
        $project = Project::factory()->create();
        $apiKey = ApiKey::factory()->for($project)->create();
        $record = new ImageGenerationRequestRecord;
        $record->project_id = (string) $project->getKey();
        $record->api_key_id = (string) $apiKey->getKey();
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = '';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        assignGenerationDeadline($record);
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'replicate';
        $attempt->model = 'replicate/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $attempt->callback_token = '';
        $attempt->provider_job_id = 'job-direct';
        $attempt->provider_request_id = 'job-direct';
        $attempt->status = GenerationStatus::Submitted;
        $attempt->submitted_at = now();
        $attempt->save();

        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate',
            ['id' => 'job-direct', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', $record->getKey())
            ->first();

        expect($event)->not->toBeNull();
        expect($event->status)->toBe(ProviderEventStatus::Accepted->value);
    });

    it('rejects webhook when secret is configured and signature headers are missing', function (): void {
        config()->set('services.replicate.webhook_secret', 'whsec_test-secret');

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-signed',
            ['id' => 'job-signed', 'status' => 'processing'],
        );

        $response->assertStatus(401)
            ->assertJson([
                'error' => [
                    'type' => 'provider_error',
                    'message' => 'Missing Replicate webhook signature headers.',
                ],
            ]);
    });

    it('rejects webhooks for providers that do not support them', function (): void {
        $response = $this->postJson(
            '/api/v1/webhooks/providers/openai',
            ['id' => 'job-openai', 'status' => 'processing'],
        );

        $response->assertStatus(405)
            ->assertJson([
                'error' => [
                    'type' => 'provider_error',
                    'message' => 'OpenAI provider does not support webhooks.',
                ],
            ]);
    });

    it('rejects webhooks for unknown providers', function (): void {
        $response = $this->postJson(
            '/api/v1/webhooks/providers/nonexistent',
            ['id' => 'job-unknown', 'status' => 'processing'],
        );

        $response->assertStatus(422)
            ->assertJson([
                'error' => [
                    'type' => 'validation_error',
                    'details' => [
                        'model' => ['Unknown or unsupported model.'],
                    ],
                ],
            ]);
    });

    it('drops a duplicate webhook and still returns ok', function (): void {
        $setup = makeTestRecordAndAttempt('tok-dup', 'job-dup');

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-dup',
            ['id' => 'job-dup', 'status' => 'processing'],
        )->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-dup',
            ['id' => 'job-dup', 'status' => 'processing'],
        );

        $response->assertStatus(200)
            ->assertJson(['status' => 'ok']);

        $events = ImageGenerationProviderEvent::query()
            ->where('request_id', $setup['record']->getKey())
            ->get();

        expect($events)->toHaveCount(1);
        expect($events->last()->status)->toBe(ProviderEventStatus::Accepted->value);
    });

    it('applies one uniform throttle to matched and unknown callbacks', function (): void {
        makeTestRecordAndAttempt('tok-throttle', 'job-throttle');

        for ($i = 0; $i < 60; $i++) {
            $this->postJson(
                '/api/v1/webhooks/providers/replicate?callback_token=tok-throttle',
                ['id' => 'job-throttle', 'status' => 'processing'],
            )->assertStatus(200);
        }

        for ($i = 0; $i < 60; $i++) {
            $this->postJson(
                '/api/v1/webhooks/providers/replicate?callback_token=unknown-'.$i,
                ['id' => 'unknown-'.$i, 'status' => 'processing'],
            )->assertStatus(200);
        }

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-throttle',
            ['id' => 'job-throttle', 'status' => 'processing'],
        )->assertStatus(429);
    });
});

describe('ProviderWebhook event lifecycle', function (): void {
    it('fails closed without recording when the generation key is missing', function (): void {
        $setup = makeTestRecordAndAttempt('tok-keyless', 'job-keyless');

        app()->instance(MediaKeyStore::class, new InMemoryMediaKeyStore);
        config()->set('envai.media.encryption_enabled', true);

        $response = $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-keyless',
            ['id' => 'job-keyless', 'status' => 'processing'],
        );

        $response->assertStatus(200);

        expect(ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->count())->toBe(0);
    });

    it('marks a live processing error as failed-processing and permits a retry with the same payload', function (): void {
        $setup = makeTestRecordAndAttempt('tok-retry', 'job-retry');

        DB::table('image_generation_attempts')
            ->where('id', (string) $setup['attempt']->getKey())
            ->update(['model' => 'unknown/model']);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-retry',
            ['id' => 'job-retry', 'status' => 'processing'],
        )->assertStatus(200);

        $event = ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->firstOrFail();
        expect($event->status)->toBe(ProviderEventStatus::FailedProcessing->value);

        DB::table('image_generation_attempts')
            ->where('id', (string) $setup['attempt']->getKey())
            ->update(['model' => 'replicate/google/nano-banana-2']);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-retry',
            ['id' => 'job-retry', 'status' => 'processing'],
        )->assertStatus(200);

        expect($event->refresh()->status)->toBe(ProviderEventStatus::Accepted->value);
        expect(ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->count())->toBe(1);
    });

    it('retries a stale processing event instead of treating it as a live duplicate', function (): void {
        $setup = makeTestRecordAndAttempt('tok-stale', 'job-stale');

        $payload = ['id' => 'job-stale', 'status' => 'processing'];

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-stale',
            $payload,
        )->assertStatus(200);

        $event = ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->firstOrFail();

        DB::table('image_generation_provider_events')->where('id', $event->getKey())->update([
            'status' => ProviderEventStatus::Processing->value,
            'processed_at' => null,
            'updated_at' => now()->subMinutes(2),
        ]);

        $this->postJson(
            '/api/v1/webhooks/providers/replicate?callback_token=tok-stale',
            $payload,
        )->assertStatus(200);

        expect($event->refresh()->status)->toBe(ProviderEventStatus::Accepted->value);
        expect(ImageGenerationProviderEvent::query()->where('request_id', $setup['record']->getKey())->count())->toBe(1);
    });
});
