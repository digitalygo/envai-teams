<?php

declare(strict_types=1);

namespace App\Services\AI\Routing;

final readonly class RoutingCandidateData
{
    public function __construct(
        public string $concreteModel,
        public string $provider,
        public string $canonicalModel,
        public string $providerDriverClass,
        public string $modelDriverClass,
    ) {}
}
