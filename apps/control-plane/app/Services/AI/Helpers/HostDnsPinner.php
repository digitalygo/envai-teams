<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

final readonly class HostDnsPinner implements DnsPinner
{
    public function resolveSafeIp(string $url): ?string
    {
        return HostDnsValidator::resolveSafeIp($url);
    }
}
