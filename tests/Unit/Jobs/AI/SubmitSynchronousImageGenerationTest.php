<?php

declare(strict_types=1);

use App\Events\AI\ImageGenerationFinalized;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderRegistry;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Event::fake();
    Storage::fake('public');
    Storage::fake('local');
    Config::set('services.vertex.api_key', 'test-vertex-key');
});

function buildDeps(): array
{
    return [
        app(ProviderRegistry::class),
        app(DtoRehydrationHelper::class),
        app(ResultFinalizer::class),
        app(FallbackOrchestrator::class),
        app(StateTransitionService::class),
        app(ProviderEventRecorder::class),
    ];
}

function makeVertexAttemptAndRequest(): array
{
    $record = new ImageGenerationRequestRecord;
    $record->model = 'vertex/google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'vertex';
    $record->provider_driver = 'App\\Services\\AI\\Vertex\\VertexProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Vertex\\Images\\NanoBanana2';
    $record->allowed_providers = ['vertex'];
    $record->status = GenerationStatus::Accepted;
    $record->request_payload = ['prompt' => 'A sunset', 'webhook_url' => 'https://example.com/webhook'];
    $record->effective_payload = ['prompt' => 'A sunset'];
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'vertex';
    $attempt->model = 'vertex/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Vertex\\VertexProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Vertex\\Images\\NanoBanana2';
    $attempt->callback_token = 'test-cb';
    $attempt->status = GenerationStatus::Accepted;
    $attempt->request_payload = ['prompt' => 'A sunset', 'webhook_url' => 'https://example.com/webhook'];
    $attempt->effective_payload = ['prompt' => 'A sunset'];
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    return [$record, $attempt];
}

describe('SubmitSynchronousImageGeneration job', function (): void {
    it('no-ops when request does not exist', function (): void {
        $job = new SubmitSynchronousImageGeneration('igr_nonexistent', 'iga_nonexistent');

        expect(function () use ($job): void {
            $job->handle(...buildDeps());
        })->not->toThrow(Throwable::class);
    });

    it('no-ops when request is already in terminal state', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'vertex/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'vertex';
        $record->status = GenerationStatus::Succeeded;
        $record->completed_at = now();
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'vertex';
        $attempt->model = 'vertex/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Vertex\\VertexProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Vertex\\Images\\NanoBanana2';
        $attempt->callback_token = 'test-token';
        $attempt->status = GenerationStatus::Succeeded;
        $attempt->completed_at = now();
        $attempt->request_payload = ['prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $attempt->effective_payload = ['prompt' => 'test'];
        $attempt->save();

        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();
    });

    it('no-ops when attempt does not match current_attempt_id', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();

        $staleAttemptId = 'iga_stale';

        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), $staleAttemptId);
        $job->handle(...buildDeps());

        Http::assertNothingSent();
    });

    it('no-ops when attempt is superseded', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'vertex/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'vertex';
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'vertex';
        $attempt->model = 'vertex/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Vertex\\VertexProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Vertex\\Images\\NanoBanana2';
        $attempt->callback_token = 'test-token';
        $attempt->status = GenerationStatus::Accepted;
        $attempt->superseded_at = now();
        $attempt->request_payload = ['prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $attempt->effective_payload = ['prompt' => 'test'];
        $attempt->save();

        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();
    });

    it('submits to vertex and finalizes on success', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => base64_encode('fake-image-binary'),
                                    ],
                                ],
                            ],
                        ],
                    ],
                ],
            ], 200),
        ]);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        $record = $record->fresh();
        expect($record)->not->toBeNull();
        expect($record->status)->toBe(GenerationStatus::Succeeded);
        expect($record->completed_at)->not->toBeNull();
        expect($record->result_payload)->not->toBeNull();
        expect($record->result_files)->not->toBeNull();

        Event::assertDispatched(ImageGenerationFinalized::class, function (ImageGenerationFinalized $event) use ($record): bool {
            return $event->requestId === (string) $record->getKey()
                && $event->status === GenerationStatus::Succeeded;
        });
    });

    it('submits to vertex and finalizes on failure with error_payload', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'error' => ['code' => 503, 'message' => 'Service Unavailable', 'status' => 'UNAVAILABLE'],
            ], 503),
        ]);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('provider_5xx');

        Event::assertDispatched(ImageGenerationFinalized::class, function (ImageGenerationFinalized $event) use ($record): bool {
            return $event->requestId === (string) $record->getKey()
                && $event->status === GenerationStatus::Failed;
        });
    });

    it('submits to vertex and finalizes on transport failure', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => function (): never {
                throw new ConnectionException('Connection refused');
            },
        ]);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->error_payload['code'])->toBe('provider_transport_error');

        Event::assertDispatched(ImageGenerationFinalized::class);
    });

    it('does not submit to vertex twice when the claim is already acquired by a concurrent worker', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();

        $attempt->update(['submitted_at' => now()]);

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => base64_encode('fake-image-binary'),
                                    ],
                                ],
                            ],
                        ],
                    ],
                ],
            ], 200),
        ]);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Accepted);
    });

    it('recovers a terminal current attempt by projecting it onto a non-terminal parent request', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();

        $attempt->update([
            'status' => GenerationStatus::Succeeded->value,
            'completed_at' => now(),
            'result_payload' => ['model' => 'google/nano-banana-2', 'prompt' => 'A sunset', 'images' => [], 'provider' => 'vertex'],
        ]);

        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Succeeded);
        expect($record->completed_at)->not->toBeNull();
    });

    it('recovers a terminal failed attempt by projecting it onto a non-terminal parent request and dispatching the finalized event', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();

        $attempt->update([
            'status' => GenerationStatus::Failed->value,
            'completed_at' => now(),
            'error_payload' => ['code' => 'vertex_safety_block', 'message' => 'Blocked by safety'],
        ]);

        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('vertex_safety_block');

        Event::assertDispatched(ImageGenerationFinalized::class);
    });

    it('resolves upload_id inputs to base64 bytes in the upstream provider payload', function (): void {
        Storage::fake('local');

        $fakeImageContent = 'fake-upload-content-for-vertex';
        Storage::disk('local')->put('uploads/vertex-rehydrate-test.png', $fakeImageContent);

        $upload = ImageUploadRecord::query()->create([
            'disk' => 'local',
            'file_path' => 'uploads/vertex-rehydrate-test.png',
            'mime_type' => 'image/png',
            'size' => strlen($fakeImageContent),
            'original_filename' => 'vertex-rehydrate-test.png',
            'expires_at' => now()->addDay(),
        ]);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'vertex/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'vertex';
        $record->provider_driver = 'App\\Services\\AI\\Vertex\\VertexProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Vertex\\Images\\NanoBanana2';
        $record->allowed_providers = ['vertex'];
        $record->status = GenerationStatus::Accepted;
        $record->request_payload = [
            'prompt' => 'Edit this',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'upload_id', 'payload' => (string) $upload->getKey()],
            ],
        ];
        $record->effective_payload = [
            'prompt' => 'Edit this',
            'input_images' => [
                ['type' => 'upload_id', 'payload' => (string) $upload->getKey(), 'mime_type' => 'image/png'],
            ],
        ];
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'vertex';
        $attempt->model = 'vertex/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Vertex\\VertexProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Vertex\\Images\\NanoBanana2';
        $attempt->callback_token = 'test-cb';
        $attempt->status = GenerationStatus::Accepted;
        $attempt->request_payload = $record->request_payload;
        $attempt->effective_payload = $record->effective_payload;
        $attempt->save();

        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        $expectedBase64 = base64_encode($fakeImageContent);

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => base64_encode('output-image'),
                                    ],
                                ],
                            ],
                        ],
                    ],
                ],
            ], 200),
        ]);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Succeeded);

        Http::assertSent(function (Request $request) use ($expectedBase64): bool {
            $body = json_decode($request->body(), true);
            $parts = $body['contents'][0]['parts'] ?? [];

            $imageParts = array_values(array_filter($parts, fn ($p): bool => isset($p['inlineData'])));

            if ($imageParts === []) {
                return false;
            }

            $imagePart = $imageParts[0];
            $data = $imagePart['inlineData']['data'] ?? null;

            return is_string($data)
                && $data === $expectedBase64
                && ! str_contains($data, 'upl_');
        });

        Http::assertSentCount(1);
    });

    it('recovers a stale claimed attempt by finalizing as failed when the lease has expired', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();

        $attempt->update([
            'submitted_at' => now()->subMinutes(5),
            'status' => GenerationStatus::Submitted->value,
            'next_poll_at' => now()->subMinutes(3),
        ]);

        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('provider_worker_timeout');

        Event::assertDispatched(ImageGenerationFinalized::class);
    });

    it('finalizes as failed with upload_expired when a persisted upload has expired during rehydration', function (): void {
        Storage::fake('local');

        $upload = ImageUploadRecord::query()->create([
            'disk' => 'local',
            'file_path' => 'uploads/expired-upload.png',
            'mime_type' => 'image/png',
            'size' => 100,
            'original_filename' => 'expired-upload.png',
            'expires_at' => now()->subHour(),
        ]);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'vertex/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'vertex';
        $record->provider_driver = 'App\\Services\\AI\\Vertex\\VertexProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Vertex\\Images\\NanoBanana2';
        $record->allowed_providers = ['vertex'];
        $record->status = GenerationStatus::Accepted;
        $record->request_payload = [
            'prompt' => 'Edit this',
            'webhook_url' => 'https://example.com/webhook',
            'input_images' => [
                ['type' => 'upload_id', 'payload' => (string) $upload->getKey()],
            ],
        ];
        $record->effective_payload = [
            'prompt' => 'Edit this',
            'input_images' => [
                ['type' => 'upload_id', 'payload' => (string) $upload->getKey(), 'mime_type' => 'image/png'],
            ],
        ];
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'vertex';
        $attempt->model = 'vertex/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Vertex\\VertexProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Vertex\\Images\\NanoBanana2';
        $attempt->callback_token = 'test-cb';
        $attempt->status = GenerationStatus::Accepted;
        $attempt->request_payload = $record->request_payload;
        $attempt->effective_payload = $record->effective_payload;
        $attempt->save();

        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('upload_expired');

        Event::assertDispatched(ImageGenerationFinalized::class);
    });

    it('finalizes as failed with upload_unavailable when a persisted upload record is missing during rehydration', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();

        $record->update([
            'request_payload' => [
                'prompt' => 'Edit this',
                'webhook_url' => 'https://example.com/webhook',
                'input_images' => [
                    ['type' => 'upload_id', 'payload' => 'upl_nonexistent'],
                ],
            ],
            'effective_payload' => [
                'prompt' => 'Edit this',
                'input_images' => [
                    ['type' => 'upload_id', 'payload' => 'upl_nonexistent', 'mime_type' => 'image/png'],
                ],
            ],
        ]);

        $attempt->update([
            'request_payload' => $record->request_payload,
            'effective_payload' => $record->effective_payload,
        ]);

        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('upload_unavailable');

        Event::assertDispatched(ImageGenerationFinalized::class);
    });
});
