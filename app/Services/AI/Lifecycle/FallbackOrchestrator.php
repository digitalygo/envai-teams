<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Jobs\AI\SubmitSynchronousImageGeneration;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Exceptions\UploadRehydrationException;
use App\Services\AI\Helpers\DtoRehydrationHelper;
use App\Services\AI\Helpers\ErrorNormalizer;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Routing\ImageRouter;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Throwable;

final class FallbackOrchestrator
{
    private const int MAX_ATTEMPTS_PER_REQUEST = 2;

    /**
     * Failure codes eligible for automatic provider fallback.
     * Only transport/infrastructure/transient failures retry.
     */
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

    /**
     * Failure codes that must never trigger fallback.
     */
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
        private readonly ProviderRegistry $providerRegistry,
        private readonly ImageRouter $imageRouter,
        private readonly StateTransitionService $stateTransitionService,
        private readonly ResultFinalizer $resultFinalizer,
        private readonly DtoRehydrationHelper $dtoRehydrationHelper,
        private readonly ProviderEventRecorder $eventRecorder,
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
        $code = $attempt->error_payload['code'] ?? null;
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

    private function classifyProviderException(ProviderTransportException|ProviderResponseException $e): string
    {
        return ErrorNormalizer::classifyException($e);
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
            $dto = $this->dtoRehydrationHelper->buildDto($canonicalModel, $requestPayload, $effectivePayload, $allowedProviders);
        } catch (UploadRehydrationException) {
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

        try {
            $preflightPair = $this->providerRegistry->resolveConcrete($nextCandidate['concreteModel']);
            $preflightNormalized = $preflightPair->modelDriver->normalizeRequest($dto);
            $preflightPayload = $preflightPair->modelDriver->buildProviderPayload($preflightNormalized);
        } catch (Throwable) {
            return null;
        }

        $isSynchronous = $preflightPair->providerDriver->submitsSynchronously();

        $newAttempt = null;

        DB::transaction(function () use ($failedAttempt, $request, $canonicalModel, $requestPayload, $preflightNormalized, $nextCandidate, $isSynchronous, &$newAttempt): void {
            $lockedRequest = ImageGenerationRequestRecord::query()
                ->whereKey($request->getKey())
                ->lockForUpdate()
                ->first();

            $lockedAttempt = ImageGenerationAttemptRecord::query()
                ->whereKey($failedAttempt->getKey())
                ->lockForUpdate()
                ->first();

            if ($lockedRequest === null || $lockedAttempt === null) {
                return;
            }

            $supersededRows = ImageGenerationAttemptRecord::query()
                ->whereKey($lockedAttempt->getKey())
                ->whereNull('superseded_at')
                ->update(['superseded_at' => now()]);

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
            $newAttempt->effective_payload = $preflightNormalized->toArray();
            $newAttempt->status = GenerationStatus::Accepted;
            $newAttempt->routing_score = $nextCandidate['score'] ?? null;
            if ($isSynchronous) {
                $newAttempt->next_poll_at = now()->addSeconds(130);
            }
            $newAttempt->save();

            $lockedRequest->update([
                'callback_token' => $newAttempt->callback_token,
                'current_attempt_id' => (string) $newAttempt->getKey(),
                'provider' => $newAttempt->provider,
                'provider_driver' => $newAttempt->provider_driver,
                'model_driver' => $newAttempt->model_driver,
            ]);
        });

        if ($newAttempt === null) {
            return null;
        }

        $request->refresh();

        if ($isSynchronous) {
            SubmitSynchronousImageGeneration::dispatch((string) $request->getKey(), (string) $newAttempt->getKey());

            return $newAttempt;
        }

        try {
            $submission = $preflightPair->providerDriver->submit($request, $preflightPair->modelDriver, $preflightPayload);

            $this->eventRecorder->recordSubmitAck(
                requestId: (string) $request->getKey(),
                attemptId: (string) $newAttempt->getKey(),
                provider: $nextCandidate['provider'],
                providerRequestId: $submission->providerRequestId,
                providerJobId: $submission->providerJobId,
                payload: $submission->meta,
            );

            return $this->handleSubmissionResult($request, $newAttempt, $preflightPair, $submission);
        } catch (ProviderTransportException|ProviderResponseException $e) {
            $this->eventRecorder->recordSubmitError(
                requestId: (string) $request->getKey(),
                attemptId: (string) $newAttempt->getKey(),
                provider: $nextCandidate['provider'],
                providerRequestId: null,
                providerJobId: null,
                httpStatus: $e instanceof ProviderResponseException ? $e->statusCode : 0,
                payload: $e->meta,
            );

            $failure = ErrorNormalizer::fromException($e);

            $newAttempt->update([
                'status' => GenerationStatus::Failed->value,
                'completed_at' => now(),
                'error_payload' => [
                    'code' => $failure->code,
                    'message' => $failure->message,
                    'meta' => $failure->meta,
                ],
            ]);

            $freshAttempt = $newAttempt->fresh() ?? $newAttempt;
            $nextAttempt = $this->executeFallback($freshAttempt);
            if ($nextAttempt === null) {
                $this->resultFinalizer->finalizeRequestFromAttempt($request->fresh() ?? $request, $freshAttempt);
            }

            return $nextAttempt;
        }
    }

    private function handleSubmissionResult(
        ImageGenerationRequestRecord $request,
        ImageGenerationAttemptRecord $attempt,
        $pair,
        ProviderSubmissionResultData $submission,
    ): ?ImageGenerationAttemptRecord {
        if ($submission->status === GenerationStatus::Succeeded) {
            $rawResponse = $submission->meta['raw_response'] ?? null;
            if (is_array($rawResponse)) {
                $lifecycle = $pair->modelDriver->interpretLifecyclePayload($rawResponse, $request);

                if ($lifecycle->status->isTerminal()) {
                    $attempt = $this->resultFinalizer->finalizeAttempt($attempt, $lifecycle);
                    $this->resultFinalizer->finalizeRequestFromAttempt($request, $attempt->fresh() ?? $attempt);
                } else {
                    ImageGenerationAttemptRecord::query()
                        ->whereKey($attempt->getKey())
                        ->whereNotIn('status', ['succeeded', 'failed', 'cancelled'])
                        ->update([
                            'provider_request_id' => $submission->providerRequestId,
                            'provider_job_id' => $submission->providerJobId,
                            'submitted_at' => now(),
                            'status' => $lifecycle->status->value,
                            'next_poll_at' => now()->addSeconds(60),
                        ]);
                    $freshAttempt = $attempt->fresh() ?? $attempt;
                    $this->stateTransitionService->projectAttemptToRequest($request, $freshAttempt);
                }
            }

            return $attempt;
        }

        if ($submission->status === GenerationStatus::Failed) {
            $failure = ErrorNormalizer::fromFailedSubmission($submission);

            $lifecycle = new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: $failure,
            );
            $attempt = $this->resultFinalizer->finalizeAttempt($attempt, $lifecycle);

            $nextAttempt = $this->executeFallback($attempt->fresh() ?? $attempt);
            if ($nextAttempt === null) {
                $this->resultFinalizer->finalizeRequestFromAttempt($request->fresh() ?? $request, $attempt->fresh() ?? $attempt);
            }

            return $nextAttempt;
        }

        $attempt = $this->stateTransitionService->applyAttemptSubmission($attempt, $submission);
        $this->stateTransitionService->projectAttemptToRequest($request, $attempt->fresh() ?? $attempt);

        return $attempt;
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
