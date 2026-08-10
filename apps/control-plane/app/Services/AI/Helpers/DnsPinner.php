<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

interface DnsPinner
{
    public function resolveSafeIp(string $url): ?string;
}
