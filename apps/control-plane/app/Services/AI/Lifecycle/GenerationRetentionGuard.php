<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\Media\Exceptions\RetentionWindowClosedException;
use App\Services\Media\MediaClock;
use DateTimeInterface;
use Illuminate\Support\Facades\DB;

final class GenerationRetentionGuard
{
    private const array REQUEST_COLUMNS = [
        'id',
        'project_id',
        'api_key_id',
        'created_by_user_id',
        'billing_contribution_amount',
        'billing_contribution_currency',
        'billing_contribution_category',
        'billing_contribution_provenance',
        'status',
        'provider',
        'model',
        'provider_driver',
        'model_driver',
        'provider_request_id',
        'provider_job_id',
        'current_attempt_id',
        'allowed_providers',
        'routing_strategy',
        'routing_score',
        'submitted_at',
        'completed_at',
        'expires_at',
        'last_webhook_at',
        'last_polled_at',
        'next_poll_at',
        'price_amount_micros',
        'price_currency',
        'price_source',
        'usage',
        'cost_usd',
        'duration_ms',
        'created_at',
        'updated_at',
    ];

    private const array ATTEMPT_COLUMNS = [
        'id',
        'request_id',
        'attempt_number',
        'provider',
        'model',
        'canonical_model',
        'provider_driver',
        'model_driver',
        'callback_token',
        'provider_request_id',
        'provider_job_id',
        'status',
        'submitted_at',
        'completed_at',
        'last_webhook_at',
        'last_polled_at',
        'next_poll_at',
        'latency_ms',
        'routing_score',
        'superseded_at',
        'price_amount_micros',
        'price_currency',
        'price_source',
        'created_at',
        'updated_at',
    ];

    public function __construct(
        private readonly MediaClock $clock,
    ) {}

    public function isActive(?DateTimeInterface $expiresAt): bool
    {
        return $this->clock->isActive($expiresAt);
    }

    public function activeRequest(string $requestId, ?string $projectId = null, bool $lock = false): ?ImageGenerationRequestRecord
    {
        $query = ImageGenerationRequestRecord::query()
            ->select(self::REQUEST_COLUMNS)
            ->whereKey($requestId)
            ->whereRaw('expires_at > clock_timestamp()');

        if ($projectId !== null) {
            $query->where('project_id', $projectId);
        }

        if ($lock) {
            $query->lockForUpdate();
        }

        return $query->first();
    }

    public function activeAttemptForRequest(string $requestId, string $attemptId, bool $lock = false): ?ImageGenerationAttemptRecord
    {
        $query = ImageGenerationAttemptRecord::query()
            ->select(self::ATTEMPT_COLUMNS)
            ->whereKey($attemptId)
            ->where('request_id', $requestId)
            ->whereNull('superseded_at')
            ->whereExists(function ($sub): void {
                $sub->selectRaw('1')
                    ->from('image_generation_requests')
                    ->whereColumn('image_generation_requests.id', 'image_generation_attempts.request_id')
                    ->whereRaw('image_generation_requests.expires_at > clock_timestamp()');
            });

        if ($lock) {
            $query->lockForUpdate();
        }

        return $query->first();
    }

    public function transactionally(string $requestId, callable $mutation): bool
    {
        try {
            DB::transaction(function () use ($requestId, $mutation): void {
                $request = ImageGenerationRequestRecord::query()
                    ->whereKey($requestId)
                    ->whereRaw('expires_at > clock_timestamp()')
                    ->lockForUpdate()
                    ->first();

                if ($request === null) {
                    throw new RetentionWindowClosedException('The generation window is closed.');
                }

                $mutation($request);

                $recheck = ImageGenerationRequestRecord::query()
                    ->whereKey($requestId)
                    ->whereRaw('expires_at > clock_timestamp()')
                    ->lockForUpdate()
                    ->first();

                if ($recheck === null) {
                    throw new RetentionWindowClosedException('The generation window is closed.');
                }
            });

            return true;
        } catch (RetentionWindowClosedException) {
            return false;
        }
    }
}
