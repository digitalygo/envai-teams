<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

interface DnsResolver
{
    public function resolve(string $host): array;
}
