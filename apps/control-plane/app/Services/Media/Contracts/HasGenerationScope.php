<?php

declare(strict_types=1);

namespace App\Services\Media\Contracts;

interface HasGenerationScope
{
    public function generationScope(): string;
}
