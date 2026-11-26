<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Lifecycle\StateTransitionService;

describe('StateTransitionService', function (): void {
    beforeEach(function (): void {
        $this->service = app(StateTransitionService::class);
    });

    it('does not set status for terminal transitions, letting ResultFinalizer own it', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->save();

        $update = new LifecycleUpdateData(status: GenerationStatus::Succeeded);

        $result = $this->service->applyLifecycleUpdate($record, $update, 'webhook');

        expect($result->status)->toBe(GenerationStatus::Processing);
        expect($result->last_webhook_at)->not->toBeNull();
    });

    it('sets status for non-terminal transitions', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Submitted;
        $record->submitted_at = now();
        $record->save();

        $update = new LifecycleUpdateData(status: GenerationStatus::Processing);

        $result = $this->service->applyLifecycleUpdate($record, $update, 'polling');

        expect($result->status)->toBe(GenerationStatus::Processing);
        expect($result->last_polled_at)->not->toBeNull();
    });

    it('skips processing when record is already terminal', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Succeeded;
        $record->completed_at = now();
        $record->save();

        $update = new LifecycleUpdateData(status: GenerationStatus::Succeeded);

        $existingWebhookAt = $record->last_webhook_at;
        $result = $this->service->applyLifecycleUpdate($record, $update, 'webhook');

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->last_webhook_at)->toBe($existingWebhookAt);
    });

    it('updates timestamps for terminal webhook but not status', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->save();

        $update = new LifecycleUpdateData(status: GenerationStatus::Failed);

        $result = $this->service->applyLifecycleUpdate($record, $update, 'webhook');

        expect($result->status)->toBe(GenerationStatus::Processing);
        expect($result->last_webhook_at)->not->toBeNull();
    });

    it('does not overwrite a persisted terminal row with a stale non-terminal update', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->submitted_at = now();
        $record->save();

        ImageGenerationRequestRecord::query()
            ->whereKey($record->getKey())
            ->update([
                'status' => 'succeeded',
                'completed_at' => now(),
            ]);

        $update = new LifecycleUpdateData(status: GenerationStatus::Queued);

        $result = $this->service->applyLifecycleUpdate($record, $update, 'polling');

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->next_poll_at)->toBeNull();
    });

    it('applySubmission: does not regress status when row is already terminal', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Accepted;
        $record->save();

        ImageGenerationRequestRecord::query()
            ->whereKey($record->getKey())
            ->update([
                'status' => 'succeeded',
                'completed_at' => now(),
            ]);

        $submission = new ProviderSubmissionResultData(
            providerRequestId: 'p-1',
            providerJobId: 'j-1',
            status: GenerationStatus::Submitted,
            meta: [],
        );

        $result = $this->service->applySubmission($record, $submission);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->completed_at)->not->toBeNull();
        expect($result->next_poll_at)->toBeNull();
        expect($result->provider_request_id)->toBe('p-1');
        expect($result->provider_job_id)->toBe('j-1');
    });

    it('applySubmission: writes status when row is non-terminal', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $submission = new ProviderSubmissionResultData(
            providerRequestId: 'p-2',
            providerJobId: 'j-2',
            status: GenerationStatus::Queued,
            meta: [],
        );

        $result = $this->service->applySubmission($record, $submission);

        expect($result->status)->toBe(GenerationStatus::Queued);
        expect($result->provider_request_id)->toBe('p-2');
        expect($result->provider_job_id)->toBe('j-2');
        expect($result->submitted_at)->not->toBeNull();
        expect($result->next_poll_at)->not->toBeNull();
    });

    it('projectAttemptToRequest never projects a terminal attempt onto a non-terminal parent', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Processing;
        $record->current_attempt_id = 'iga_terminal';
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->id = 'iga_terminal';
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'replicate';
        $attempt->model = 'google/nano-banana-2';
        $attempt->status = GenerationStatus::Cancelled;
        $attempt->save();

        $result = $this->service->projectAttemptToRequest($record, $attempt);

        expect($result->status)->toBe(GenerationStatus::Processing);
    });

    it('projectAttemptToRequest projects a non-terminal attempt onto the parent', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Accepted;
        $record->current_attempt_id = 'iga_running';
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->id = 'iga_running';
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'replicate';
        $attempt->model = 'google/nano-banana-2';
        $attempt->provider_driver = 'App\\Services\\AI\\Providers\\Replicate\\ReplicateProviderDriver';
        $attempt->model_driver = 'App\\Services\\AI\\Providers\\Replicate\\Images\\NanoBanana2';
        $attempt->status = GenerationStatus::Processing;
        $attempt->submitted_at = now();
        $attempt->save();

        $result = $this->service->projectAttemptToRequest($record, $attempt);

        expect($result->status)->toBe(GenerationStatus::Processing);
    });

    it('applyAttemptSubmission never writes a terminal submission status', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'test/model';
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'replicate';
        $attempt->model = 'google/nano-banana-2';
        $attempt->status = GenerationStatus::Accepted;
        $attempt->save();

        $submission = new ProviderSubmissionResultData(
            providerRequestId: 'p-cancel',
            providerJobId: 'j-cancel',
            status: GenerationStatus::Cancelled,
            meta: [],
        );

        $result = $this->service->applyAttemptSubmission($attempt, $submission);

        expect($result->status)->toBe(GenerationStatus::Accepted);
        expect($result->provider_request_id)->toBe('p-cancel');
        expect($result->provider_job_id)->toBe('j-cancel');
        expect($result->submitted_at)->toBeNull();
    });
});
