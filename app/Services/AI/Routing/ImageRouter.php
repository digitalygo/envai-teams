<?php

declare(strict_types=1);

namespace App\Services\AI\Routing;

use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Exceptions\UnknownModelException;
use App\Services\AI\Helpers\ImageFormatConverter;
use App\Services\AI\ProviderRegistry;
use Illuminate\Validation\ValidationException;

final class ImageRouter
{
    public function __construct(
        private readonly ProviderRegistry $registry,
        private readonly RoutingSnapshotService $snapshotService,
        private readonly ProviderScorer $scorer,
    ) {}

    /**
     * @param  list<string>|null  $providers
     */
    public function route(string $canonicalModel, ?array $providers, ImageGenerationRequestData $request): RoutingDecisionData
    {
        $candidateCodes = $this->registry->getCandidates($canonicalModel);

        $candidates = [];
        foreach ($candidateCodes as $concreteCode) {
            $entry = $this->registry->getModelMap()[$concreteCode] ?? null;
            if ($entry === null) {
                continue;
            }

            $providerKey = $entry['provider'];

            if ($providers !== null && ! in_array($providerKey, $providers, true)) {
                continue;
            }

            $candidates[] = new RoutingCandidateData(
                concreteModel: $concreteCode,
                provider: $providerKey,
                canonicalModel: $canonicalModel,
                providerDriverClass: (string) $this->registry->provider($providerKey)::class,
                modelDriverClass: $entry['modelClass'],
            );
        }

        if ($candidates === []) {
            if ($providers !== null) {
                throw ValidationException::withMessages([
                    'providers' => ['No compatible provider found for the requested model and provider subset.'],
                ]);
            }

            throw new UnknownModelException($canonicalModel);
        }

        $compatible = [];
        foreach ($candidates as $candidate) {
            if ($this->isCandidateCompatible($candidate, $request)) {
                $compatible[] = $candidate;
            }
        }

        if ($compatible === []) {
            throw ValidationException::withMessages([
                'model' => ['No compatible provider found for the requested model and parameters.'],
            ]);
        }

        $eligible = $this->filterByCircuitBreaker($compatible, $canonicalModel);

        if (count($eligible) === 1) {
            $chosen = $eligible[0];
            $fallback = [];

            return new RoutingDecisionData(
                concreteModel: $chosen->concreteModel,
                provider: $chosen->provider,
                canonicalModel: $canonicalModel,
                providerDriverClass: $chosen->providerDriverClass,
                modelDriverClass: $chosen->modelDriverClass,
                score: 1.0,
                snapshot: null,
                fallbackChain: $fallback,
                strategy: 'direct',
            );
        }

        $snapshot = $this->snapshotService->getSnapshot($canonicalModel);
        $scored = $this->scoreCandidates($eligible, $canonicalModel, $snapshot);

        usort($scored, function (array $a, array $b): int {
            $cmp = $b['score'] <=> $a['score'];
            if ($cmp !== 0) {
                return $cmp;
            }

            return $a['candidate']->provider <=> $b['candidate']->provider;
        });

        $chosen = $scored[0];
        $fallback = array_slice($scored, 1);

        $fallbackCandidates = [];
        foreach ($fallback as $fb) {
            $fallbackCandidates[] = $fb['candidate'];
        }

        return new RoutingDecisionData(
            concreteModel: $chosen['candidate']->concreteModel,
            provider: $chosen['candidate']->provider,
            canonicalModel: $canonicalModel,
            providerDriverClass: $chosen['candidate']->providerDriverClass,
            modelDriverClass: $chosen['candidate']->modelDriverClass,
            score: $chosen['score'],
            snapshot: $snapshot,
            fallbackChain: $fallbackCandidates,
            strategy: 'scored',
        );
    }

    private function isCandidateCompatible(RoutingCandidateData $candidate, ImageGenerationRequestData $request): bool
    {
        $modelClass = $candidate->modelDriverClass;

        try {
            $modelDriver = app($modelClass);
        } catch (\Throwable) {
            return false;
        }

        $supportedFields = $modelDriver->supportedFields();

        $canonicalFieldsToCheck = [
            'input_images' => $request->inputImages,
            'dimensions' => $request->dimensions,
            'resolution' => $request->resolution,
            'aspect_ratio' => $request->aspectRatio,
            'format' => $request->format,
            'quality' => $request->quality,
        ];

        foreach ($canonicalFieldsToCheck as $field => $value) {
            if ($value === null) {
                continue;
            }

            if ($field === 'format' && in_array($value, ImageFormatConverter::SUPPORTED_RASTER_FORMATS, true)) {
                continue;
            }

            if (! in_array($field, $supportedFields, true)) {
                return false;
            }
        }

        $requiredFields = $modelDriver->requiredFields();

        foreach ($requiredFields as $field) {
            $requestValue = $canonicalFieldsToCheck[$field] ?? null;
            if ($requestValue === null || $requestValue === '' || $requestValue === '0' || $requestValue === []) {
                return false;
            }
        }

        return true;
    }

    /**
     * @param  RoutingCandidateData[]  $candidates
     * @return RoutingCandidateData[]
     */
    private function filterByCircuitBreaker(array $candidates, string $canonicalModel): array
    {
        $snapshot = $this->snapshotService->getSnapshot($canonicalModel);

        $eligible = [];
        $openCircuit = [];

        foreach ($candidates as $candidate) {
            $providerMetrics = $snapshot[$candidate->provider] ?? null;

            if ($providerMetrics === null) {
                $eligible[] = $candidate;

                continue;
            }

            $breakerOpen = false;

            if ($providerMetrics['consecutive_transient_failures'] >= 5) {
                $breakerOpen = true;
            }

            if ($providerMetrics['sample_count'] >= 10) {
                $successRate = $providerMetrics['sample_count'] > 0
                    ? $providerMetrics['success_count'] / $providerMetrics['sample_count']
                    : 1.0;

                if ($successRate < 0.80) {
                    $breakerOpen = true;
                }
            }

            if ($breakerOpen) {
                $openCircuit[] = $candidate;

                continue;
            }

            $eligible[] = $candidate;
        }

        if ($eligible === [] && $openCircuit !== []) {
            return $openCircuit;
        }

        return $eligible;
    }

    /**
     * @param  RoutingCandidateData[]  $candidates
     * @param  array<string, array{success_count: int, failure_count: int, sample_count: int, recent_latency_ms: float|null, total_successes: int, total_failures: int}>  $snapshot
     * @return array<int, array{candidate: RoutingCandidateData, score: float}>
     */
    private function scoreCandidates(array $candidates, string $canonicalModel, array $snapshot): array
    {
        $scored = [];

        foreach ($candidates as $candidate) {
            $metrics = $snapshot[$candidate->provider] ?? [
                'success_count' => 0,
                'failure_count' => 0,
                'sample_count' => 0,
                'recent_latency_ms' => null,
                'total_successes' => 0,
                'total_failures' => 0,
            ];

            $score = $this->scorer->computeScore($metrics);

            $scored[] = [
                'candidate' => $candidate,
                'score' => $score,
            ];
        }

        return $scored;
    }
}
