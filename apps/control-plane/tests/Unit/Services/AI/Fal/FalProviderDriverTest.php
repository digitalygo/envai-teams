<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Providers\Fal\FalProviderDriver;
use App\Services\AI\Providers\Fal\Images\NanoBanana2;
use App\Services\AI\Providers\Replicate\ReplicateProviderDriver;
use App\Services\Media\Exceptions\RetentionWindowClosedException;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;

beforeEach(function (): void {
    Cache::flush();
    config()->set('services.fal.api_key', 'test-fal-key');
    config()->set('services.fal.base_url', 'https://queue.fal.run');
    config()->set('services.fal.webhook.expected_user_id', null);
});

function resolveFalDriver(): FalProviderDriver
{
    return new FalProviderDriver(app(Factory::class));
}

function makeFalPollingFixture(
    string $concreteModel = 'fal/google/nano-banana-2',
    string $canonicalModel = 'google/nano-banana-2',
    array $requestOverrides = [],
    ?string $attemptModel = null,
): array {
    if (isset($requestOverrides['expires_at'])) {
        $record = ImageGenerationRequestRecord::factory()->expiringAt($requestOverrides['expires_at'])->create([
            'model' => $canonicalModel,
            'provider' => 'fal',
            'provider_driver' => $requestOverrides['provider_driver'] ?? FalProviderDriver::class,
            'model_driver' => $requestOverrides['model_driver'] ?? NanoBanana2::class,
            'provider_job_id' => $requestOverrides['provider_job_id'] ?? null,
        ]);
    } else {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = $canonicalModel;
        $record->provider = 'fal';
        $record->provider_driver = $requestOverrides['provider_driver'] ?? FalProviderDriver::class;
        $record->model_driver = $requestOverrides['model_driver'] ?? NanoBanana2::class;
        $record->provider_job_id = $requestOverrides['provider_job_id'] ?? null;
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();
    }

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'fal';
    $attempt->model = $attemptModel ?? $concreteModel;
    $attempt->canonical_model = $canonicalModel;
    $attempt->provider_driver = $requestOverrides['attempt_provider_driver'] ?? 'App\\Services\\AI\\Fal\\FalProviderDriver';
    $attempt->model_driver = $requestOverrides['attempt_model_driver'] ?? 'App\\Services\\AI\\Fal\\Images\\NanoBanana2';
    $attempt->status = GenerationStatus::Submitted;
    $attempt->submitted_at = now();
    $attempt->save();

    $record->current_attempt_id = (string) $attempt->getKey();
    $record->save();

    return ['record' => $record, 'attempt' => $attempt];
}

describe('FalProviderDriver registration', function (): void {
    it('registers provider key as fal', function (): void {
        $driver = resolveFalDriver();

        expect($driver->key())->toBe('fal');
    });

    it('registers five model drivers', function (): void {
        $driver = resolveFalDriver();
        $models = $driver->models();

        expect($models)->toHaveKeys([
            'fal/google/nano-banana-2',
            'fal/google/nano-banana-2-edit',
            'fal/google/nano-banana-pro',
            'fal/flux/flux-2-pro',
            'fal/flux/flux-schnell',
        ]);
    });

    it('has no duplicate model codes across providers', function (): void {
        $registry = app(ProviderRegistry::class);

        expect(fn () => $registry->assertUniqueModelCodes())
            ->not->toThrow(Throwable::class);
    });

    it('does not collide with replicate model codes', function (): void {
        $driver = resolveFalDriver();
        $replicateDriver = new ReplicateProviderDriver(app(Factory::class));
        $replicateModels = array_keys($replicateDriver->models());
        $falModels = array_keys($driver->models());

        $intersection = array_intersect($replicateModels, $falModels);
        expect($intersection)->toBeEmpty();
    });
});

describe('FalProviderDriver submit', function (): void {
    beforeEach(function (): void {
        config()->set('services.fal.webhook.expected_user_id', 'test-fal-webhook-user');
    });

    it('submits with correct payload and returns queued status', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-abc-123',
                'response_url' => 'https://queue.fal.run/fal-ai/nano-banana-2/requests/req-abc-123',
                'status_url' => 'https://queue.fal.run/fal-ai/nano-banana-2/requests/req-abc-123/status',
                'cancel_url' => 'https://queue.fal.run/fal-ai/nano-banana-2/requests/req-abc-123/cancel',
                'queue_position' => 5,
            ], 200),
        ]);

        $driver = resolveFalDriver();
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'tok-submit-test';
        $record->save();

        $payload = ['prompt' => 'test', 'output_format' => 'png'];

        $result = $driver->submit($record, $modelDriver, $payload);

        expect($result)->toBeInstanceOf(ProviderSubmissionResultData::class);
        expect($result->providerRequestId)->toBe('req-abc-123');
        expect($result->providerJobId)->toBe('req-abc-123');
        expect($result->status)->toBe(GenerationStatus::Submitted);
        expect($result->meta['fal_queue_position'])->toBe(5);
    });

    it('throws generic exception without raw diagnostics on error', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'detail' => 'NSFW content detected in prompt',
            ], 422),
        ]);

        $driver = resolveFalDriver();

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'tok-error';
        $record->save();

        try {
            $driver->submit($record, app(NanoBanana2::class), ['prompt' => 'test']);
        } catch (ProviderResponseException $e) {
            expect($e->meta)->not->toHaveKey('detail');
            expect($e->meta['error_type'] ?? null)->toBe('fal_provider_error');
            expect($e->meta)->not->toContain('NSFW');
        }
    });

    it('throws generic transport exception without raw connection text', function (): void {
        Http::fake([
            'queue.fal.run/*' => function () {
                throw new ConnectionException(
                    'cURL error 6: Could not resolve host: queue.fal.run?fal_webhook=https://envai.example.com/api/v1/webhooks/providers/fal?callback_token=leaked-token-abc'
                );
            },
        ]);

        $driver = resolveFalDriver();

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'leaked-token-abc';
        $record->save();

        try {
            $driver->submit($record, app(NanoBanana2::class), ['prompt' => 'test']);
        } catch (ProviderTransportException $e) {
            expect($e->getMessage())->toBe('Fal queue submission failed.');
            expect($e->getMessage())->not->toContain('leaked-token-abc');
            expect($e->getMessage())->not->toContain('callback_token');
            expect($e->getMessage())->not->toContain('fal_webhook');
        }
    });
});

describe('FalProviderDriver status mapping', function (): void {
    it('maps COMPLETED to Succeeded', function (): void {
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        $update = $modelDriver->interpretLifecyclePayload(
            ['status' => 'COMPLETED', 'images' => [['url' => 'https://fal.media/files/test.png']]],
            $record,
        );

        expect($update->status)->toBe(GenerationStatus::Succeeded);
    });

    it('maps IN_QUEUE to Queued', function (): void {
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->save();

        $update = $modelDriver->interpretLifecyclePayload(['status' => 'IN_QUEUE'], $record);

        expect($update->status)->toBe(GenerationStatus::Queued);
    });

    it('maps IN_PROGRESS to Processing', function (): void {
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->save();

        $update = $modelDriver->interpretLifecyclePayload(['status' => 'IN_PROGRESS'], $record);

        expect($update->status)->toBe(GenerationStatus::Processing);
    });

    it('maps ERROR to Failed with sanitized message', function (): void {
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        $update = $modelDriver->interpretLifecyclePayload(
            ['status' => 'ERROR', 'error' => 'NSFW content detected'],
            $record,
        );

        expect($update->status)->toBe(GenerationStatus::Failed);
        expect($update->failure)->not->toBeNull();
        expect($update->failure->code)->toBe('fal_error');
        expect($update->failure->message)->toBe('Image generation failed');
        expect($update->failure->message)->not->toContain('NSFW');
    });
});

describe('FalProviderDriver polling', function (): void {
    it('returns envelope from status endpoint', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-poll',
                'status' => 'IN_PROGRESS',
            ], 200),
        ]);

        $driver = resolveFalDriver();

        ['record' => $record] = makeFalPollingFixture(
            requestOverrides: ['provider_job_id' => 'req-poll'],
        );

        $result = $driver->poll($record);

        expect($result)->toBeInstanceOf(ProviderWebhookEnvelopeData::class);
        expect($result->providerRequestId)->toBe('req-poll');
    });

    it('fetches result when status is COMPLETED', function (): void {
        Http::fake([
            'queue.fal.run/fal-ai/nano-banana-2/requests/req-done/status' => Http::response([
                'request_id' => 'req-done',
                'status' => 'COMPLETED',
            ], 200),
            'queue.fal.run/fal-ai/nano-banana-2/requests/req-done' => Http::response([
                'request_id' => 'req-done',
                'status' => 'COMPLETED',
                'images' => [
                    ['url' => 'https://fal.media/files/result.png'],
                ],
            ], 200),
        ]);

        $driver = resolveFalDriver();

        ['record' => $record] = makeFalPollingFixture(
            requestOverrides: ['provider_job_id' => 'req-done'],
        );

        $result = $driver->poll($record);

        expect($result)->toBeInstanceOf(ProviderWebhookEnvelopeData::class);
        expect($result->providerRequestId)->toBe('req-done');
        expect($result->payload['images'])->toBeArray()->toHaveCount(1);
    });

    it('throws when the generation window closed before a completed result is fetched', function (): void {
        Http::fake([
            'queue.fal.run/fal-ai/nano-banana-2/requests/req-expired/status' => Http::response([
                'request_id' => 'req-expired',
                'status' => 'COMPLETED',
            ], 200),
        ]);

        ['record' => $record] = makeFalPollingFixture(
            requestOverrides: [
                'provider_job_id' => 'req-expired',
                'expires_at' => now()->subMinute(),
            ],
        );

        expect(fn () => resolveFalDriver()->poll($record))
            ->toThrow(RetentionWindowClosedException::class);
    });

    it('returns ERROR when completed result fetch returns non-2xx', function (): void {
        Http::fake([
            'queue.fal.run/fal-ai/nano-banana-2/requests/req-broken/status' => Http::response([
                'request_id' => 'req-broken',
                'status' => 'COMPLETED',
            ], 200),
            'queue.fal.run/fal-ai/nano-banana-2/requests/req-broken' => Http::response('', 500),
        ]);

        $driver = resolveFalDriver();

        ['record' => $record] = makeFalPollingFixture(
            requestOverrides: ['provider_job_id' => 'req-broken'],
        );

        $result = $driver->poll($record);

        expect($result->payload['status'])->toBe('ERROR')
            ->and($result->syntheticFailure)->toBeTrue();
    });

    it('returns ERROR when completed result has no valid image URLs', function (): void {
        Http::fake([
            'queue.fal.run/fal-ai/nano-banana-2/requests/req-empty/status' => Http::response([
                'request_id' => 'req-empty',
                'status' => 'COMPLETED',
            ], 200),
            'queue.fal.run/fal-ai/nano-banana-2/requests/req-empty' => Http::response([
                'request_id' => 'req-empty',
                'status' => 'COMPLETED',
                'images' => [],
            ], 200),
        ]);

        $driver = resolveFalDriver();

        ['record' => $record] = makeFalPollingFixture(
            requestOverrides: ['provider_job_id' => 'req-empty'],
        );

        $result = $driver->poll($record);

        expect($result->payload['status'])->toBe('ERROR')
            ->and($result->syntheticFailure)->toBeTrue();
    });

    it('marks genuine upstream ERROR poll as non-synthetic failure', function (): void {
        Http::fake([
            'queue.fal.run/fal-ai/nano-banana-2/requests/req-upstream-err/status' => Http::response([
                'request_id' => 'req-upstream-err',
                'status' => 'ERROR',
                'error' => 'upstream_failed',
            ], 200),
        ]);

        $driver = resolveFalDriver();

        ['record' => $record] = makeFalPollingFixture(
            requestOverrides: ['provider_job_id' => 'req-upstream-err'],
        );

        $result = $driver->poll($record);

        expect($result->payload['status'])->toBe('ERROR')
            ->and($result->syntheticFailure)->toBeFalse();
    });

    it('returns empty payload when no provider job id', function (): void {
        $driver = resolveFalDriver();

        ['record' => $record] = makeFalPollingFixture();

        $result = $driver->poll($record);

        expect($result->payload)->toHaveKey('error');
    });

    it('polls successfully when model_driver has old pre-refactor FQCN', function (): void {
        Http::fake([
            'queue.fal.run/*' => Http::response([
                'request_id' => 'req-old-fqcn',
                'status' => 'IN_PROGRESS',
            ], 200),
        ]);

        $driver = resolveFalDriver();

        ['record' => $record] = makeFalPollingFixture(
            requestOverrides: [
                'provider_job_id' => 'req-old-fqcn',
                'provider_driver' => 'App\\Services\\AI\\Fal\\FalProviderDriver',
                'model_driver' => 'App\\Services\\AI\\Fal\\Images\\NanoBanana2',
                'attempt_model_driver' => 'App\\Services\\AI\\Fal\\Images\\NanoBanana2',
            ],
        );

        $result = $driver->poll($record);

        expect($result)->toBeInstanceOf(ProviderWebhookEnvelopeData::class);
        expect($result->providerRequestId)->toBe('req-old-fqcn');
    });

    it('returns error envelope for unknown concrete model without attempting transport', function (): void {
        Http::fake();

        $driver = resolveFalDriver();

        ['record' => $record] = makeFalPollingFixture(
            attemptModel: 'unknown/model-code',
            requestOverrides: [
                'provider_job_id' => 'req-unknown',
                'provider_driver' => 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver',
                'attempt_provider_driver' => 'App\\Services\\AI\\Providers\\Fal\\FalProviderDriver',
                'attempt_model_driver' => 'App\\Services\\AI\\Providers\\Fal\\Images\\UnknownModel',
            ],
        );

        $result = $driver->poll($record);

        expect($result->payload)->toHaveKey('error');
        expect($result->payload['error'])->toBe('Concrete model not registered with this provider.');

        Http::assertNothingSent();
    });
});

describe('FalProviderDriver webhook verification', function (): void {
    it('throws when required headers are missing', function (): void {
        $driver = resolveFalDriver();
        $request = Request::create('/webhook', 'POST', [], [], [], [], '{}');

        expect(fn () => $driver->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'Missing Fal webhook signature headers.');
    });

    it('throws when timestamp is outside tolerance', function (): void {
        $driver = resolveFalDriver();
        $staleTime = (string) (time() - 600);

        $request = Request::create('/webhook', 'POST', [], [], [], [
            'HTTP_X-Fal-Webhook-Request-Id' => 'req-test',
            'HTTP_X-Fal-Webhook-User-Id' => 'user-test',
            'HTTP_X-Fal-Webhook-Timestamp' => $staleTime,
            'HTTP_X-Fal-Webhook-Signature' => 'abcdef',
        ], '{}');

        expect(fn () => $driver->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'Fal webhook timestamp outside tolerance window.');
    });

    it('throws when expected user ID is configured and header does not match', function (): void {
        config()->set('services.fal.webhook.expected_user_id', 'envai-fal-user');
        $driver = resolveFalDriver();

        $request = Request::create('/webhook', 'POST', [], [], [], [
            'HTTP_X-Fal-Webhook-Request-Id' => 'req-test',
            'HTTP_X-Fal-Webhook-User-Id' => 'wrong-user-id',
            'HTTP_X-Fal-Webhook-Timestamp' => (string) time(),
            'HTTP_X-Fal-Webhook-Signature' => 'abcdef',
        ], '{}');

        expect(fn () => $driver->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'Fal webhook user ID mismatch.');
    });
});

describe('FalProviderDriver outlier statuses', function (): void {
    it('maps CANCELLED to Cancelled', function (): void {
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->save();

        $update = $modelDriver->interpretLifecyclePayload(['status' => 'CANCELLED'], $record);

        expect($update->status)->toBe(GenerationStatus::Cancelled);
    });

    it('maps unknown status to Submitted', function (): void {
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->save();

        $update = $modelDriver->interpretLifecyclePayload(['status' => 'UNKNOWN_STATE'], $record);

        expect($update->status)->toBe(GenerationStatus::Submitted);
    });
});
