<?php

declare(strict_types=1);

use App\Exceptions\MediaPipelineException;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\Lifecycle\FallbackOrchestrator;
use App\Services\AI\Lifecycle\ResultFinalizer;
use App\Services\AI\Lifecycle\StateTransitionService;
use App\Services\AI\ProviderRegistry;
use Illuminate\Support\Facades\Artisan;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Log;

const PRIVACY_MARKERS = [
    'MARKER-PROMPT-TEXT',
    'https://marker-provider.example.com/hook',
    'MARKER-S3-OBJECT-KEY',
    'MARKER-CIPHERTEXT-BLOB',
    'MARKER-SQL-BINDING',
];

beforeEach(function (): void {
    config()->set('services.replicate.api_token', 'test-replicate-token');
    config()->set('services.replicate.webhook_secret', 'test-replicate-webhook-secret');
});

function privacyRequestAndAttempt(): array
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();
    $record = new ImageGenerationRequestRecord;
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
    $record->model = 'google/nano-banana-2';
    $record->webhook_url = 'https://marker-provider.example.com/hook';
    $record->provider = 'replicate';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $record->allowed_providers = ['replicate'];
    $record->status = GenerationStatus::Accepted;
    $record->request_payload = [
        'model' => 'google/nano-banana-2',
        'prompt' => 'MARKER-PROMPT-TEXT',
        'webhook_url' => 'https://marker-provider.example.com/hook',
    ];
    $record->effective_payload = ['prompt' => 'MARKER-PROMPT-TEXT'];
    assignGenerationDeadline($record);
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'MARKER-S3-OBJECT-KEY';
    $attempt->canonical_model = 'google/nano-banana-2';
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
    $attempt->callback_token = 'privacy-token';
    $attempt->status = GenerationStatus::Accepted;
    $attempt->request_payload = $record->request_payload;
    $attempt->effective_payload = ['prompt' => 'MARKER-CIPHERTEXT-BLOB'];
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    return [$record, $attempt];
}

it('throws a static generic exception without chaining the sensitive cause', function (): void {
    [$record, $attempt] = privacyRequestAndAttempt();

    $job = new SubmitSynchronousImageGeneration((string) $record->getKey(), (string) $attempt->getKey());

    try {
        $job->handle(
            app(ProviderRegistry::class),
            app(DtoRehydrationHelper::class),
            app(ResultFinalizer::class),
            app(FallbackOrchestrator::class),
            app(StateTransitionService::class),
            app(ProviderEventRecorder::class),
        );
    } catch (MediaPipelineException $exception) {
        expect($exception->getPrevious())->toBeNull();
        expect($exception->getMessage())->toBe('The media generation pipeline failed.');

        foreach (PRIVACY_MARKERS as $marker) {
            expect($exception->getMessage())->not->toContain($marker);
        }

        return;
    }

    $this->fail('Expected a MediaPipelineException.');
});

it('stores only a generic failure in the failed_jobs raw table', function (): void {
    config()->set('queue.default', 'database');

    Log::spy();

    [$record, $attempt] = privacyRequestAndAttempt();

    SubmitSynchronousImageGeneration::dispatch((string) $record->getKey(), (string) $attempt->getKey());

    Artisan::call('queue:work', ['--once' => true, '--tries' => 1, '--sleep' => 0]);

    $failed = DB::table('failed_jobs')->get();

    expect($failed)->toHaveCount(1);

    $row = $failed->first();
    $payload = (string) $row->payload.' '.(string) $row->exception;

    foreach (PRIVACY_MARKERS as $marker) {
        expect($payload)->not->toContain($marker);
    }

    expect((string) $row->exception)->toContain('The media generation pipeline failed.');

    Log::shouldNotHaveReceived('error', [Mockery::on(function ($message): bool {
        $encoded = is_string($message) ? $message : json_encode($message);

        foreach (PRIVACY_MARKERS as $marker) {
            if (is_string($encoded) && str_contains($encoded, $marker)) {
                return true;
            }
        }

        return false;
    })]);
});
