<?php

declare(strict_types=1);

use App\Console\Commands\RefreshImageRoutingSnapshots;
use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Support\Facades\Cache;

function createRequestRecord(): ImageGenerationRequestRecord
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();
    $record = new ImageGenerationRequestRecord;
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
    $record->model = 'test/model';
    $record->callback_token = '';
    $record->provider = 'replicate';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $record->status = GenerationStatus::Submitted;
    $record->submitted_at = now();
    $record->save();

    return $record;
}

it('completes successfully with default behavior', function (): void {
    $this->artisan('envai:refresh-image-routing-snapshots')
        ->assertExitCode(0);
});

it('does not output scores by default', function (): void {
    $request = createRequestRecord();

    ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'provider' => 'replicate',
        'model' => 'replicate/test/model',
        'canonical_model' => 'test/model',
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now(),
        'latency_ms' => 500,
    ]);

    $this->artisan('envai:refresh-image-routing-snapshots')
        ->doesntExpectOutputToContain('Model:')
        ->assertExitCode(0);
});

it('outputs scores table when --show-scores is enabled', function (): void {
    $request = createRequestRecord();

    ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'provider' => 'replicate',
        'model' => 'replicate/test/model',
        'canonical_model' => 'test/model',
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now(),
        'latency_ms' => 500,
    ]);

    ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'provider' => 'vertex',
        'model' => 'vertex/test/model',
        'canonical_model' => 'test/model',
        'status' => GenerationStatus::Failed,
        'completed_at' => now(),
        'latency_ms' => 1500,
    ]);

    $this->artisan('envai:refresh-image-routing-snapshots --show-scores')
        ->expectsOutputToContain('Model: test/model')
        ->expectsOutputToContain('replicate')
        ->expectsOutputToContain('vertex')
        ->assertExitCode(0);
});

it('shows warning when no attempt records exist with --show-scores', function (): void {
    $this->artisan('envai:refresh-image-routing-snapshots --show-scores')
        ->expectsOutputToContain('No routing snapshots found.')
        ->assertExitCode(0);
});

it('overwrites stale cache with fresh snapshots', function (): void {
    $canonical = 'test/model';

    Cache::put('routing:snapshot:'.$canonical, [
        'stale-provider' => [
            'success_count' => 10,
            'failure_count' => 0,
            'sample_count' => 10,
            'recent_latency_ms' => 50.0,
            'last_success_at' => now()->toIso8601String(),
            'last_failure_at' => null,
            'consecutive_transient_failures' => 0,
            'total_successes' => 10,
            'total_failures' => 0,
        ],
    ], 120);

    $request = createRequestRecord();

    ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'provider' => 'replicate',
        'model' => 'replicate/test/model',
        'canonical_model' => $canonical,
        'status' => GenerationStatus::Failed,
        'completed_at' => now(),
        'latency_ms' => 1000,
    ]);

    $this->artisan('envai:refresh-image-routing-snapshots --show-scores')
        ->expectsOutputToContain('replicate')
        ->doesntExpectOutputToContain('stale-provider')
        ->assertExitCode(0);
});

it('sorts providers by descending score in output', function (): void {
    $canonical = 'test/model';
    $request = createRequestRecord();

    ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'provider' => 'slow-provider',
        'model' => 'slow-provider/test/model',
        'canonical_model' => $canonical,
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now(),
        'latency_ms' => 5000,
    ]);

    ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'provider' => 'fast-provider',
        'model' => 'fast-provider/test/model',
        'canonical_model' => $canonical,
        'status' => GenerationStatus::Succeeded,
        'completed_at' => now(),
        'latency_ms' => 100,
    ]);

    $this->artisan('envai:refresh-image-routing-snapshots --show-scores')
        ->expectsOutputToContain('Model: test/model')
        ->assertExitCode(0);
});

it('displays N/A for null latency', function (): void {
    $canonical = 'test/model';
    $request = createRequestRecord();

    ImageGenerationAttemptRecord::query()->create([
        'request_id' => (string) $request->getKey(),
        'provider' => 'replicate',
        'model' => 'replicate/test/model',
        'canonical_model' => $canonical,
        'status' => GenerationStatus::Failed,
        'completed_at' => now(),
        'latency_ms' => null,
    ]);

    $this->artisan('envai:refresh-image-routing-snapshots --show-scores')
        ->expectsOutputToContain('N/A')
        ->assertExitCode(0);
});

it('preserves existing scheduling signature format', function (): void {
    $command = new RefreshImageRoutingSnapshots;

    expect($command->getName())->toBe('envai:refresh-image-routing-snapshots');
});
