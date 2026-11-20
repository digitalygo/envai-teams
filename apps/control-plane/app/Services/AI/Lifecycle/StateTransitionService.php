<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\Billing\FallbackBillingPolicy;

final class StateTransitionService
{
    private const array TERMINAL_STATUSES = ['succeeded', 'failed', 'cancelled'];

    public function __construct(
        private readonly GenerationRetentionGuard $guard,
    ) {}

    public function applyAttemptSubmission(
        ImageGenerationAttemptRecord $attempt,
        ProviderSubmissionResultData $submission,
    ): ImageGenerationAttemptRecord {
        $this->guard->transactionally((string) $attempt->request_id, function () use ($attempt, $submission): void {
            $locked = ImageGenerationAttemptRecord::query()
                ->whereKey($attempt->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                return;
            }

            $locked->provider_request_id = $submission->providerRequestId;
            $locked->provider_job_id = $submission->providerJobId;

            if (! ($locked->status instanceof GenerationStatus && $locked->status->isTerminal())
                && $submission->status->isNonTerminal()) {
                $locked->status = $submission->status;
                $locked->submitted_at = now();
                $locked->next_poll_at = now()->addSeconds(30);
            }

            if ($submission->priceObservation !== null || $submission->priceEvidenceRejected) {
                $locked->price_breakdown = FallbackBillingPolicy::mergeAttemptMarker(
                    $locked->price_breakdown,
                    priceObservation: $submission->priceObservation,
                    priceEvidenceRejected: $submission->priceEvidenceRejected,
                );
            }

            $locked->save();
        });

        return $attempt->fresh() ?? $attempt;
    }

    public function projectAttemptToRequest(
        ImageGenerationRequestRecord $record,
        ImageGenerationAttemptRecord $attempt,
    ): ImageGenerationRequestRecord {
        if ($attempt->superseded_at !== null) {
            return $record->fresh() ?? $record;
        }

        if ($attempt->status instanceof GenerationStatus && $attempt->status->isTerminal()) {
            return $record->fresh() ?? $record;
        }

        $this->guard->transactionally((string) $record->getKey(), function () use ($record, $attempt): void {
            $locked = ImageGenerationRequestRecord::query()
                ->whereKey($record->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                return;
            }

            if ((string) $locked->current_attempt_id !== (string) $attempt->getKey()) {
                return;
            }

            if ($locked->status instanceof GenerationStatus && $locked->status->isTerminal()) {
                return;
            }

            $locked->status = $attempt->status;
            $locked->provider = $attempt->provider;
            $locked->provider_driver = $attempt->provider_driver;
            $locked->model_driver = $attempt->model_driver;
            $locked->provider_request_id = $attempt->provider_request_id;
            $locked->provider_job_id = $attempt->provider_job_id;
            $locked->submitted_at = $attempt->submitted_at;
            $locked->next_poll_at = $attempt->next_poll_at;

            $locked->save();
        });

        return $record->fresh() ?? $record;
    }

    /**
     * @deprecated Use attempt-level variants instead
     */
    public function applySubmission(
        ImageGenerationRequestRecord $record,
        ProviderSubmissionResultData $submission,
    ): ImageGenerationRequestRecord {
        $this->guard->transactionally((string) $record->getKey(), function () use ($record, $submission): void {
            $locked = ImageGenerationRequestRecord::query()
                ->whereKey($record->getKey())
                ->lockForUpdate()
                ->first();

            if ($locked === null) {
                return;
            }

            $locked->provider_request_id = $submission->providerRequestId;
            $locked->provider_job_id = $submission->providerJobId;

            if (! ($locked->status instanceof GenerationStatus && $locked->status->isTerminal())
                && $submission->status->isNonTerminal()) {
                $locked->status = $submission->status;
                $locked->submitted_at = now();
                $locked->next_poll_at = now()->addSeconds(30);
            }

            $locked->save();
        });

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

        if ($data === [] && ! $update->priceEvidenceRejected && $update->priceObservation === null) {
            return $attempt;
        }

        $this->guard->transactionally((string) $attempt->request_id, function () use ($attempt, $update, $data): void {
            if (! $update->status->isTerminal()) {
                if ($update->priceObservation !== null || $update->priceEvidenceRejected) {
                    $locked = ImageGenerationAttemptRecord::query()
                        ->whereKey($attempt->getKey())
                        ->whereNotIn('status', self::TERMINAL_STATUSES)
                        ->lockForUpdate()
                        ->first();

                    if ($locked === null) {
                        return;
                    }

                    $data['price_breakdown'] = FallbackBillingPolicy::mergeAttemptMarker(
                        $locked->price_breakdown,
                        priceObservation: $update->priceObservation,
                        priceEvidenceRejected: $update->priceEvidenceRejected,
                    );
                    $locked->forceFill($data)->save();

                    return;
                }

                ImageGenerationAttemptRecord::query()
                    ->whereKey($attempt->getKey())
                    ->whereNotIn('status', self::TERMINAL_STATUSES)
                    ->update($data);

                return;
            }

            $attempt->update($data);
        });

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

        $this->guard->transactionally((string) $record->getKey(), function () use ($record, $update, $data): void {
            if (! $update->status->isTerminal()) {
                ImageGenerationRequestRecord::query()
                    ->whereKey($record->getKey())
                    ->whereNotIn('status', self::TERMINAL_STATUSES)
                    ->update($data);

                return;
            }

            $record->update($data);
        });

        return $record->fresh() ?? $record;
    }
}
