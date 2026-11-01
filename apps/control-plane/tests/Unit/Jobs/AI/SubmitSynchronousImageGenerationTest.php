<?php

declare(strict_types=1);

use App\Events\AI\ImageGenerationFinalized;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ApiKey;
use App\Models\BillingReservation;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\Project;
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
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;

beforeEach(function (): void {
    Event::fake();
    Storage::fake('public');
    Storage::fake('local');
    config()->set('filesystems.default', 'public');
    Config::set('services.vertex.api_key', 'test-vertex-key');
    Config::set('services.recraft.api_key', 'test-recraft-key');
    Config::set('services.recraft.base_url', 'https://external.api.recraft.ai');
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

function attachTestProjectScope(
    ImageGenerationRequestRecord $record,
    ?Project $project = null,
    ?ApiKey $apiKey = null,
): void {
    $project ??= Project::factory()->create();
    $apiKey ??= ApiKey::factory()->for($project)->create();
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
}

function makeVertexAttemptAndRequest(): array
{
    $record = new ImageGenerationRequestRecord;
    attachTestProjectScope($record);
    $record->model = 'vertex/google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'vertex';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
    $record->allowed_providers = ['vertex'];
    $record->status = GenerationStatus::Accepted;
    $record->request_payload = ['prompt' => 'A sunset', 'webhook_url' => 'https://example.com/webhook'];
    $record->effective_payload = ['prompt' => 'A sunset'];
    $record->expires_at = now()->addHours(2);
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'vertex';
    $attempt->model = 'vertex/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
    $attempt->callback_token = 'test-cb';
    $attempt->status = GenerationStatus::Accepted;
    $attempt->request_payload = ['prompt' => 'A sunset', 'webhook_url' => 'https://example.com/webhook'];
    $attempt->effective_payload = ['prompt' => 'A sunset'];
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    return [$record, $attempt];
}

function makeRecraftAttemptAndRequest(string $canonicalModel, string $concreteModel, string $modelDriverClass, array $effectivePayload = []): array
{
    $record = new ImageGenerationRequestRecord;
    attachTestProjectScope($record);
    $record->model = $canonicalModel;
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'recraft';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Recraft\\RecraftProviderDriver';
    $record->model_driver = $modelDriverClass;
    $record->allowed_providers = ['recraft'];
    $record->status = GenerationStatus::Accepted;
    $record->request_payload = array_merge(['prompt' => 'Test prompt', 'webhook_url' => 'https://example.com/webhook'], $effectivePayload);
    $record->effective_payload = array_merge(['prompt' => 'Test prompt'], $effectivePayload);
    $record->expires_at = now()->addHours(2);
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'recraft';
    $attempt->model = $concreteModel;
    $attempt->canonical_model = $canonicalModel;
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Recraft\\RecraftProviderDriver';
    $attempt->model_driver = $modelDriverClass;
    $attempt->callback_token = 'test-cb';
    $attempt->status = GenerationStatus::Accepted;
    $attempt->request_payload = $record->request_payload;
    $attempt->effective_payload = $record->effective_payload;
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
        attachTestProjectScope($record);
        $record->model = 'vertex/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'vertex';
        $record->status = GenerationStatus::Succeeded;
        $record->completed_at = now();
        assignGenerationDeadline($record);
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'vertex';
        $attempt->model = 'vertex/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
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

    it('does not submit queued work after its original project key is revoked', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();
        ApiKey::query()->whereKey($record->api_key_id)->update(['revoked_at' => now()]);
        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();
        expect($attempt->fresh()->status)->toBe(GenerationStatus::Accepted);
    });

    it('releases an unsubmitted claim when the original key is revoked at the provider boundary', function (): void {
        [$record, $attempt] = makeVertexAttemptAndRequest();
        $revoked = false;
        DB::listen(function ($query) use (&$revoked, $record): void {
            if (! $revoked && str_contains(mb_strtolower($query->sql), 'select') && str_contains(mb_strtolower($query->sql), 'api_keys')) {
                $revoked = true;
                ApiKey::query()->whereKey($record->api_key_id)->update(['revoked_at' => now()]);
            }
        });
        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();
        expect($revoked)->toBeTrue()
            ->and($attempt->fresh()->status)->toBe(GenerationStatus::Accepted)
            ->and($attempt->fresh()->submitted_at)->toBeNull();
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
        attachTestProjectScope($record);
        $record->model = 'vertex/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'vertex';
        $record->status = GenerationStatus::Accepted;
        assignGenerationDeadline($record);
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'vertex';
        $attempt->model = 'vertex/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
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
                                        'data' => validPngBase64(),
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
                                        'data' => validPngBase64(),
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

        $fakeImageBytes = base64_decode(validPngBase64(), true);
        Storage::disk('local')->put('uploads/vertex-rehydrate-test.png', $fakeImageBytes);
        $project = Project::factory()->create();
        $apiKey = ApiKey::factory()->for($project)->create();

        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $project->getKey(),
            'api_key_id' => (string) $apiKey->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/vertex-rehydrate-test.png',
            'mime_type' => 'image/png',
            'size' => strlen($fakeImageBytes),
            'original_filename' => 'vertex-rehydrate-test.png',
            'expires_at' => now()->addDay(),
        ]);

        $record = new ImageGenerationRequestRecord;
        attachTestProjectScope($record, $project, $apiKey);
        $record->model = 'vertex/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'vertex';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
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
        $record->expires_at = now()->addHours(2);
        $record->save();

        $upload->update(['request_id' => (string) $record->getKey(), 'bound_at' => now()]);

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'vertex';
        $attempt->model = 'vertex/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
        $attempt->callback_token = 'test-cb';
        $attempt->status = GenerationStatus::Accepted;
        $attempt->request_payload = $record->request_payload;
        $attempt->effective_payload = $record->effective_payload;
        $attempt->save();

        $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

        $expectedBase64 = base64_encode($fakeImageBytes);

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [
                    [
                        'content' => [
                            'parts' => [
                                [
                                    'inlineData' => [
                                        'mimeType' => 'image/png',
                                        'data' => validPngBase64(),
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

        $project = Project::factory()->create();
        $apiKey = ApiKey::factory()->for($project)->create();
        $upload = ImageUploadRecord::factory()->create([
            'project_id' => (string) $project->getKey(),
            'api_key_id' => (string) $apiKey->getKey(),
            'disk' => 'local',
            'file_path' => 'uploads/expired-upload.png',
            'mime_type' => 'image/png',
            'size' => 100,
            'original_filename' => 'expired-upload.png',
            'expires_at' => now()->subHour(),
        ]);

        $record = new ImageGenerationRequestRecord;
        attachTestProjectScope($record, $project, $apiKey);
        $record->model = 'vertex/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'vertex';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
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
        $record->expires_at = now()->addHours(2);
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'vertex';
        $attempt->model = 'vertex/google/nano-banana-2';
        $attempt->canonical_model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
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

    it('finalizes as failed without provider HTTP when billing is enabled and no reservation exists', function (): void {
        config()->set('billing.enabled', true);

        [$record, $attempt] = makeVertexAttemptAndRequest();
        $expiresAt = $record->expires_at;

        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();

        $record = $record->fresh();
        $attempt = $attempt->fresh();

        expect($record->status)->toBe(GenerationStatus::Failed)
            ->and($record->completed_at)->not->toBeNull()
            ->and($record->error_payload['code'])->toBe('billing_reservation_required')
            ->and($record->expires_at->getTimestamp())->toBe($expiresAt->getTimestamp())
            ->and($attempt->status)->toBe(GenerationStatus::Failed)
            ->and($attempt->submitted_at)->toBeNull()
            ->and(BillingReservation::query()->count())->toBe(0);

        Event::assertDispatched(ImageGenerationFinalized::class, function (ImageGenerationFinalized $event) use ($record): bool {
            return $event->requestId === (string) $record->getKey()
                && $event->status === GenerationStatus::Failed;
        });
    });
});

describe('SubmitSynchronousImageGeneration Recraft SVG rehydration', function (): void {
    it('recraft raster with format=svg surfaces provider_validation_error not internal_rehydration_error', function (): void {
        [$record, $attempt] = makeRecraftAttemptAndRequest(
            canonicalModel: 'recraft-ai/recraft-v4.1',
            concreteModel: 'recraft/recraft-ai/recraft-v4.1',
            modelDriverClass: 'App\\Services\\AI\\Providers\\Recraft\\Images\\RecraftV41',
            effectivePayload: ['format' => 'svg'],
        );

        Http::fake();

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        Http::assertNothingSent();

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Failed);
        expect($record->completed_at)->not->toBeNull();
        expect($record->error_payload)->not->toBeNull();
        expect($record->error_payload['code'])->toBe('provider_validation_error');
        expect($record->error_payload['message'])->toContain('svg');

        Event::assertDispatched(ImageGenerationFinalized::class);
    });

    it('recraft vector with format=svg succeeds through the queued job path', function (): void {
        [$record, $attempt] = makeRecraftAttemptAndRequest(
            canonicalModel: 'recraft-ai/recraft-v4.1-vector',
            concreteModel: 'recraft/recraft-ai/recraft-v4.1-vector',
            modelDriverClass: 'App\\Services\\AI\\Providers\\Recraft\\Images\\RecraftV41Vector',
            effectivePayload: ['format' => 'svg'],
        );

        Http::fake([
            'external.api.recraft.ai/*' => Http::response([
                'data' => [
                    ['url' => 'https://img.recraft.ai/generated/image.svg'],
                ],
            ], 200),
            'img.recraft.ai/*' => Http::response(
                '<svg xmlns="http://www.w3.org/2000/svg"><rect width="100" height="100"/></svg>',
                200,
                ['Content-Type' => 'image/svg+xml'],
            ),
        ]);

        $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());
        $job->handle(...buildDeps());

        $record = $record->fresh();
        expect($record->status)->toBe(GenerationStatus::Succeeded);
        expect($record->completed_at)->not->toBeNull();
        expect($record->result_payload)->not->toBeNull();
        expect($record->result_files)->not->toBeNull();

        Event::assertDispatched(ImageGenerationFinalized::class, function (ImageGenerationFinalized $event) use ($record): bool {
            return $event->requestId === (string) $record->getKey()
                && $event->status === GenerationStatus::Succeeded;
        });
    });
});
