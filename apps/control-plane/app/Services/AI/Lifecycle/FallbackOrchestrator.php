<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\UploadRehydrationException;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\AI\ProviderReadinessService;
use App\Services\AI\Routing\ImageRouter;
use App\Services\Media\MediaBillingAggregateService;
use App\Services\Media\MediaClock;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Throwable;

final class FallbackOrchestrator
{
    private const int MAX_ATTEMPTS_PER_REQUEST = 2;

    private const int RECOVERY_POLL_SECONDS = 130;

    private const array RETRYABLE_FAILURE_CODES = [
        'provider_timeout',
        'provider_connection_error',
        'provider_5xx',
        'provider_502',
        'provider_503',
        'provider_504',
        'provider_transport_error',
        'provider_unavailable',
        'provider_429',
        'provider_unknown_error',
        'polling_unexpected_response',
        'provider_401',
        'provider_402',
        'provider_403',
        'provider_404',
    ];

    private const array NON_RETRYABLE_FAILURE_CODES = [
        'vertex_safety_block',
        'safety_policy',
        'content_filter',
        'provider_4xx',
        'provider_400',
        'provider_413',
        'provider_422',
        'validation_error',
        'unsupported_parameter',
        'malformed_response',
        'quota_exceeded',
    ];

    public function __construct(
        private readonly ImageRouter $imageRouter,
        private readonly DtoRehydrationHelper $dtoRehydrationHelper,
        private readonly GenerationRetentionGuard $guard,
        private readonly MediaClock $clock,
        private readonly ProviderReadinessService $providerReadiness,
        private readonly ?MediaBillingAggregateService $billingAggregates = null,
    ) {}

    public function shouldAttemptFallback(ImageGenerationAttemptRecord $attempt): bool
    {
        if ($attempt->status !== GenerationStatus::Failed) {
            return false;
        }

        if (! $this->isFailureRetryable($attempt)) {
            return false;
        }

        if ($attempt->superseded_at !== null) {
            return false;
        }

        if ($this->guard->activeRequest((string) $attempt->request_id) === null) {
            return false;
        }

        $request = ImageGenerationRequestRecord::query()->find($attempt->request_id);
        if ($request === null) {
            return false;
        }

        $attemptCount = ImageGenerationAttemptRecord::query()
            ->where('request_id', $attempt->request_id)
            ->count();

        if ($attemptCount >= self::MAX_ATTEMPTS_PER_REQUEST) {
            return false;
        }

        return true;
    }

    private function isFailureRetryable(ImageGenerationAttemptRecord $attempt): bool
    {
        $code = $attempt->error_code;
        if ($code === null || $code === '' || $code === '0' || ! is_string($code)) {
            return false;
        }

        if (in_array($code, self::NON_RETRYABLE_FAILURE_CODES, true)) {
            return false;
        }

        if (in_array($code, self::RETRYABLE_FAILURE_CODES, true)) {
            return true;
        }

        return false;
    }

    public function executeFallback(ImageGenerationAttemptRecord $failedAttempt): ?ImageGenerationAttemptRecord
    {
        if (! $this->shouldAttemptFallback($failedAttempt)) {
            return null;
        }

        $request = ImageGenerationRequestRecord::query()->find($failedAttempt->request_id);
        if ($request === null) {
            return null;
        }

        $canonicalModel = $failedAttempt->canonical_model;
        $allowedProviders = $request->allowed_providers;

        $requestPayload = $failedAttempt->request_payload ?? [];
        $effectivePayload = $failedAttempt->effective_payload ?? [];

        try {
            $dto = $this->dtoRehydrationHelper->buildDto($canonicalModel, $requestPayload, $effectivePayload, $allowedProviders, (string) $failedAttempt->request_id);
        } catch (UploadRehydrationException) {
            return null;
        } catch (Throwable) {
            return null;
        }

        try {
            $fallbackCandidates = $this->resolveFallbackCandidates($canonicalModel, $dto, $failedAttempt->provider);
        } catch (Throwable) {
            return null;
        }

        if ($fallbackCandidates === []) {
            return null;
        }

        $nextCandidate = $fallbackCandidates[0];
        $newAttemptId = null;

        try {
            $this->providerReadiness->assertReady($nextCandidate['provider']);
        } catch (Throwable) {
            return null;
        }

        try {
            DB::transaction(function () use ($failedAttempt, $requestPayload, $canonicalModel, $nextCandidate, &$newAttemptId): void {
                $lockedRequest = ImageGenerationRequestRecord::query()
                    ->whereKey($failedAttempt->request_id)
                    ->lockForUpdate()
                    ->first();

                if ($lockedRequest === null) {
                    return;
                }

                if (! $this->guard->isActive($lockedRequest->expires_at)) {
                    return;
                }

                $lockedAttempt = ImageGenerationAttemptRecord::query()
                    ->whereKey($failedAttempt->getKey())
                    ->lockForUpdate()
                    ->first();

                if ($lockedAttempt === null || $lockedAttempt->superseded_at !== null) {
                    return;
                }

                $supersededRows = ImageGenerationAttemptRecord::query()
                    ->whereKey($lockedAttempt->getKey())
                    ->whereNull('superseded_at')
                    ->update(['superseded_at' => $this->clock->now()]);

                if ($supersededRows === 0) {
                    return;
                }

                $nextAttemptNumber = ImageGenerationAttemptRecord::query()
                    ->where('request_id', $lockedAttempt->request_id)
                    ->count() + 1;

                $newAttempt = new ImageGenerationAttemptRecord;
                $newAttempt->request_id = $lockedAttempt->request_id;
                $newAttempt->attempt_number = $nextAttemptNumber;
                $newAttempt->provider = $nextCandidate['provider'];
                $newAttempt->model = $nextCandidate['concreteModel'];
                $newAttempt->canonical_model = $canonicalModel;
                $newAttempt->provider_driver = $nextCandidate['providerDriverClass'];
                $newAttempt->model_driver = $nextCandidate['modelDriverClass'];
                $newAttempt->callback_token = (string) Str::uuid();
                $newAttempt->request_payload = $requestPayload;
                $newAttempt->effective_payload = $lockedAttempt->effective_payload;
                $newAttempt->status = GenerationStatus::Accepted;
                $newAttempt->routing_score = $nextCandidate['score'] ?? null;
                $newAttempt->next_poll_at = $this->clock->now()->addSeconds(self::RECOVERY_POLL_SECONDS);
                $newAttempt->save();
                ($this->billingAggregates ?? app(MediaBillingAggregateService::class))->reconcile($lockedRequest);

                $lockedRequest->update([
                    'callback_token' => $newAttempt->callback_token,
                    'current_attempt_id' => (string) $newAttempt->getKey(),
                    'provider' => $newAttempt->provider,
                    'provider_driver' => $newAttempt->provider_driver,
                    'model_driver' => $newAttempt->model_driver,
                ]);

                $newAttemptId = (string) $newAttempt->getKey();

                $requestId = (string) $lockedRequest->getKey();

                DB::afterCommit(function () use ($requestId, $newAttemptId): void {
                    SubmitSynchronousImageGeneration::dispatch($requestId, (string) $newAttemptId);
                });
            });
        } catch (Throwable) {
            return null;
        }

        if ($newAttemptId === null) {
            return null;
        }

        return ImageGenerationAttemptRecord::query()->find($newAttemptId);
    }

    /**
     * @return array<int, array{concreteModel: string, provider: string, providerDriverClass: string, modelDriverClass: string, score: float|null}>
     */
    private function resolveFallbackCandidates(
        string $canonicalModel,
        ImageGenerationRequestData $dto,
        string $excludedProvider,
    ): array {
        $decision = $this->imageRouter->route($canonicalModel, $dto->providers, $dto);

        $fallback = [];
        foreach ($decision->fallbackChain as $candidate) {
            if ($candidate->provider !== $excludedProvider) {
                $fallback[] = [
                    'concreteModel' => $candidate->concreteModel,
                    'provider' => $candidate->provider,
                    'providerDriverClass' => $candidate->providerDriverClass,
                    'modelDriverClass' => $candidate->modelDriverClass,
                    'score' => null,
                ];
            }
        }

        if ($fallback === [] && $decision->provider !== $excludedProvider) {
            $fallback[] = [
                'concreteModel' => $decision->concreteModel,
                'provider' => $decision->provider,
                'providerDriverClass' => $decision->providerDriverClass,
                'modelDriverClass' => $decision->modelDriverClass,
                'score' => $decision->score,
            ];
        }

        return $fallback;
    }
}
