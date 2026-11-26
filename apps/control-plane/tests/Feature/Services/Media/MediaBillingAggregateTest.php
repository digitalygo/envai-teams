<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaBillingAggregate;
use App\Models\User;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Media\Contracts\MediaKeyStore;
use App\Services\Media\GenerationPurgeService;
use App\Services\Media\MediaBillingAggregateService;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;
use Tests\Support\ConcurrentDatabaseWorker;
use Tests\Support\InMemoryMediaKeyStore;
use Tests\Support\InteractsWithMediaTenancy;

uses(RefreshDatabase::class, InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    config()->set('envai.media.encryption_enabled', false);
    $this->prepareMediaProject();
});

it('uses its dedicated opaque id prefix and guards tenant identifiers from mass assignment', function (): void {
    expect(MediaBillingAggregate::prefix())->toBe('mba');

    foreach ([
        new ImageGenerationRequestRecord,
        new ImageUploadRecord,
        new MediaBillingAggregate,
    ] as $record) {
        foreach (['id', 'user_id', 'project_id', 'api_key_id', 'created_by_user_id'] as $field) {
            expect($record->isFillable($field))->toBeFalse();
        }
    }
});

function createTerminalImageAttempt(
    ImageGenerationRequestRecord $request,
    ?int $amountMicros,
    ?string $currency,
    int $attemptNumber = 1,
): ImageGenerationAttemptRecord {
    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $request->getKey();
    $attempt->attempt_number = $attemptNumber;
    $attempt->provider = 'replicate';
    $attempt->model = 'replicate/google/nano-banana-2';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->callback_token = (string) Str::uuid();
    $attempt->status = GenerationStatus::Succeeded;
    $attempt->request_payload = [];
    $attempt->effective_payload = [];
    $attempt->price_amount_micros = $amountMicros;
    $attempt->price_currency = $currency;
    $attempt->submitted_at = now();
    $attempt->completed_at = now();
    $attempt->save();

    return $attempt;
}

it('moves one admission unknown observation to one exact priced contribution idempotently', function (): void {
    $request = ImageGenerationRequestRecord::factory()->create([
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => GenerationStatus::Accepted,
    ]);
    $service = app(MediaBillingAggregateService::class);

    $service->captureUnknown($request);
    createTerminalImageAttempt($request, 123_456_789, 'USD');
    $service->reconcile($request->fresh());
    $service->reconcile($request->fresh());

    $unknown = MediaBillingAggregate::query()
        ->where('project_id', $this->mediaProject->getKey())
        ->where('api_key_id', $this->mediaApiKey->getKey())
        ->where('currency', 'XXX')
        ->firstOrFail();
    $priced = MediaBillingAggregate::query()
        ->where('project_id', $this->mediaProject->getKey())
        ->where('api_key_id', $this->mediaApiKey->getKey())
        ->where('currency', 'USD')
        ->firstOrFail();

    expect($unknown->unknown_observations)->toBe(0)
        ->and($unknown->priced_observations)->toBe(0)
        ->and($priced->priced_total)->toBe('123.456789000000')
        ->and($priced->priced_observations)->toBe(1)
        ->and($priced->unknown_observations)->toBe(0)
        ->and($priced->admission_day->toDateString())->toBe($request->created_at->copy()->utc()->toDateString())
        ->and($request->fresh()->billing_contribution_provenance)->toBe('priced')
        ->and($request->fresh()->billing_contribution_amount)->toBe('123.456789000000');
});

it('re-reads the locked request so a stale callback and purge cannot double count', function (): void {
    $request = ImageGenerationRequestRecord::factory()->create([
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => GenerationStatus::Accepted,
    ]);
    $callbackSnapshot = ImageGenerationRequestRecord::query()->findOrFail($request->getKey());
    $purgeSnapshot = ImageGenerationRequestRecord::query()->findOrFail($request->getKey());
    $service = app(MediaBillingAggregateService::class);

    $service->captureUnknown($callbackSnapshot);
    createTerminalImageAttempt($request, 500_000, 'USD');
    $service->reconcile($purgeSnapshot);
    $service->reconcile($callbackSnapshot);

    $aggregates = MediaBillingAggregate::query()
        ->where('project_id', $this->mediaProject->getKey())
        ->where('api_key_id', $this->mediaApiKey->getKey())
        ->get();

    $unknown = $aggregates->firstWhere('currency', 'XXX');
    $priced = $aggregates->firstWhere('currency', 'USD');

    expect($aggregates)->toHaveCount(2)
        ->and($unknown->unknown_observations)->toBe(0)
        ->and($unknown->priced_observations)->toBe(0)
        ->and($priced->priced_total)->toBe('0.500000000000')
        ->and($priced->priced_observations)->toBe(1)
        ->and($priced->unknown_observations)->toBe(0)
        ->and($request->fresh()->billing_contribution_provenance)->toBe('priced');
});

it('serializes concurrent callback and purge reconciliation exactly once', function (): void {
    $connection = DB::connection();
    $connection->commit();
    $project = $this->createProject($this->mediaProject->company, 'Concurrent media project');
    [$apiKey] = $this->projectKey($project);
    $request = ImageGenerationRequestRecord::factory()->create([
        'project_id' => (string) $project->getKey(),
        'api_key_id' => (string) $apiKey->getKey(),
        'status' => GenerationStatus::Accepted,
    ]);
    createTerminalImageAttempt($request, 500_000, 'USD');
    $workers = [];

    try {
        foreach (['callback', 'purge'] as $_) {
            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'media-reconcile',
                'request_id' => $request->getKey(),
            ]);
        }

        foreach ($workers as $worker) {
            $worker->waitForSignal('loaded');
        }

        foreach ($workers as $worker) {
            $worker->releaseSignal('go');
        }

        foreach ($workers as $worker) {
            $worker->wait();
        }

        $aggregates = MediaBillingAggregate::query()
            ->where('project_id', $project->getKey())
            ->where('api_key_id', $apiKey->getKey())
            ->get();
        $priced = $aggregates->firstWhere('currency', 'USD');

        expect($workers[0]->exitCode())->toBe(0)
            ->and($workers[0]->result())->toBe('success')
            ->and($workers[1]->exitCode())->toBe(0)
            ->and($workers[1]->result())->toBe('success')
            ->and($priced)->not->toBeNull()
            ->and($priced->priced_total)->toBe('0.500000000000')
            ->and($priced->priced_observations)->toBe(1)
            ->and($priced->unknown_observations)->toBe(0);
    } finally {
        foreach ($workers as $worker) {
            $worker->cleanup();
        }

        $projectIds = [$project->getKey(), $this->mediaProject->getKey()];
        $apiKeyIds = [$apiKey->getKey(), $this->mediaApiKey->getKey()];
        $companyIds = [$project->company_id, $this->mediaProject->company_id];
        $userIds = DB::table('companies')->whereIn('id', $companyIds)->pluck('created_by_user_id')->filter()->all();
        $requestIds = DB::table('image_generation_requests')->whereIn('project_id', $projectIds)->pluck('id')->all();

        DB::table('media_storage_objects')->whereIn('request_id', $requestIds)->delete();
        DB::table('media_billing_aggregates')->whereIn('project_id', $projectIds)->delete();
        DB::table('image_generation_attempts')->whereIn('request_id', $requestIds)->delete();
        DB::table('image_generation_requests')->whereIn('project_id', $projectIds)->delete();
        DB::table('image_uploads')->whereIn('project_id', $projectIds)->delete();
        DB::table('api_keys')->whereIn('id', $apiKeyIds)->delete();
        DB::table('projects')->whereIn('id', $projectIds)->delete();
        DB::table('companies')->whereIn('id', $companyIds)->delete();
        DB::table('users')->whereIn('id', $userIds)->delete();
        DB::table('signing_keys')->delete();
        $connection->beginTransaction();
    }
});

it('groups admission observations by immutable project and key provenance', function (): void {
    $creator = User::factory()->create();
    [$secondKey] = $this->projectKey($this->mediaProject, $creator);
    $secondProject = $this->createProject($this->mediaProject->company, 'Separate media project');
    [$thirdKey] = $this->projectKey($secondProject, $creator);
    $first = ImageGenerationRequestRecord::factory()->create([
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
    ]);
    $second = ImageGenerationRequestRecord::factory()->create([
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $secondKey->getKey(),
    ]);
    $third = ImageGenerationRequestRecord::factory()->create([
        'project_id' => (string) $secondProject->getKey(),
        'api_key_id' => (string) $thirdKey->getKey(),
    ]);
    $service = app(MediaBillingAggregateService::class);

    $service->captureUnknown($first);
    $service->captureUnknown($second);
    $service->captureUnknown($third);

    expect(MediaBillingAggregate::query()->where('cost_category', 'image_generation')->count())->toBe(3)
        ->and($first->fresh()->api_key_id)->not->toBe($second->fresh()->api_key_id)
        ->and($first->fresh()->project_id)->not->toBe($third->fresh()->project_id);
});

it('keeps mixed provider currencies out of priced currency totals', function (): void {
    $request = ImageGenerationRequestRecord::factory()->create([
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => GenerationStatus::Accepted,
    ]);
    $service = app(MediaBillingAggregateService::class);

    $service->captureUnknown($request);
    createTerminalImageAttempt($request, 1_000_000, 'USD');
    createTerminalImageAttempt($request, 2_000_000, 'EUR', attemptNumber: 2);
    $service->reconcile($request->fresh());

    $aggregates = MediaBillingAggregate::query()->get();

    expect($aggregates)->toHaveCount(1)
        ->and($aggregates->sole()->currency)->toBe('XXX')
        ->and($aggregates->sole()->unknown_observations)->toBe(1)
        ->and($aggregates->sole()->priced_observations)->toBe(0);
});

it('keeps missing price currency in the explicit non-currency unknown bucket', function (): void {
    $request = ImageGenerationRequestRecord::factory()->create([
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => GenerationStatus::Accepted,
    ]);
    $service = app(MediaBillingAggregateService::class);

    $service->captureUnknown($request);
    createTerminalImageAttempt($request, 500_000, null);
    $service->reconcile($request->fresh());

    $aggregate = MediaBillingAggregate::query()->firstOrFail();

    expect($aggregate->currency)->toBe('XXX')
        ->and($aggregate->unknown_observations)->toBe(1)
        ->and($aggregate->priced_observations)->toBe(0)
        ->and($aggregate->priced_total)->toBe('0.000000000000')
        ->and($request->fresh()->billing_contribution_amount)->toBeNull()
        ->and($request->fresh()->billing_contribution_provenance)->toBe('unknown');
});

it('preserves aggregates across purge without retaining generation identifiers', function (): void {
    app()->instance(MediaKeyStore::class, new InMemoryMediaKeyStore);
    $request = ImageGenerationRequestRecord::factory()->expired()->create([
        'project_id' => (string) $this->mediaProject->getKey(),
        'api_key_id' => (string) $this->mediaApiKey->getKey(),
        'status' => GenerationStatus::Accepted,
    ]);
    app(MediaBillingAggregateService::class)->captureUnknown($request->fresh());
    $before = MediaBillingAggregate::query()->firstOrFail()->getAttributes();

    expect(app(GenerationPurgeService::class)->purgeExpiredRequests())->toBe(1);

    $after = MediaBillingAggregate::query()->firstOrFail()->getAttributes();
    expect(ImageGenerationRequestRecord::query()->whereKey($request->getKey())->exists())->toBeFalse()
        ->and($after)->toBe($before)
        ->and(Schema::getColumnListing('media_billing_aggregates'))->not->toContain('generation_id', 'request_id', 'attempt_id', 'provider_id', 'webhook_id');
});
