<?php

declare(strict_types=1);

namespace Tests\Support;

use App\Services\AI\Helpers\DnsResolver;

final class FakeDnsResolver implements DnsResolver
{
    public array $queries = [];

    public function __construct(public array $addresses = ['example.com' => ['93.184.216.34']]) {}

    public function resolve(string $host): array
    {
        $this->queries[] = $host;

        return $this->addresses[strtolower(rtrim($host, '.'))] ?? [];
    }
}
