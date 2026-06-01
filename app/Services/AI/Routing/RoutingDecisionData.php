<?php

declare(strict_types=1);

namespace App\Services\AI\Routing;

final readonly class RoutingDecisionData
{
    public function __construct(
        public string $concreteModel,
        public string $provider,
        public string $canonicalModel,
        public string $providerDriverClass,
        public string $modelDriverClass,
        public float $score,
        public ?array $snapshot,
        /** @var list<RoutingCandidateData> */
        public array $fallbackChain,
        public string $strategy,
    ) {}
}
