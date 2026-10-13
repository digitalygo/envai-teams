<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

class NativeDnsResolver implements DnsResolver
{
    public function resolve(string $host): array
    {
        try {
            $records = $this->lookup($host);
        } catch (\Throwable) {
            return [];
        }

        if ($records === false) {
            return [];
        }

        $addresses = [];
        foreach ($records as $record) {
            $type = $record['type'] ?? null;
            if ($type === 'A') {
                $address = $record['ip'] ?? null;
                $flag = FILTER_FLAG_IPV4;
            } elseif ($type === 'AAAA') {
                $address = $record['ipv6'] ?? null;
                $flag = FILTER_FLAG_IPV6;
            } else {
                continue;
            }

            if (! is_string($address) || ! filter_var($address, FILTER_VALIDATE_IP, $flag)) {
                return [];
            }
            $addresses[] = $address;
        }

        return array_values(array_unique($addresses));
    }

    protected function lookup(string $host): array|false
    {
        return @dns_get_record($host, DNS_A | DNS_AAAA);
    }
}
