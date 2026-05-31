<?php

declare(strict_types=1);

namespace App\Services\AI\Data\Internal;

use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;

final readonly class ResolvedDriverPairData
{
    public function __construct(
        public AbstractProviderDriver $providerDriver,
        public AbstractModelDriver $modelDriver,
    ) {}
}
