<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Models\User;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\Exceptions\MediaKeyNotFoundException;
use App\Services\Media\StagedUploadService;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Event;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Storage;
use Tests\Support\InMemoryMediaKeyStore;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Http::fake();
    $this->user = User::factory()->create();
    $this->prepareMediaProject($this->user);
});

describe('Image Status endpoint', function (): void {
    it('returns status for an accepted record', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Accepted;
        $this->assignMediaGenerationScope($record, $this->user);
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonStructure([
                'data' => [
                    'id',
                    'status',
                    'provider',
                    'initial_provider',
                    'routed',
                    'model',
                    'created_at',
                    'submitted_at',
                    'completed_at',
                    'expires_at',
                ],
            ])
            ->assertJsonPath('data.id', (string) $record->getKey())
            ->assertJsonPath('data.status', 'accepted')
            ->assertJsonPath('data.model', 'google/nano-banana-2')
            ->assertJsonPath('data.provider', 'replicate')
            ->assertJsonPath('data.initial_provider', 'replicate')
            ->assertJsonPath('data.routed', false);
    });

    it('returns status with result for a succeeded record', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_payload = [
            'model' => 'google/nano-banana-2',
            'provider' => 'replicate',
            'prompt' => 'Test prompt',
            'images' => [
                [
                    'provider_asset_id' => null,
                    'mime_type' => 'image/jpeg',
                    'source_url' => '/storage/generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg',
                    'format' => 'jpeg',
                ],
            ],
        ];
        $record->result_files = [
            [
                'artifact_id' => 'art_01ARZ3NDEKTSV4RRFFQ69G5FAV',
                'disk' => 'public',
                'object_key' => 'generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg',
                'mime_type' => 'image/jpeg',
                'size' => 12345,
                'download_url' => '/api/v1/artifacts/download?generation=01ARZ3NDEK&artifact=art_01ARZ3NDEKTSV4RRFFQ69G5FAV',
            ],
        ];
        $this->assignMediaGenerationScope($record, $this->user);
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.status', 'succeeded')
            ->assertJsonPath('data.result.model', 'google/nano-banana-2')
            ->assertJsonPath('data.result.images.0.source_url', '/storage/generated/01ARZ3NDEK/01ARZ3NDEK_0.jpeg')
            ->assertJsonPath('data.files.0.artifact_id', 'art_01ARZ3NDEKTSV4RRFFQ69G5FAV')
            ->assertJsonPath('data.files.0.mime_type', 'image/jpeg')
            ->assertJsonPath('data.files.0.size', 12345)
            ->assertJsonPath('data.files.0.download_url', '/api/v1/artifacts/download?generation=01ARZ3NDEK&artifact=art_01ARZ3NDEKTSV4RRFFQ69G5FAV')
            ->assertJsonMissingPath('data.files.0.disk')
            ->assertJsonMissingPath('data.files.0.object_key')
            ->assertJsonMissingPath('data.files.0.envelope')
            ->assertJsonMissingPath('data.files.0.wrapped_key');
    });

    it('returns status with error for a failed record', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->error_payload = [
            'code' => 'replicate_error',
            'message' => 'Image generation failed',
            'meta' => [
                'replicate_status' => 'failed',
                'error_hash' => hash('sha256', 'NSFW content detected'),
            ],
        ];
        $this->assignMediaGenerationScope($record, $this->user);
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.status', 'failed')
            ->assertJsonPath('data.error.code', 'replicate_error')
            ->assertJsonPath('data.error.message', 'Image generation failed')
            ->assertJsonPath('data.error.meta.error_hash', hash('sha256', 'NSFW content detected'));
    });

    it('returns status with completed_at and result after terminal lifecycle update', function (): void {
        Event::fake();
        Storage::fake('public');
        config()->set('filesystems.default', 'public');

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $this->assignMediaGenerationScope($record, $this->user);
        $record->save();

        $transitionService = app(StateTransitionService::class);
        $finalizer = app(ResultFinalizer::class);

        $update = new LifecycleUpdateData(
            status: GenerationStatus::Succeeded,
            response: new ImageGenerationResponseData(
                model: 'google/nano-banana-2',
                provider: 'replicate',
                prompt: 'A beautiful sunset landscape',
                images: [
                    new GeneratedImageData(
                        providerAssetId: 'asset-1',
                        mimeType: 'image/jpeg',
                        binaryPayload: 'sunset-binary-data',
                        sourceUrl: null,
                        format: 'jpeg',
                    ),
                ],
            ),
        );

        $transitionService->applyLifecycleUpdate($record, $update, 'webhook');
        $finalizer->finalize($record, $update);

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.status', 'succeeded')
            ->assertJsonPath('data.completed_at', fn ($completedAt) => $completedAt !== null)
            ->assertJsonPath('data.result.model', 'google/nano-banana-2')
            ->assertJsonPath('data.result.prompt', 'A beautiful sunset landscape')
            ->assertJsonPath('data.result.images.0.format', 'png');
    });

    it('returns 404 for non-existent record', function (): void {
        $response = $this->getJson('/api/v1/images/generations/non-existent-id');

        $response
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns status one second before the generation deadline and 404 at and after it', function (): void {
        $frozen = Carbon::parse('2026-09-17 12:00:00');

        Carbon::setTestNow($frozen);

        try {
            DB::statement(sprintf(
                <<<'SQL'
                create or replace function public.clock_timestamp() returns timestamptz language sql immutable as $body$ select timestamptz '%s' $body$
                SQL,
                $frozen->toIso8601String(),
            ));
            DB::statement('set local search_path = public, pg_catalog');

            $active = new ImageGenerationRequestRecord;
            $active->model = 'google/nano-banana-2';
            $this->assignMediaGenerationScope($active, $this->user, $frozen->copy()->addSecond());
            $active->save();

            $this->getJson("/api/v1/images/generations/{$active->getKey()}")->assertStatus(200);

            foreach ([$frozen->copy(), $frozen->copy()->subSecond()] as $deadline) {
                $expired = new ImageGenerationRequestRecord;
                $expired->model = 'google/nano-banana-2';
                $this->assignMediaGenerationScope($expired, $this->user, $deadline);
                $expired->save();

                $this->getJson("/api/v1/images/generations/{$expired->getKey()}")->assertStatus(404);
            }
        } finally {
            Carbon::setTestNow();
        }
    });

    it('returns 404 for a generation in another project created by the same person', function (): void {
        $foreignProject = Project::factory()->create([
            'company_id' => $this->mediaProject->company_id,
        ]);
        [$foreignKey] = $this->projectKey($foreignProject, $this->user);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->project_id = (string) $foreignProject->getKey();
        $record->api_key_id = (string) $foreignKey->getKey();
        $record->created_by_user_id = (string) $this->user->getKey();
        $record->created_at = now()->startOfSecond();
        $record->expires_at = $record->created_at->copy()->addHours(2);
        $record->save();

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")->assertStatus(404);
    });

    it('returns 404 when the generation key is no longer available', function (): void {
        config()->set('envai.media.encryption_enabled', true);
        app()->instance(MediaKeyStore::class, new InMemoryMediaKeyStore);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $this->assignMediaGenerationScope($record, $this->user, now()->addHour());
        $record->save();

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")->assertStatus(404);
    });

    it('returns 404 when the resource cannot materialize because the ciphertext is unreadable', function (): void {
        config()->set('envai.media.encryption_enabled', true);

        $keys = new InMemoryMediaKeyStore;
        app()->instance(MediaKeyStore::class, $keys);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $this->assignMediaGenerationScope($record, $this->user, now()->addHour());
        $record->save();

        $keys->put(StagedUploadService::generationKeyId((string) $record->getKey()), random_bytes(32), now()->addHour());

        DB::table('image_generation_requests')
            ->where('id', $record->getKey())
            ->update(['result_payload' => json_encode('not-a-valid-envelope')]);

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 404 when the record disappears before the post-materialization recheck', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $this->assignMediaGenerationScope($record, $this->user, now()->addHour());
        $record->save();

        $deleted = false;

        DB::listen(function ($query) use (&$deleted, $record): void {
            if ($deleted) {
                return;
            }

            if (str_contains($query->sql, 'image_generation_requests') && ! str_contains($query->sql, 'expires_at')) {
                $deleted = true;
                DB::table('image_generation_requests')->where('id', $record->getKey())->delete();
            }
        });

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 404 when the generation key disappears before the post-materialization key recheck', function (): void {
        config()->set('envai.media.encryption_enabled', true);

        $keys = new class extends InMemoryMediaKeyStore
        {
            public int $calls = 0;

            public function get(string $keyId): string
            {
                $this->calls++;

                if ($this->calls > 1) {
                    throw new MediaKeyNotFoundException('Media key is missing or has expired.');
                }

                return parent::get($keyId);
            }
        };

        app()->instance(MediaKeyStore::class, $keys);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $this->assignMediaGenerationScope($record, $this->user, now()->addHour());
        $record->save();

        $keys->put(StagedUploadService::generationKeyId((string) $record->getKey()), random_bytes(32), now()->addHour());

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 404 when the record is removed after the active check but before the load', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $this->assignMediaGenerationScope($record, $this->user, now()->addHour());
        $record->save();

        $deleted = false;

        DB::listen(function ($query) use (&$deleted, $record): void {
            if ($deleted) {
                return;
            }

            if (str_contains($query->sql, 'image_generation_requests') && str_contains($query->sql, 'expires_at')) {
                $deleted = true;
                DB::table('image_generation_requests')->where('id', $record->getKey())->delete();
            }
        });

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('rejects an invalid project key before resolving generation context', function (): void {
        $this->withToken('invalid')->getJson('/api/v1/images/generations/igr_missing')
            ->assertUnauthorized();
    });

    it('includes price in response when price fields are set', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->price_amount_micros = 67_000;
        $record->price_currency = 'USD';
        $record->price_source = 'calculated';
        $record->result_payload = [
            'model' => 'google/nano-banana-2',
            'provider' => 'replicate',
            'prompt' => 'Test',
            'images' => [],
        ];
        $this->assignMediaGenerationScope($record, $this->user);
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.price.amount', '0.067000')
            ->assertJsonPath('data.price.currency', 'USD')
            ->assertJsonPath('data.price.source', 'calculated');
    });

    it('omits price in response when no price is set', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_payload = [
            'model' => 'google/nano-banana-2',
            'provider' => 'replicate',
            'prompt' => 'Test',
            'images' => [],
        ];
        $this->assignMediaGenerationScope($record, $this->user);
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonMissingPath('data.price');
    });

    it('includes usage, cost_usd and duration_ms when set on a terminal record', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->usage = [
            'schema_version' => 1,
            'attempts_total' => 1,
            'attempts_priced' => 1,
        ];
        $record->cost_usd = '0.06700000';
        $record->duration_ms = 4200;
        $this->assignMediaGenerationScope($record, $this->user);
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.usage.schema_version', 1)
            ->assertJsonPath('data.usage.attempts_total', 1)
            ->assertJsonPath('data.usage.attempts_priced', 1)
            ->assertJsonPath('data.cost_usd', '0.06700000')
            ->assertJsonPath('data.duration_ms', 4200);
    });

    it('omits usage, cost_usd and duration_ms when not set', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $this->assignMediaGenerationScope($record, $this->user);
        $record->save();

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonMissingPath('data.usage')
            ->assertJsonMissingPath('data.cost_usd')
            ->assertJsonMissingPath('data.duration_ms');
    });

    it('shows routed false with initial_provider when only one provider used across attempts', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Failed;
        $record->submitted_at = now();
        $record->completed_at = now();
        $this->assignMediaGenerationScope($record, $this->user);
        $record->save();

        $attempt1 = new ImageGenerationAttemptRecord;
        $attempt1->request_id = (string) $record->getKey();
        $attempt1->attempt_number = 1;
        $attempt1->provider = 'replicate';
        $attempt1->model = 'replicate/google/nano-banana-2';
        $attempt1->canonical_model = 'google/nano-banana-2';
        $attempt1->callback_token = 'token-1';
        $attempt1->status = GenerationStatus::Failed;
        $attempt1->submitted_at = now();
        $attempt1->completed_at = now();
        $attempt1->request_payload = [];
        $attempt1->effective_payload = [];
        $attempt1->save();

        $attempt2 = new ImageGenerationAttemptRecord;
        $attempt2->request_id = (string) $record->getKey();
        $attempt2->attempt_number = 2;
        $attempt2->provider = 'replicate';
        $attempt2->model = 'replicate/google/nano-banana-2';
        $attempt2->canonical_model = 'google/nano-banana-2';
        $attempt2->callback_token = 'token-2';
        $attempt2->status = GenerationStatus::Failed;
        $attempt2->submitted_at = now();
        $attempt2->completed_at = now();
        $attempt2->request_payload = [];
        $attempt2->effective_payload = [];
        $attempt2->save();

        $record->update(['current_attempt_id' => (string) $attempt2->getKey()]);

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.provider', 'replicate')
            ->assertJsonPath('data.initial_provider', 'replicate')
            ->assertJsonPath('data.routed', false);
    });

    it('shows routed true when fallback switched from openai to replicate', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->provider = 'replicate';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $this->assignMediaGenerationScope($record, $this->user);
        $record->save();

        $attempt1 = new ImageGenerationAttemptRecord;
        $attempt1->request_id = (string) $record->getKey();
        $attempt1->attempt_number = 1;
        $attempt1->provider = 'openai';
        $attempt1->model = 'openai/google/nano-banana-2';
        $attempt1->canonical_model = 'google/nano-banana-2';
        $attempt1->callback_token = 'token-1';
        $attempt1->status = GenerationStatus::Failed;
        $attempt1->submitted_at = now();
        $attempt1->completed_at = now();
        $attempt1->error_payload = ['code' => 'provider_5xx', 'message' => 'OpenAI failed'];
        $attempt1->request_payload = [];
        $attempt1->effective_payload = [];
        $attempt1->save();

        $attempt2 = new ImageGenerationAttemptRecord;
        $attempt2->request_id = (string) $record->getKey();
        $attempt2->attempt_number = 2;
        $attempt2->provider = 'replicate';
        $attempt2->model = 'replicate/google/nano-banana-2';
        $attempt2->canonical_model = 'google/nano-banana-2';
        $attempt2->callback_token = 'token-2';
        $attempt2->status = GenerationStatus::Processing;
        $attempt2->submitted_at = now();
        $attempt2->request_payload = [];
        $attempt2->effective_payload = [];
        $attempt2->save();

        $record->update(['current_attempt_id' => (string) $attempt2->getKey()]);

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.provider', 'replicate')
            ->assertJsonPath('data.initial_provider', 'openai')
            ->assertJsonPath('data.routed', true);
    });

    it('returns legacy plain status when encryption is disabled and require_encryption is omitted', function (): void {
        config()->set('envai.media.encryption_enabled', false);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_payload = [
            'model' => 'google/nano-banana-2',
            'provider' => 'replicate',
            'prompt' => 'Legacy plain prompt',
            'images' => [],
        ];
        $this->assignMediaGenerationScope($record, $this->user, now()->addHour());
        $record->save();

        $this->getJson("/api/v1/images/generations/{$record->getKey()}")
            ->assertStatus(200)
            ->assertJsonPath('data.result.prompt', 'Legacy plain prompt');
    });

    it('returns 404 when require_encryption=1 is requested and encryption is disabled', function (): void {
        config()->set('envai.media.encryption_enabled', false);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->status = GenerationStatus::Succeeded;
        $record->submitted_at = now();
        $record->completed_at = now();
        $record->result_payload = [
            'model' => 'google/nano-banana-2',
            'provider' => 'replicate',
            'prompt' => 'Plain prompt',
            'images' => [],
        ];
        $this->assignMediaGenerationScope($record, $this->user, now()->addHour());
        $record->save();

        $this->getJson("/api/v1/images/generations/{$record->getKey()}?require_encryption=1")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });

    it('returns 200 with private no-store cache header when require_encryption=1 and generation key is valid', function (): void {
        config()->set('envai.media.encryption_enabled', true);

        $keys = new InMemoryMediaKeyStore;
        app()->instance(MediaKeyStore::class, $keys);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $this->assignMediaGenerationScope($record, $this->user, now()->addHour());
        $record->save();

        $keys->put(StagedUploadService::generationKeyId((string) $record->getKey()), random_bytes(32), now()->addHour());

        $response = $this->getJson("/api/v1/images/generations/{$record->getKey()}?require_encryption=1");

        $response
            ->assertStatus(200)
            ->assertJsonPath('data.id', (string) $record->getKey());

        expect($response->headers->get('Cache-Control'))
            ->toContain('private')
            ->toContain('no-store');
    });

    it('returns 404 when require_encryption=1 and generation key is missing on encrypted runtime', function (): void {
        config()->set('envai.media.encryption_enabled', true);
        app()->instance(MediaKeyStore::class, new InMemoryMediaKeyStore);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $this->assignMediaGenerationScope($record, $this->user, now()->addHour());
        $record->save();

        $this->getJson("/api/v1/images/generations/{$record->getKey()}?require_encryption=1")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'not_found');
    });
});
