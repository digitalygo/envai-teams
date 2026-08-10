<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Enums\GenerationStatus;

final class StateTransitionService
{
    private const array TERMINAL_STATUSES = ['succeeded', 'failed', 'cancelled'];

    public function applyAttemptSubmission(
        ImageGenerationAttemptRecord $attempt,
        ProviderSubmissionResultData $submission,
    ): ImageGenerationAttemptRecord {
        $providerPayload = [
            'provider_request_id' => $submission->providerRequestId,
            'provider_job_id' => $submission->providerJobId,
        ];

        $affected = ImageGenerationAttemptRecord::query()
            ->whereKey($attempt->getKey())
            ->whereNotIn('status', self::TERMINAL_STATUSES)
            ->update([
                ...$providerPayload,
                'status' => $submission->status->value,
                'submitted_at' => now(),
                'next_poll_at' => now()->addSeconds(30),
            ]);

        if ($affected === 0) {
            ImageGenerationAttemptRecord::query()
                ->whereKey($attempt->getKey())
                ->update($providerPayload);
        }

        return $attempt->fresh() ?? $attempt;
    }

    public function projectAttemptToRequest(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
    ): ImageGenerationRequestRecord {
        if ($attempt->superseded_at !== null) {
            return $record->fresh() ?? $record;
        }

        $affected = ImageGenerationRequestRecord::query()
            ->whereKey($record->getKey())
            ->where('current_attempt_id', (string) $attempt->getKey())
            ->whereNotIn('status', self::TERMINAL_STATUSES)
            ->update([
                'status' => $attempt->status->value,
                'provider' => $attempt->provider,
                'provider_driver' => $attempt->provider_driver,
                'model_driver' => $attempt->model_driver,
                'provider_request_id' => $attempt->provider_request_id,
                'provider_job_id' => $attempt->provider_job_id,
                'submitted_at' => $attempt->submitted_at,
                'next_poll_at' => $attempt->next_poll_at,
            ]);

        if ($affected === 0) {
            return $record->fresh() ?? $record;
        }

        return $record->fresh() ?? $record;
    }

    /**
     * @deprecated Use attempt-level variants instead
     */
    public function applySubmission(
        ImageGenerationRequestRecord $record,
        ProviderSubmissionResultData $submission,
    ): ImageGenerationRequestRecord {
        $providerPayload = [
            'provider_request_id' => $submission->providerRequestId,
            'provider_job_id' => $submission->providerJobId,
        ];

        $affected = ImageGenerationRequestRecord::query()
            ->whereKey($record->getKey())
            ->whereNotIn('status', self::TERMINAL_STATUSES)
            ->update([
                ...$providerPayload,
                'status' => $submission->status->value,
                'submitted_at' => now(),
                'next_poll_at' => now()->addSeconds(30),
            ]);

        if ($affected === 0) {
            ImageGenerationRequestRecord::query()
                ->whereKey($record->getKey())
                ->update($providerPayload);
        }

        return $record->fresh() ?? $record;
    }

    public function applyAttemptLifecycleUpdate(
        ImageGenerationAttemptRecord $attempt,
        LifecycleUpdateData $update,
        string $source,
    ): ImageGenerationAttemptRecord {
        if ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal()) {
            return $attempt;
        }

        $data = [];

        if (! $update->status->isTerminal()) {
            $data['status'] = $update->status->value;
        }

        if ($source === 'webhook') {
            $data['last_webhook_at'] = now();
        }
        if ($source === 'polling') {
            $data['last_polled_at'] = now();
            $data['next_poll_at'] = now()->addSeconds(60);
        }

        if ($data === []) {
            return $attempt;
        }

        if (! $update->status->isTerminal()) {
            $affected = ImageGenerationAttemptRecord::query()
                ->whereKey($attempt->getKey())
                ->whereNotIn('status', self::TERMINAL_STATUSES)
                ->update($data);

            if ($affected === 0) {
                return $attempt->fresh() ?? $attempt;
            }
        } else {
            $attempt->update($data);
        }

        return $attempt->fresh() ?? $attempt;
    }

    /**
     * @deprecated Use attempt-level variants instead
     */
    public function applyLifecycleUpdate(
        ImageGenerationRequestRecord $record,
        LifecycleUpdateData $update,
        string $source,
    ): ImageGenerationRequestRecord {
        if ($record->status instanceof GenerationStatus && $record->status->isTerminal()) {
            return $record;
        }

        $data = [];

        if (! $update->status->isTerminal()) {
            $data['status'] = $update->status->value;
        }

        if ($source === 'webhook') {
            $data['last_webhook_at'] = now();
        }
        if ($source === 'polling') {
            $data['last_polled_at'] = now();
            $data['next_poll_at'] = now()->addSeconds(60);
        }

        if ($data === []) {
            return $record;
        }

        if (! $update->status->isTerminal()) {
            $affected = ImageGenerationRequestRecord::query()
                ->whereKey($record->getKey())
                ->whereNotIn('status', self::TERMINAL_STATUSES)
                ->update($data);

            if ($affected === 0) {
                return $record->fresh() ?? $record;
            }
        } else {
            $record->update($data);
        }

        return $record->fresh() ?? $record;
    }
}
