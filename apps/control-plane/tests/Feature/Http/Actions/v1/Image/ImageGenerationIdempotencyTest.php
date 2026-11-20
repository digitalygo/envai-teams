<?php

declare(strict_types=1);

use App\Actions\v1\Image\Generate;
use App\Exceptions\MediaPipelineException;
use App\Http\Requests\v1\Image\GenerateRequest;
use App\Http\Resources\v1\Image\ImageGenerationAcceptedResource;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ApiKey;
use App\Models\Company;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaBillingAggregate;
use App\Models\MediaStorageObject;
use App\Models\Project;
use App\Models\User;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\Billing\FallbackBillingPolicy;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\ImageGenerationIdempotency;
use App\Services\Media\StagedUploadService;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Database\Events\QueryExecuted;
use Illuminate\Http\Request;
use Illuminate\Http\UploadedFile;
use Illuminate\Routing\Redirector;
use Illuminate\Support\Facades\Bus;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Redis;
use Illuminate\Support\Facades\Storage;
use Symfony\Component\HttpKernel\Exception\ConflictHttpException;
use Tests\Support\ImageGenerationIdempotencyAdmissionWorker;
use Tests\Support\InMemoryMediaKeyStore;
use Tests\Support\InteractsWithMediaTenancy;

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    Storage::fake('local');
    Http::fake();
    Bus::fake();
    config([
        'envai.media.encryption_enabled' => true,
        'envai.media.storage_prefix' => 'media/v1/local',
        'filesystems.default' => 'local',
        'services.black_forest_labs.api_key' => 'testing-bfl-key',
        'services.black_forest_labs.webhook_secret' => 'testing-bfl-webhook-secret',
    ]);

    $this->keys = new InMemoryMediaKeyStore;
    app()->instance(MediaKeyStore::class, $this->keys);

    $this->user = User::factory()->create();
    $this->prepareMediaProject($this->user);
});

function imageIdempotencyPayload(array $overrides = []): array
{
    return array_replace([
        'model' => 'flux/flux-2-max',
        'providers' => ['black-forest-labs'],
        'prompt' => 'A cobalt glass sculpture',
        'webhook_url' => 'https://example.com/image-complete',
        'model_settings' => [
            'safety_tolerance' => 2,
            'seed' => 42,
        ],
    ], $overrides);
}

function imageIdempotencyRequestCount(string $projectId): int
{
    return ImageGenerationRequestRecord::query()->where('project_id', $projectId)->count();
}

function imageIdempotencyAttemptCount(string $projectId): int
{
    return ImageGenerationAttemptRecord::query()
        ->whereIn('request_id', ImageGenerationRequestRecord::query()->select('id')->where('project_id', $projectId))
        ->count();
}

function imageIdempotencySessionLockReleased(string $projectId, string $keyHash): bool
{
    return (int) DB::selectOne(
        'SELECT CASE WHEN pg_advisory_unlock(hashtext(?), hashtext(?)) THEN 1 ELSE 0 END AS released',
        ['image-generation-idempotency', $projectId.':'.$keyHash],
    )->released === 0;
}

it('validates an optional idempotency key as a non-empty bounded header', function (): void {
    $this->withHeaders(['Idempotency-Key' => ''])
        ->postJson('/api/v1/images/generations', imageIdempotencyPayload())
        ->assertUnprocessable()
        ->assertJsonPath('error.details.Idempotency-Key.0', 'The Idempotency-Key header must be a non-empty string of at most 255 bytes.');

    $this->withHeaders(['Idempotency-Key' => str_repeat('k', 256)])
        ->postJson('/api/v1/images/generations', imageIdempotencyPayload())
        ->assertUnprocessable();

    $maximumKey = str_repeat('k', 255);
    $this->withHeaders(['Idempotency-Key' => $maximumKey])
        ->postJson('/api/v1/images/generations', imageIdempotencyPayload())
        ->assertStatus(202);

    expect(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and(ImageGenerationRequestRecord::query()->where('project_id', $this->mediaProject->getKey())->value('idempotency_key_hash'))->toBe(hash('sha256', $maximumKey));
    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 1);
});

it('replays a matching request across active project keys without creating work or rebinding attribution', function (): void {
    $key = 'render-2026-10-20-01';
    $payload = imageIdempotencyPayload();

    $first = $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->where('project_id', $this->mediaProject->getKey())->firstOrFail();
    $originalApiKeyId = (string) $record->api_key_id;
    $expectedHash = hash('sha256', $key);

    $retryKey = $this->useMediaProjectKey($this->mediaProject, $this->user);
    $reorderedPayload = $payload;
    $reorderedPayload['model_settings'] = [
        'seed' => 42,
        'safety_tolerance' => 2,
    ];

    $replay = $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $reorderedPayload)
        ->assertStatus(202)
        ->assertJsonPath('data.id', $first->json('data.id'))
        ->assertJsonMissingPath('data.idempotency_key_hash');

    $directReplay = app(Generate::class)->handle(
        new ImageGenerationRequestData(
            model: $reorderedPayload['model'],
            prompt: $reorderedPayload['prompt'],
            webhookUrl: $reorderedPayload['webhook_url'],
            modelSettings: $reorderedPayload['model_settings'],
            providers: $reorderedPayload['providers'],
        ),
        $reorderedPayload,
        ProjectContext::forJob((string) $this->mediaProject->getKey(), (string) $retryKey->getKey(), null),
        $expectedHash,
    );
    $record->refresh();
    $rawPayload = DB::table('image_generation_requests')->where('id', $record->getKey())->value('request_payload');

    expect($directReplay->getKey())->toBe($record->getKey())
        ->and($record->idempotency_key_hash)->toBe($expectedHash)
        ->and($record->api_key_id)->toBe($originalApiKeyId)
        ->and($record->price_breakdown[FallbackBillingPolicy::POLICY_KEY])->toBe(FallbackBillingPolicy::initialPin())
        ->and($record->expires_at->timestamp)->toBe($record->created_at->copy()->addHours(2)->timestamp)
        ->and($record->toArray())->not->toHaveKey('idempotency_key_hash')
        ->and($rawPayload)->not->toContain($payload['prompt'])
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and((int) MediaBillingAggregate::query()->where('project_id', $this->mediaProject->getKey())->sum('unknown_observations'))->toBe(1);

    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 1);
    expect($replay->json('data.id'))->toBe($record->getKey())
        ->and($replay->json('data.expires_at'))->toBe($first->json('data.expires_at'));
    $first->assertJsonMissingPath('data.billing.customer_charge')->assertJsonMissingPath('data.price_breakdown');
    $replay->assertJsonMissingPath('data.billing.customer_charge')->assertJsonMissingPath('data.price_breakdown');
});

it('preserves array order and scalar types when comparing canonical requests', function (): void {
    $key = 'ordered-values-01';
    $payload = imageIdempotencyPayload([
        'providers' => ['black-forest-labs', 'replicate'],
    ]);

    $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202);

    $reordered = $payload;
    $reordered['providers'] = ['replicate', 'black-forest-labs'];
    $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $reordered)
        ->assertStatus(409);

    $differentType = $payload;
    $differentType['model_settings']['seed'] = '42';
    $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $differentType)
        ->assertStatus(409);

    expect(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(1);
    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 1);
});

it('returns a non-disclosing conflict when a key is reused with a different payload', function (): void {
    $key = 'render-conflict-01';
    $payload = imageIdempotencyPayload();

    $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202);

    $differentPayload = $payload;
    $differentPayload['prompt'] = 'Different private prompt';

    $response = $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $differentPayload)
        ->assertStatus(409)
        ->assertJsonPath('error.type', 'conflict');

    expect($response->getContent())->not->toContain($payload['prompt'])
        ->and($response->getContent())->not->toContain($differentPayload['prompt'])
        ->and(imageIdempotencySessionLockReleased((string) $this->mediaProject->getKey(), hash('sha256', $key)))->toBeTrue()
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and((int) MediaBillingAggregate::query()->where('project_id', $this->mediaProject->getKey())->sum('unknown_observations'))->toBe(1);

    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 1);
});

it('handles a concurrent unique-index loser as a conflict and removes its generation key', function (): void {
    $connectionName = 'pgsql_image_idempotency_unique';
    config()->set('database.connections.'.$connectionName, config('database.connections.pgsql'));
    DB::purge($connectionName);

    $previousConnection = DB::getDefaultConnection();
    DB::setDefaultConnection($connectionName);

    try {
        $company = Company::factory()->create(['created_by_user_id' => null]);
        $project = Project::factory()->create(['company_id' => $company->getKey()]);
        $apiKey = ApiKey::factory()->for($project)->create();
        $projectId = (string) $project->getKey();
        $companyId = (string) $company->getKey();
    } finally {
        DB::setDefaultConnection($previousConnection);
    }

    $key = 'unique-index-loser-01';
    $payload = imageIdempotencyPayload();
    $keyHash = hash('sha256', $key);
    $connection = DB::connection($connectionName);
    $competingId = (new ImageGenerationRequestRecord)->newUniqueId();
    $injected = false;

    ImageGenerationRequestRecord::creating(function (ImageGenerationRequestRecord $record) use ($connection, $projectId, $apiKey, $keyHash, $competingId, &$injected): void {
        if ($injected || $record->idempotency_key_hash !== $keyHash) {
            return;
        }

        $injected = true;
        $createdAt = now()->startOfSecond();
        $connection->table('image_generation_requests')->insert([
            'id' => $competingId,
            'project_id' => $projectId,
            'api_key_id' => (string) $apiKey->getKey(),
            'idempotency_key_hash' => $keyHash,
            'created_at' => $createdAt,
            'updated_at' => $createdAt,
            'expires_at' => $createdAt->copy()->addHours(2),
        ]);
    });

    $conflict = null;
    $sessionLockReleased = false;
    $context = ProjectContext::forJob($projectId, (string) $apiKey->getKey(), null);
    app()->instance(ProjectContext::class, $context);
    $httpRequest = Request::create(
        '/api/v1/images/generations',
        'POST',
        [],
        [],
        [],
        [
            'HTTP_ACCEPT' => 'application/json',
            'HTTP_IDEMPOTENCY_KEY' => $key,
            'CONTENT_TYPE' => 'application/json',
        ],
        json_encode($payload, JSON_THROW_ON_ERROR),
    );
    $formRequest = GenerateRequest::createFrom($httpRequest);
    $formRequest->setContainer(app())->setRedirector(app(Redirector::class));
    $formRequest->validateResolved();

    try {
        app(Generate::class)->asController($formRequest);
    } catch (ConflictHttpException $exception) {
        $conflict = $exception;
    } finally {
        ImageGenerationRequestRecord::flushEventListeners();
        $sessionLockReleased = imageIdempotencySessionLockReleased($projectId, $keyHash);
        $connection->table('image_generation_requests')->where('id', $competingId)->delete();
        $connection->table('api_keys')->where('id', $apiKey->getKey())->delete();
        $connection->table('projects')->where('id', $projectId)->delete();
        $connection->table('companies')->where('id', $companyId)->delete();
    }

    expect($injected)->toBeTrue()
        ->and($conflict)->toBeInstanceOf(ConflictHttpException::class)
        ->and($conflict->getStatusCode())->toBe(409)
        ->and($sessionLockReleased)->toBeTrue()
        ->and(collect($this->keys->keyIds())->filter(fn (string $id): bool => str_starts_with($id, 'generation:'))->all())->toBe([]);
    Bus::assertNothingDispatched();
});

it('releases the session lock when a staged upload fails admission validation', function (): void {
    $uploadResponse = $this->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('missing-journal.png', 50, 50),
    ])->assertStatus(201);
    $uploadId = (string) $uploadResponse->json('data.id');
    MediaStorageObject::query()
        ->where('object_kind', 'staged_upload')
        ->where('scope_id', $uploadId)
        ->delete();

    $key = 'validation-lock-release-01';
    $payload = [
        'model' => 'prunaai/p-image-edit',
        'prompt' => 'Edit the staged source',
        'webhook_url' => 'https://example.com/image-complete',
        'input_images' => [
            ['type' => 'upload_id', 'payload' => $uploadId],
        ],
    ];

    $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertUnprocessable()
        ->assertJsonPath('error.type', 'validation_error');

    expect(imageIdempotencySessionLockReleased((string) $this->mediaProject->getKey(), hash('sha256', $key)))->toBeTrue()
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(0)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(0);

    Bus::assertNothingDispatched();
});

it('replays a bound upload before validating its now-bound state or reading it again', function (): void {
    $uploadResponse = $this->postJson('/api/v1/images/uploads', [
        'file' => UploadedFile::fake()->image('idempotent-input.png', 50, 50),
    ])->assertStatus(201);
    $uploadId = (string) $uploadResponse->json('data.id');
    $key = 'bound-upload-01';
    $payload = [
        'model' => 'prunaai/p-image-edit',
        'prompt' => 'Edit the staged source',
        'webhook_url' => 'https://example.com/image-complete',
        'input_images' => [
            ['type' => 'upload_id', 'payload' => $uploadId],
        ],
    ];

    $first = $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202);

    $recordId = (string) $first->json('data.id');
    $upload = ImageUploadRecord::query()->findOrFail($uploadId);
    expect($upload->request_id)->toBe($recordId);

    $replay = $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202)
        ->assertJsonPath('data.id', $recordId);

    expect($upload->refresh()->request_id)->toBe($recordId)
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and(collect($this->keys->keyIds())->filter(fn (string $id): bool => str_starts_with($id, 'generation:'))->values()->all())
        ->toBe(['generation:'.$recordId]);

    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 1);
    expect($replay->json('data.id'))->toBe($recordId);
});

it('builds singular companion inputs before the disabled model is rejected', function (): void {
    $payload = [
        'model' => 'flux/flux-tools/erase-v1',
        'prompt' => 'Mask this image',
        'webhook_url' => 'https://example.com/image-complete',
        'input_image' => ['type' => 'base64', 'payload' => validPngBase64()],
        'mask_image' => ['type' => 'base64', 'payload' => validPngBase64()],
        'objects_image' => ['type' => 'base64', 'payload' => validPngBase64()],
    ];

    $this->postJson('/api/v1/images/generations', $payload)->assertUnprocessable();

    expect(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(0);
    Bus::assertNothingDispatched();
});

it('keeps absent-header requests as separate new operations', function (): void {
    $payload = imageIdempotencyPayload();

    $first = $this->postJson('/api/v1/images/generations', $payload)->assertStatus(202);
    $second = $this->postJson('/api/v1/images/generations', $payload)->assertStatus(202);

    expect($second->json('data.id'))->not->toBe($first->json('data.id'))
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(2)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(2)
        ->and(ImageGenerationRequestRecord::query()->where('project_id', $this->mediaProject->getKey())->whereNull('idempotency_key_hash')->count())->toBe(2)
        ->and((int) MediaBillingAggregate::query()->where('project_id', $this->mediaProject->getKey())->sum('unknown_observations'))->toBe(2);

    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 2);
});

it('scopes an identical header independently to each project', function (): void {
    $key = 'same-header-cross-project';
    $payload = imageIdempotencyPayload();

    $first = $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202);

    $foreignProject = Project::factory()->create();
    $foreignApiKey = $this->useMediaProjectKey($foreignProject);
    $second = $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202);

    expect($second->json('data.id'))->not->toBe($first->json('data.id'))
        ->and(ImageGenerationRequestRecord::query()->where('project_id', $this->mediaProject->getKey())->value('idempotency_key_hash'))->toBe(hash('sha256', $key))
        ->and(ImageGenerationRequestRecord::query()->where('project_id', $foreignProject->getKey())->value('idempotency_key_hash'))->toBe(hash('sha256', $key))
        ->and(ImageGenerationRequestRecord::query()->where('project_id', $foreignProject->getKey())->value('api_key_id'))->toBe($foreignApiKey->getKey())
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and(imageIdempotencyRequestCount((string) $foreignProject->getKey()))->toBe(1);

    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 2);
});

it('refuses to replay an expired graph before attempting key access or payload decryption', function (): void {
    $key = 'expired-generation-01';
    $payload = imageIdempotencyPayload();
    $recordId = (new ImageGenerationRequestRecord)->newUniqueId();
    $expiresAt = now()->subHour()->startOfSecond();
    $createdAt = $expiresAt->copy()->subHours(2);
    $this->keys->put(StagedUploadService::generationKeyId($recordId), random_bytes(32), $expiresAt);

    $record = new ImageGenerationRequestRecord;
    $record->id = $recordId;
    $record->project_id = (string) $this->mediaProject->getKey();
    $record->api_key_id = (string) $this->mediaApiKey->getKey();
    $record->model = $payload['model'];
    $record->provider = 'black-forest-labs';
    $record->provider_driver = 'provider-driver';
    $record->model_driver = 'model-driver';
    $record->webhook_url = $payload['webhook_url'];
    $record->callback_token = '';
    $record->request_payload = $payload;
    $record->effective_payload = [];
    $record->status = 'accepted';
    $record->idempotency_key_hash = hash('sha256', $key);
    $record->created_at = $createdAt;
    $record->expires_at = $expiresAt;
    $record->save();

    $store = new class extends InMemoryMediaKeyStore
    {
        public int $reads = 0;

        public function get(string $keyId): string
        {
            $this->reads++;

            return parent::get($keyId);
        }
    };
    app()->instance(MediaKeyStore::class, $store);

    $conflict = null;
    try {
        app(ImageGenerationIdempotency::class)->replay(
            (string) $this->mediaProject->getKey(),
            hash('sha256', $key),
            $payload,
        );
    } catch (ConflictHttpException $exception) {
        $conflict = $exception;
    }

    expect($conflict)->toBeInstanceOf(ConflictHttpException::class)
        ->and($conflict->getStatusCode())->toBe(409)
        ->and($store->reads)->toBe(0)
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(1);
    Bus::assertNothingDispatched();
});

it('fails closed when an active generation has lost its decryption key', function (): void {
    $key = 'lost-key-generation-01';
    $payload = imageIdempotencyPayload();

    $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202);

    $record = ImageGenerationRequestRecord::query()->where('project_id', $this->mediaProject->getKey())->firstOrFail();
    $this->keys->delete(StagedUploadService::generationKeyId((string) $record->getKey()));

    $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(409)
        ->assertJsonPath('error.type', 'conflict');

    expect(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(1);
    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 1);
});

it('forgets the idempotency key when the expired generation graph is purged', function (): void {
    $key = 'purged-generation-01';
    $payload = imageIdempotencyPayload();
    $recordId = (new ImageGenerationRequestRecord)->newUniqueId();
    $expiresAt = now()->subHour()->startOfSecond();
    $createdAt = $expiresAt->copy()->subHours(2);
    $this->keys->put(StagedUploadService::generationKeyId($recordId), random_bytes(32), $expiresAt);

    $record = new ImageGenerationRequestRecord;
    $record->id = $recordId;
    $record->project_id = (string) $this->mediaProject->getKey();
    $record->api_key_id = (string) $this->mediaApiKey->getKey();
    $record->model = $payload['model'];
    $record->provider = 'black-forest-labs';
    $record->provider_driver = 'provider-driver';
    $record->model_driver = 'model-driver';
    $record->webhook_url = $payload['webhook_url'];
    $record->callback_token = '';
    $record->request_payload = $payload;
    $record->effective_payload = [];
    $record->status = 'accepted';
    $record->idempotency_key_hash = hash('sha256', $key);
    $record->created_at = $createdAt;
    $record->expires_at = $expiresAt;
    $record->save();

    DB::table('image_generation_attempts')->insert([
        'id' => (new ImageGenerationAttemptRecord)->newUniqueId(),
        'request_id' => $recordId,
        'attempt_number' => 1,
        'status' => 'accepted',
        'created_at' => $createdAt,
        'updated_at' => $createdAt,
    ]);

    expect(app(GenerationPurgeService::class)->purgeExpiredRequests())->toBe(1)
        ->and(ImageGenerationRequestRecord::query()->find($recordId))->toBeNull()
        ->and(ImageGenerationAttemptRecord::query()->where('request_id', $recordId)->exists())->toBeFalse()
        ->and($this->keys->has(StagedUploadService::generationKeyId($recordId)))->toBeFalse();

    $new = $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202);

    expect($new->json('data.id'))->not->toBe($recordId)
        ->and(ImageGenerationRequestRecord::query()->where('project_id', $this->mediaProject->getKey())->value('idempotency_key_hash'))->toBe(hash('sha256', $key))
        ->and((int) MediaBillingAggregate::query()->where('project_id', $this->mediaProject->getKey())->sum('unknown_observations'))->toBe(1);

    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 1);
});

it('replays through another active project key without reviving the revoked origin key or starting paid work', function (): void {
    $key = 'revoked-origin-key-01';
    $payload = imageIdempotencyPayload();
    $originKeyId = (string) $this->mediaApiKey->getKey();

    $first = $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202);
    $recordId = (string) $first->json('data.id');

    ApiKey::query()->whereKey($originKeyId)->update(['revoked_at' => now()]);
    $retryKey = $this->useMediaProjectKey($this->mediaProject, $this->user);
    $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202)
        ->assertJsonPath('data.id', $recordId);

    $this->useMediaToken($this->mediaToken);
    $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertUnauthorized();

    expect(ImageGenerationRequestRecord::query()->whereKey($recordId)->value('api_key_id'))->toBe($originKeyId)
        ->and($retryKey->revoked_at)->toBeNull()
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(1);

    Bus::assertDispatchedTimes(SubmitSynchronousImageGeneration::class, 1);
});

it('serializes two independent admissions with equivalent project contexts and a real SQL barrier', function (): void {
    $connectionName = 'pgsql_image_idempotency_race';
    config()->set('database.connections.'.$connectionName, config('database.connections.pgsql'));
    DB::purge($connectionName);

    $previousConnection = DB::getDefaultConnection();
    DB::setDefaultConnection($connectionName);

    try {
        $company = Company::factory()->create(['created_by_user_id' => null]);
        $project = Project::factory()->create(['company_id' => $company->getKey()]);
        $firstApiKey = ApiKey::factory()->for($project)->create();
        $secondApiKey = ApiKey::factory()->for($project)->create();
        $projectId = (string) $project->getKey();
        $companyId = (string) $company->getKey();
    } finally {
        DB::setDefaultConnection($previousConnection);
    }

    $connection = DB::connection($connectionName);
    $barrier = [2147000001, 2147000002];
    $keyPrefix = 'envai:test:image-idempotency:'.bin2hex(random_bytes(8)).':';
    $keyIdempotency = 'two-process-admission-01';
    $workers = [];
    $barrierLocked = false;
    $connection->selectOne('SELECT pg_advisory_lock(?, ?)', $barrier);
    $barrierLocked = true;

    try {
        $common = [
            'barrier' => $barrier,
            'idempotency_key' => $keyIdempotency,
            'media_key_prefix' => $keyPrefix,
            'project_id' => $projectId,
            'request' => imageIdempotencyPayload(),
        ];
        $workers[] = ImageGenerationIdempotencyAdmissionWorker::start($common + ['api_key_id' => (string) $firstApiKey->getKey()]);
        $workers[] = ImageGenerationIdempotencyAdmissionWorker::start($common + ['api_key_id' => (string) $secondApiKey->getKey()]);

        ImageGenerationIdempotencyAdmissionWorker::waitAtSqlBarrier($workers);
        $connection->selectOne('SELECT pg_advisory_unlock(?, ?)', $barrier);
        $barrierLocked = false;

        foreach ($workers as $worker) {
            $worker->wait();
        }

        $results = array_map(static fn (ImageGenerationIdempotencyAdmissionWorker $worker): ?array => $worker->result(), $workers);
        expect(array_map(static fn (ImageGenerationIdempotencyAdmissionWorker $worker): ?int => $worker->exitCode(), $workers))
            ->toBe([0, 0]);
        expect(array_filter($results, static fn (?array $result): bool => ! is_array($result) || isset($result['exception'])))->toBe([])
            ->and($results[0]['id'])->toBe($results[1]['id'])
            ->and(array_sum(array_column($results, 'jobs')))->toBe(1)
            ->and(array_column($results, 'session_lock_released'))->toBe([true, true]);

        $record = ImageGenerationRequestRecord::query()->where('project_id', $projectId)->firstOrFail();
        $aggregate = MediaBillingAggregate::query()->where('project_id', $projectId)->firstOrFail();
        $redis = Redis::connection('media_keyring');
        $generationKeys = $redis->keys($keyPrefix.'generation:*');

        expect($record->api_key_id)->toBeIn([(string) $firstApiKey->getKey(), (string) $secondApiKey->getKey()])
            ->and($record->idempotency_key_hash)->toBe(hash('sha256', $keyIdempotency))
            ->and(imageIdempotencyRequestCount($projectId))->toBe(1)
            ->and(imageIdempotencyAttemptCount($projectId))->toBe(1)
            ->and($aggregate->api_key_id)->toBe($record->api_key_id)
            ->and($aggregate->unknown_observations)->toBe(1)
            ->and($generationKeys)->toBe([$keyPrefix.StagedUploadService::generationKeyId((string) $record->getKey())]);
    } finally {
        if ($barrierLocked) {
            $connection->selectOne('SELECT pg_advisory_unlock(?, ?)', $barrier);
        }

        foreach ($workers as $worker) {
            $worker->cleanup();
        }

        foreach (Redis::connection('media_keyring')->keys($keyPrefix.'*') as $key) {
            Redis::connection('media_keyring')->del($key);
        }

        $aggregateIds = $connection->table('media_billing_aggregates')
            ->where('project_id', $projectId)
            ->pluck('id')
            ->all();
        $requestIds = $connection->table('image_generation_requests')
            ->where('project_id', $projectId)
            ->pluck('id')
            ->all();

        $connection->table('media_billing_aggregates')->whereIn('id', $aggregateIds)->delete();
        $connection->table('image_generation_requests')->whereIn('id', $requestIds)->delete();
        $connection->table('api_keys')->whereIn('id', [$firstApiKey->getKey(), $secondApiKey->getKey()])->delete();
        $connection->table('projects')->where('id', $projectId)->delete();
        $connection->table('companies')->where('id', $companyId)->delete();
    }
});

it('replays the concurrent winner discovered inside the admission transaction without new work or usage', function (): void {
    $key = 'in-transaction-winner-01';
    $payload = imageIdempotencyPayload();
    $keyHash = hash('sha256', $key);
    $competingId = (new ImageGenerationRequestRecord)->newUniqueId();
    $expiresAt = now()->startOfSecond()->addHours(2);
    $this->keys->put(StagedUploadService::generationKeyId($competingId), random_bytes(32), $expiresAt);
    $injected = false;

    DB::listen(function (QueryExecuted $query) use (&$injected, $keyHash, $competingId, $payload, $expiresAt): void {
        if ($injected || ! str_contains($query->sql, 'pg_advisory_xact_lock')) {
            return;
        }

        $injected = true;
        $competitor = new ImageGenerationRequestRecord;
        $competitor->id = $competingId;
        $competitor->project_id = (string) $this->mediaProject->getKey();
        $competitor->api_key_id = (string) $this->mediaApiKey->getKey();
        $competitor->model = $payload['model'];
        $competitor->provider = 'black-forest-labs';
        $competitor->provider_driver = 'provider-driver';
        $competitor->model_driver = 'model-driver';
        $competitor->webhook_url = $payload['webhook_url'];
        $competitor->callback_token = '';
        $competitor->request_payload = $payload;
        $competitor->effective_payload = [];
        $competitor->status = 'accepted';
        $competitor->idempotency_key_hash = $keyHash;
        $competitor->created_at = $expiresAt->copy()->subHours(2);
        $competitor->expires_at = $expiresAt;
        $competitor->save();
    });

    $this->withHeaders(['Idempotency-Key' => $key])
        ->postJson('/api/v1/images/generations', $payload)
        ->assertStatus(202)
        ->assertJsonPath('data.id', $competingId);

    expect($injected)->toBeTrue()
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(1)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(0)
        ->and((int) MediaBillingAggregate::query()->where('project_id', $this->mediaProject->getKey())->sum('unknown_observations'))->toBe(0)
        ->and(collect($this->keys->keyIds())->filter(fn (string $id): bool => str_starts_with($id, 'generation:'))->values()->all())->toBe(['generation:'.$competingId])
        ->and(imageIdempotencySessionLockReleased((string) $this->mediaProject->getKey(), $keyHash))->toBeTrue();

    Bus::assertNothingDispatched();
});

it('replays the committed winner after losing the unique-index insert race', function (): void {
    $connectionName = 'pgsql_image_idempotency_loser_replay';
    config()->set('database.connections.'.$connectionName, config('database.connections.pgsql'));
    DB::purge($connectionName);

    $previousConnection = DB::getDefaultConnection();
    DB::setDefaultConnection($connectionName);

    try {
        $company = Company::factory()->create(['created_by_user_id' => null]);
        $project = Project::factory()->create(['company_id' => $company->getKey()]);
        $apiKey = ApiKey::factory()->for($project)->create();
        $projectId = (string) $project->getKey();
        $companyId = (string) $company->getKey();
    } finally {
        DB::setDefaultConnection($previousConnection);
    }

    $key = 'unique-index-loser-replay-01';
    $payload = imageIdempotencyPayload();
    $keyHash = hash('sha256', $key);
    $connection = DB::connection($connectionName);
    $competingId = (new ImageGenerationRequestRecord)->newUniqueId();
    $expiresAt = now()->startOfSecond()->addHours(2);
    $this->keys->put(StagedUploadService::generationKeyId($competingId), random_bytes(32), $expiresAt);
    $injected = false;

    ImageGenerationRequestRecord::creating(function (ImageGenerationRequestRecord $record) use ($connectionName, $projectId, $apiKey, $keyHash, $competingId, $payload, $expiresAt, &$injected): void {
        if ($injected || $record->idempotency_key_hash !== $keyHash) {
            return;
        }

        $injected = true;
        $competitor = new ImageGenerationRequestRecord;
        $competitor->setConnection($connectionName);
        $competitor->id = $competingId;
        $competitor->project_id = $projectId;
        $competitor->api_key_id = (string) $apiKey->getKey();
        $competitor->model = $payload['model'];
        $competitor->provider = 'black-forest-labs';
        $competitor->provider_driver = 'provider-driver';
        $competitor->model_driver = 'model-driver';
        $competitor->webhook_url = $payload['webhook_url'];
        $competitor->callback_token = '';
        $competitor->request_payload = $payload;
        $competitor->effective_payload = [];
        $competitor->status = 'accepted';
        $competitor->idempotency_key_hash = $keyHash;
        $competitor->created_at = $expiresAt->copy()->subHours(2);
        $competitor->expires_at = $expiresAt;
        $competitor->save();
    });

    $context = ProjectContext::forJob($projectId, (string) $apiKey->getKey(), null);
    app()->instance(ProjectContext::class, $context);
    $httpRequest = Request::create(
        '/api/v1/images/generations',
        'POST',
        [],
        [],
        [],
        [
            'HTTP_ACCEPT' => 'application/json',
            'HTTP_IDEMPOTENCY_KEY' => $key,
            'CONTENT_TYPE' => 'application/json',
        ],
        json_encode($payload, JSON_THROW_ON_ERROR),
    );
    $formRequest = GenerateRequest::createFrom($httpRequest);
    $formRequest->setContainer(app())->setRedirector(app(Redirector::class));
    $formRequest->validateResolved();

    $accepted = null;
    $winner = null;
    $winnerAttemptCount = 0;
    try {
        $accepted = app(Generate::class)->asController($formRequest);
        $winner = $connection->table('image_generation_requests')->where('id', $competingId)->first(['idempotency_key_hash', 'price_breakdown']);
        $winnerAttemptCount = ImageGenerationAttemptRecord::query()->where('request_id', $competingId)->count();
    } finally {
        ImageGenerationRequestRecord::flushEventListeners();
        $sessionLockReleased = imageIdempotencySessionLockReleased($projectId, $keyHash);
        $connection->table('image_generation_requests')->where('id', $competingId)->delete();
        $connection->table('api_keys')->where('id', $apiKey->getKey())->delete();
        $connection->table('projects')->where('id', $projectId)->delete();
        $connection->table('companies')->where('id', $companyId)->delete();
    }

    expect($injected)->toBeTrue()
        ->and($accepted)->toBeInstanceOf(ImageGenerationAcceptedResource::class)
        ->and((string) $accepted->resource->getKey())->toBe($competingId)
        ->and($winner->idempotency_key_hash)->toBe($keyHash)
        ->and($winner->price_breakdown)->toBeNull()
        ->and($winnerAttemptCount)->toBe(0)
        ->and((int) MediaBillingAggregate::query()->where('project_id', $projectId)->sum('unknown_observations'))->toBe(0)
        ->and(collect($this->keys->keyIds())->filter(fn (string $id): bool => str_starts_with($id, 'generation:'))->values()->all())->toBe(['generation:'.$competingId])
        ->and($sessionLockReleased)->toBeTrue();

    Bus::assertNothingDispatched();
});

it('conflicts when the unique-index loser rolls back with its competitor and no winner remains', function (): void {
    $key = 'unique-index-loser-rollback-01';
    $payload = imageIdempotencyPayload();
    $keyHash = hash('sha256', $key);
    $competingId = (new ImageGenerationRequestRecord)->newUniqueId();
    $injected = false;

    ImageGenerationRequestRecord::creating(function (ImageGenerationRequestRecord $record) use ($keyHash, $competingId, &$injected): void {
        if ($injected || $record->idempotency_key_hash !== $keyHash) {
            return;
        }

        $injected = true;
        DB::table('image_generation_requests')->insert([
            'id' => $competingId,
            'project_id' => (string) $this->mediaProject->getKey(),
            'api_key_id' => (string) $this->mediaApiKey->getKey(),
            'idempotency_key_hash' => $keyHash,
            'created_at' => now()->startOfSecond(),
            'updated_at' => now()->startOfSecond(),
            'expires_at' => now()->startOfSecond()->addHours(2),
        ]);
    });

    $conflict = null;
    $context = $this->mediaProjectContext();
    app()->instance(ProjectContext::class, $context);
    $httpRequest = Request::create(
        '/api/v1/images/generations',
        'POST',
        [],
        [],
        [],
        [
            'HTTP_ACCEPT' => 'application/json',
            'HTTP_IDEMPOTENCY_KEY' => $key,
            'CONTENT_TYPE' => 'application/json',
        ],
        json_encode($payload, JSON_THROW_ON_ERROR),
    );
    $formRequest = GenerateRequest::createFrom($httpRequest);
    $formRequest->setContainer(app())->setRedirector(app(Redirector::class));
    $formRequest->validateResolved();

    try {
        app(Generate::class)->asController($formRequest);
    } catch (ConflictHttpException $exception) {
        $conflict = $exception;
    } finally {
        ImageGenerationRequestRecord::flushEventListeners();
        $sessionLockReleased = imageIdempotencySessionLockReleased((string) $this->mediaProject->getKey(), $keyHash);
    }

    expect($injected)->toBeTrue()
        ->and($conflict)->toBeInstanceOf(ConflictHttpException::class)
        ->and($conflict->getStatusCode())->toBe(409)
        ->and($conflict->getMessage())->toBe('The idempotency key cannot be replayed.')
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(0)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(0)
        ->and((int) MediaBillingAggregate::query()->where('project_id', $this->mediaProject->getKey())->sum('unknown_observations'))->toBe(0)
        ->and(collect($this->keys->keyIds())->filter(fn (string $id): bool => str_starts_with($id, 'generation:'))->values()->all())->toBe([])
        ->and($sessionLockReleased)->toBeTrue();

    Bus::assertNothingDispatched();
});

it('wraps unexpected database failures in a media pipeline failure without usage or work', function (): void {
    $payload = imageIdempotencyPayload();
    $injected = false;

    ImageGenerationRequestRecord::creating(function (ImageGenerationRequestRecord $record) use (&$injected): void {
        if ($injected) {
            return;
        }

        $injected = true;
        DB::table('image_generation_requests')->insert([
            'id' => $record->getKey(),
            'project_id' => (string) $record->project_id,
            'api_key_id' => (string) $record->api_key_id,
            'created_at' => now()->startOfSecond(),
            'updated_at' => now()->startOfSecond(),
            'expires_at' => now()->startOfSecond()->addHours(2),
        ]);
    });

    $failure = null;
    $context = $this->mediaProjectContext();
    app()->instance(ProjectContext::class, $context);
    $httpRequest = Request::create(
        '/api/v1/images/generations',
        'POST',
        [],
        [],
        [],
        [
            'HTTP_ACCEPT' => 'application/json',
            'CONTENT_TYPE' => 'application/json',
        ],
        json_encode($payload, JSON_THROW_ON_ERROR),
    );
    $formRequest = GenerateRequest::createFrom($httpRequest);
    $formRequest->setContainer(app())->setRedirector(app(Redirector::class));
    $formRequest->validateResolved();

    try {
        app(Generate::class)->asController($formRequest);
    } catch (MediaPipelineException $exception) {
        $failure = $exception;
    } finally {
        ImageGenerationRequestRecord::flushEventListeners();
    }

    expect($injected)->toBeTrue()
        ->and($failure)->toBeInstanceOf(MediaPipelineException::class)
        ->and($failure->getMessage())->toBe('The media generation pipeline failed.')
        ->and(imageIdempotencyRequestCount((string) $this->mediaProject->getKey()))->toBe(0)
        ->and(imageIdempotencyAttemptCount((string) $this->mediaProject->getKey()))->toBe(0)
        ->and((int) MediaBillingAggregate::query()->where('project_id', $this->mediaProject->getKey())->sum('unknown_observations'))->toBe(0)
        ->and(collect($this->keys->keyIds())->filter(fn (string $id): bool => str_starts_with($id, 'generation:'))->values()->all())->toBe([]);

    Bus::assertNothingDispatched();
});
