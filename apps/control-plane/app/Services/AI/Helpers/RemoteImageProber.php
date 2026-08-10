<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

use Illuminate\Http\Client\Factory;

final class RemoteImageProber
{
    private const MAX_BYTES = 2 * 1024 * 1024;

    private const TIMEOUT_SECONDS = 10;

    private const CONNECT_TIMEOUT_SECONDS = 5;

    public function __construct(
        private readonly Factory $http,
    ) {}

    /**
     * @return array{int, int}|null [width, height] or null on failure
     */
    public function probe(string $url): ?array
    {
        $scheme = parse_url($url, PHP_URL_SCHEME);

        if (! in_array($scheme, ['http', 'https'], true)) {
            return null;
        }

        try {
            if (! $this->isHostSafe($url)) {
                return null;
            }
        } catch (\Throwable) {
            return null;
        }

        try {
            $response = $this->http
                ->withOptions([
                    'timeout' => self::TIMEOUT_SECONDS,
                    'allow_redirects' => false,
                    'connect_timeout' => self::CONNECT_TIMEOUT_SECONDS,
                ])
                ->withHeaders([
                    'Accept' => 'image/*',
                ])
                ->get($url);
        } catch (\Throwable) {
            return null;
        }

        if (! $response->successful()) {
            return null;
        }

        $contentType = $response->header('Content-Type');
        if (! is_string($contentType) || ! str_starts_with($contentType, 'image/')) {
            return null;
        }

        $body = $response->body();
        $bodyLength = strlen($body);

        if ($bodyLength === 0 || $bodyLength > self::MAX_BYTES) {
            return null;
        }

        $info = @getimagesizefromstring($body);
        if ($info === false || ! isset($info[0], $info[1]) || $info[0] === 0 || $info[1] === 0) {
            return null;
        }

        return [(int) $info[0], (int) $info[1]];
    }

    private function isHostSafe(string $url): bool
    {
        $host = parse_url($url, PHP_URL_HOST);
        if (! is_string($host) || $host === '' || $host === '0') {
            return false;
        }

        $ips = gethostbynamel($host);
        if ($ips === false) {
            return false;
        }

        $aaaaRecords = dns_get_record($host, DNS_AAAA);
        if ($aaaaRecords !== false) {
            foreach ($aaaaRecords as $rr) {
                if (isset($rr['ipv6'])) {
                    $ips[] = $rr['ipv6'];
                }
            }
        }

        if ($ips === []) {
            return false;
        }

        foreach ($ips as $ip) {
            if ($this->isDeniedIp($ip)) {
                return false;
            }
        }

        return true;
    }

    private function isDeniedIp(string $ip): bool
    {
        if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            return $this->isDeniedIpv4($ip);
        }

        if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
            return $this->isDeniedIpv6($ip);
        }

        return true;
    }

    private function isDeniedIpv4(string $ip): bool
    {
        $long = ip2long($ip);
        if ($long === false) {
            return true;
        }

        if (($long & 0xFF000000) === 0x7F000000) {
            return true;
        }
        if (($long & 0xFF000000) === 0x0A000000) {
            return true;
        }
        if (($long & 0xFFF00000) === 0xAC100000) {
            return true;
        }
        if (($long & 0xFFFF0000) === 0xC0A80000) {
            return true;
        }
        if (($long & 0xFFFF0000) === 0xA9FE0000) {
            return true;
        }
        if (($long & 0xFF000000) === 0x00000000) {
            return true;
        }
        if (($long & 0xF0000000) === 0xE0000000) {
            return true;
        }
        if (($long & 0xF0000000) === 0xF0000000) {
            return true;
        }

        return false;
    }

    private function isDeniedIpv6(string $ip): bool
    {
        $bin = inet_pton($ip);
        if ($bin === false) {
            return true;
        }

        if ($ip === '::1' || $ip === '::') {
            return true;
        }

        $firstTwo = (ord($bin[0]) << 8) | ord($bin[1]);
        if (($firstTwo & 0xFFC0) === 0xFE80) {
            return true;
        }

        if ((ord($bin[0]) & 0xFE) === 0xFC) {
            return true;
        }

        if (ord($bin[0]) === 0xFF) {
            return true;
        }

        return false;
    }
}
