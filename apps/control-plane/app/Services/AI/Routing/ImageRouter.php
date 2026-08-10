<?php

declare(strict_types=1);

namespace App\Services\AI\Routing;

use App\Services\AI\Base\AbstractModelDriver;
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

            /** @var class-string<AbstractModelDriver> $modelClass */
            $modelClass = $entry['modelClass'];
            if (! $modelClass::isPubliclyAvailable()) {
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
        $incompatibilityReasons = [];
        foreach ($candidates as $candidate) {
            $reason = $this->checkCandidateCompatibility($candidate, $request);
            if ($reason === null) {
                $compatible[] = $candidate;
            } else {
                $incompatibilityReasons[] = $reason;
            }
        }

        if ($compatible === []) {
            $allUnsupportedFields = [];
            $allMissingRequiredFields = [];
            foreach ($incompatibilityReasons as $reason) {
                foreach ($reason['unsupportedFields'] as $f) {
                    $allUnsupportedFields[] = $f;
                }
                foreach ($reason['missingRequiredFields'] as $f) {
                    $allMissingRequiredFields[] = $f;
                }
            }

            logger()->info('Image router: no compatible candidate found', [
                'canonical_model' => $canonicalModel,
                'present_fields' => [
                    'resolution' => $request->resolution !== null,
                    'dimensions' => $request->dimensions !== null,
                    'aspect_ratio' => $request->aspectRatio !== null,
                    'format' => $request->format !== null,
                    'quality' => $request->quality !== null,
                    'input_images' => $request->inputImages !== null,
                    'input_image' => $request->inputImage !== null,
                    'mask_image' => $request->maskImage !== null,
                    'objects_image' => $request->objectsImage !== null,
                ],
                'candidate_count' => count($candidates),
                'reasons' => $incompatibilityReasons,
            ]);

            $errorKey = $this->resolveCompatibilityErrorKey($allUnsupportedFields, $allMissingRequiredFields);

            throw ValidationException::withMessages([
                $errorKey => ['No compatible provider found for the requested model and parameters.'],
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

    /**
     * @return array{model: string, provider: string, unsupportedFields: list<string>, missingRequiredFields: list<string>}|null
     */
    private function checkCandidateCompatibility(RoutingCandidateData $candidate, ImageGenerationRequestData $request): ?array
    {
        $modelClass = $candidate->modelDriverClass;

        try {
            $modelDriver = app($modelClass);
        } catch (\Throwable) {
            return [
                'model' => $candidate->concreteModel,
                'provider' => $candidate->provider,
                'unsupportedFields' => [],
                'missingRequiredFields' => [],
            ];
        }

        $supportedFields = $modelDriver->supportedFields();

        $canonicalFieldsToCheck = [
            'input_images' => $request->inputImages,
            'input_image' => $request->inputImage,
            'mask_image' => $request->maskImage,
            'objects_image' => $request->objectsImage,
            'dimensions' => $request->dimensions,
            'resolution' => $request->resolution,
            'aspect_ratio' => $request->aspectRatio,
            'format' => $request->format,
            'quality' => $request->quality,
        ];

        $unsupportedFields = [];
        $missingRequiredFields = [];

        foreach ($canonicalFieldsToCheck as $field => $value) {
            if ($value === null) {
                continue;
            }

            if ($field === 'format' && in_array($value, ImageFormatConverter::SUPPORTED_RASTER_FORMATS, true)) {
                continue;
            }

            if (! in_array($field, $supportedFields, true)) {
                $adaptationPath = $modelDriver->deterministicAdaptationPath($field);
                if ($adaptationPath === null) {
                    $unsupportedFields[] = $field;
                }
            }
        }

        $requiredFields = $modelDriver->requiredFields();

        foreach ($requiredFields as $field) {
            $requestValue = $canonicalFieldsToCheck[$field] ?? null;
            if ($requestValue === null || $requestValue === '' || $requestValue === '0' || $requestValue === []) {
                $missingRequiredFields[] = $field;
            }
        }

        if ($unsupportedFields !== [] || $missingRequiredFields !== []) {
            return [
                'model' => $candidate->concreteModel,
                'provider' => $candidate->provider,
                'unsupportedFields' => $unsupportedFields,
                'missingRequiredFields' => $missingRequiredFields,
            ];
        }

        return null;
    }

    /**
     * @param  list<string>  $unsupportedFields
     * @param  list<string>  $missingRequiredFields
     */
    private function resolveCompatibilityErrorKey(array $unsupportedFields, array $missingRequiredFields): string
    {
        if ($unsupportedFields !== [] && $missingRequiredFields === []) {
            $uniqueFields = array_unique($unsupportedFields);
            if (count($uniqueFields) === 1) {
                return reset($uniqueFields);
            }
        }

        if ($unsupportedFields === [] && $missingRequiredFields !== []) {
            $uniqueFields = array_unique($missingRequiredFields);
            if (count($uniqueFields) === 1) {
                return reset($uniqueFields);
            }
        }

        return 'model';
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
