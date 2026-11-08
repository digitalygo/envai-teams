<?php

declare(strict_types=1);

use App\Jobs\AI\PollImageGenerationRequest;
use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Services\AI\Enums\GenerationStatus;
use Illuminate\Support\Facades\Bus;

beforeEach(function (): void {
    Bus::fake();
});

function scopePollingRequest(ImageGenerationRequestRecord $record): void
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();
    $record->project_id = (string) $project->getKey();
    $record->api_key_id = (string) $apiKey->getKey();
}

it('dispatches SubmitSynchronousImageGeneration for due accepted attempts with next_poll_at', function (): void {
    $record = new ImageGenerationRequestRecord;
    scopePollingRequest($record);
    $record->model = 'vertex/google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'vertex';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
    $record->allowed_providers = ['vertex'];
    $record->status = GenerationStatus::Accepted;
    $record->current_attempt_id = null;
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
    $attempt->next_poll_at = now()->subMinute();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $this->artisan('envai:dispatch-image-generation-polling')
        ->assertExitCode(0);

    Bus::assertDispatched(SubmitSynchronousImageGeneration::class, fn ($job): bool => $job->requestId === (string) $record->getKey()
        && $job->attemptId === (string) $attempt->getKey());

    Bus::assertNotDispatched(PollImageGenerationRequest::class);
});

it('dispatches PollImageGenerationRequest for submitted upstream-async attempts', function (): void {
    $record = new ImageGenerationRequestRecord;
    scopePollingRequest($record);
    $record->model = 'replicate/nano-banana';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'replicate';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana';
    $record->allowed_providers = ['replicate'];
    $record->status = GenerationStatus::Submitted;
    $record->current_attempt_id = null;
    $record->save();

    $attempt = new ImageGenerationAttemptRecord;
    $attempt->request_id = (string) $record->getKey();
    $attempt->attempt_number = 1;
    $attempt->provider = 'replicate';
    $attempt->model = 'replicate/nano-banana';
    $attempt->canonical_model = 'nano-banana';
    $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
    $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana';
    $attempt->callback_token = 'test-token';
    $attempt->status = GenerationStatus::Submitted;
    $attempt->next_poll_at = now()->subMinute();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $this->artisan('envai:dispatch-image-generation-polling')
        ->assertExitCode(0);

    Bus::assertDispatched(PollImageGenerationRequest::class, fn ($job): bool => $job->requestId === (string) $record->getKey());

    Bus::assertNotDispatched(SubmitSynchronousImageGeneration::class);
});

it('ignores accepted attempts with future next_poll_at', function (): void {
    $record = new ImageGenerationRequestRecord;
    scopePollingRequest($record);
    $record->model = 'vertex/google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'vertex';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
    $record->allowed_providers = ['vertex'];
    $record->status = GenerationStatus::Accepted;
    $record->current_attempt_id = null;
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
    $attempt->next_poll_at = now()->addMinutes(5);
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $this->artisan('envai:dispatch-image-generation-polling')
        ->assertExitCode(0);

    Bus::assertNotDispatched(SubmitSynchronousImageGeneration::class);
    Bus::assertNotDispatched(PollImageGenerationRequest::class);
});

it('ignores accepted attempts without next_poll_at', function (): void {
    $record = new ImageGenerationRequestRecord;
    scopePollingRequest($record);
    $record->model = 'vertex/google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'vertex';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
    $record->allowed_providers = ['vertex'];
    $record->status = GenerationStatus::Accepted;
    $record->current_attempt_id = null;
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
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $this->artisan('envai:dispatch-image-generation-polling')
        ->assertExitCode(0);

    Bus::assertNotDispatched(SubmitSynchronousImageGeneration::class);
    Bus::assertNotDispatched(PollImageGenerationRequest::class);
});

it('ignores superseded accepted attempts', function (): void {
    $record = new ImageGenerationRequestRecord;
    scopePollingRequest($record);
    $record->model = 'vertex/google/nano-banana-2';
    $record->webhook_url = 'https://example.com/webhook';
    $record->provider = 'vertex';
    $record->provider_driver = 'App\\Services\\AI\\Providers\\Vertex\\VertexProviderDriver';
    $record->model_driver = 'App\\Services\\AI\\Providers\\Vertex\\Images\\NanoBanana2';
    $record->allowed_providers = ['vertex'];
    $record->status = GenerationStatus::Accepted;
    $record->current_attempt_id = null;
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
    $attempt->next_poll_at = now()->subMinute();
    $attempt->superseded_at = now();
    $attempt->save();

    $record->update(['current_attempt_id' => (string) $attempt->getKey()]);

    $this->artisan('envai:dispatch-image-generation-polling')
        ->assertExitCode(0);

    Bus::assertNotDispatched(SubmitSynchronousImageGeneration::class);
    Bus::assertNotDispatched(PollImageGenerationRequest::class);
});
