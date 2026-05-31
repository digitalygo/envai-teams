<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Enums\GenerationStatus;

final class StateTransitionService
{
    private const array TERMINAL_STATUSES = ['succeeded', 'failed', 'cancelled'];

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
