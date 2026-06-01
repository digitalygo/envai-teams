<?php

declare(strict_types=1);

namespace App\Services\AI\Lifecycle;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\LifecycleUpdateData;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Data\Responses\NormalizedFailureData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Routing\ImageRouter;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Throwable;

final class FallbackOrchestrator
{
    private const int MAX_ATTEMPTS_PER_REQUEST = 5;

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
        'submission_failure',
        'polling_unexpected_response',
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
        'provider_401',
        'provider_402',
        'provider_403',
        'provider_404',
        'provider_413',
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
        if ($e instanceof ProviderTransportException) {
            return 'provider_transport_error';
        }

        return match (true) {
            $e->statusCode === 408 => 'provider_timeout',
            $e->statusCode === 429 => 'provider_429',
            $e->statusCode >= 500 => 'provider_5xx',
            $e->statusCode >= 400 => 'provider_4xx',
            default => 'provider_unknown_error',
        };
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

        $dto = $this->buildDtoFromPayload($canonicalModel, $requestPayload, $effectivePayload, $allowedProviders);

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

        $newAttempt = null;

        DB::transaction(function () use ($failedAttempt, $request, $canonicalModel, $requestPayload, $preflightNormalized, $nextCandidate, &$newAttempt): void {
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

        try {
            $submission = $preflightPair->providerDriver->submit($request, $preflightPair->modelDriver, $preflightPayload);

            return $this->handleSubmissionResult($request, $newAttempt, $preflightPair, $submission);
        } catch (ProviderTransportException|ProviderResponseException $e) {
            $failureCode = $this->classifyProviderException($e);
            $failureMessage = match ($failureCode) {
                'provider_transport_error' => 'Provider transport error occurred.',
                'provider_timeout' => 'Provider request timed out.',
                'provider_429' => 'Provider rate limit exceeded.',
                'provider_5xx' => 'Provider server error occurred.',
                'provider_4xx' => 'Provider client error occurred.',
                default => 'Provider returned an unexpected error.',
            };

            $newAttempt->update([
                'status' => GenerationStatus::Failed->value,
                'completed_at' => now(),
                'error_payload' => [
                    'code' => $failureCode,
                    'message' => $failureMessage,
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
                $attempt = $this->resultFinalizer->finalizeAttempt($attempt, $lifecycle);
                $this->resultFinalizer->finalizeRequestFromAttempt($request, $attempt->fresh() ?? $attempt);

                return $attempt;
            }
        }

        if ($submission->status === GenerationStatus::Failed) {
            $lifecycle = new LifecycleUpdateData(
                status: GenerationStatus::Failed,
                failure: new NormalizedFailureData(
                    code: $submission->meta['failure_code'] ?? 'fallback_submission_failure',
                    message: $submission->meta['failure_message'] ?? 'Fallback submission failed.',
                    meta: [],
                ),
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
     * @param  array<string, mixed>  $requestPayload
     * @param  array<string, mixed>  $effectivePayload
     * @param  list<string>|null  $providers
     */
    private function buildDtoFromPayload(
        string $canonicalModel,
        array $requestPayload,
        array $effectivePayload,
        ?array $providers,
    ): ImageGenerationRequestData {
        $dimensions = null;
        if (isset($effectivePayload['dimensions']) && is_array($effectivePayload['dimensions'])) {
            $dimensions = new ImageDimensionsData(
                width: (int) ($effectivePayload['dimensions']['width'] ?? 0),
                height: (int) ($effectivePayload['dimensions']['height'] ?? 0),
            );
        }

        $inputImages = null;
        $rawImages = $effectivePayload['input_images'] ?? $requestPayload['input_images'] ?? null;
        if (is_array($rawImages) && $rawImages !== []) {
            $inputImages = [];
            foreach ($rawImages as $img) {
                if (! is_array($img)) {
                    continue;
                }

                $typeStr = (string) ($img['type'] ?? 'url');
                $type = InputImageType::tryFrom($typeStr) ?? InputImageType::Url;

                $inputImages[] = new InputImageData(
                    type: $type,
                    payload: (string) ($img['payload'] ?? ''),
                    reference: isset($img['reference']) ? (string) $img['reference'] : null,
                    mimeType: isset($img['mime_type']) ? (string) $img['mime_type'] : null,
                );
            }
        }

        return new ImageGenerationRequestData(
            model: $canonicalModel,
            prompt: $effectivePayload['prompt'] ?? ($requestPayload['prompt'] ?? ''),
            webhookUrl: $requestPayload['webhook_url'] ?? '',
            inputImages: $inputImages,
            resolution: $effectivePayload['resolution'] ?? null,
            dimensions: $dimensions,
            aspectRatio: $effectivePayload['aspect_ratio'] ?? ($requestPayload['aspect_ratio'] ?? null),
            format: $effectivePayload['format'] ?? ($requestPayload['format'] ?? null),
            quality: isset($effectivePayload['quality']) ? (int) $effectivePayload['quality'] : null,
            modelSettings: $effectivePayload['model_settings'] ?? ($requestPayload['model_settings'] ?? null),
            providers: $providers,
        );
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
