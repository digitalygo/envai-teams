<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

final class HostDnsValidator
{
    /**
     * @var list<string>
     */
    private const DENIED_HOSTNAME_PATTERNS = [
        '/^metadata\.google\.internal$/i',
        '/^localhost$/i',
    ];

    public static function isHostSafe(string $url): bool
    {
        $host = parse_url($url, PHP_URL_HOST);
        if (! is_string($host) || $host === '' || $host === '0') {
            return false;
        }

        foreach (self::DENIED_HOSTNAME_PATTERNS as $pattern) {
            if (preg_match($pattern, $host)) {
                return false;
            }
        }

        if (filter_var($host, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            return ! self::isDeniedIp($host);
        }

        $ipv6Candidate = $host;
        if (str_starts_with($host, '[') && str_ends_with($host, ']')) {
            $ipv6Candidate = substr($host, 1, -1);
        }

        if (filter_var($ipv6Candidate, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
            return ! self::isDeniedIp($ipv6Candidate);
        }

        return self::isHostnameResolvingToSafe($host);
    }

    /**
     * Resolve the host to a single safe IP, or return null if unsafe or unresolvable.
     * Caller should pin the outbound connection to the returned IP to prevent
     * DNS rebinding between validation and the actual HTTP request.
     */
    public static function resolveSafeIp(string $url): ?string
    {
        $host = parse_url($url, PHP_URL_HOST);
        if (! is_string($host) || $host === '' || $host === '0') {
            return null;
        }

        foreach (self::DENIED_HOSTNAME_PATTERNS as $pattern) {
            if (preg_match($pattern, $host)) {
                return null;
            }
        }

        if (filter_var($host, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            if (self::isDeniedIp($host)) {
                return null;
            }

            return $host;
        }

        $ipv6Candidate = $host;
        if (str_starts_with($host, '[') && str_ends_with($host, ']')) {
            $ipv6Candidate = substr($host, 1, -1);
        }

        if (filter_var($ipv6Candidate, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
            if (self::isDeniedIp($ipv6Candidate)) {
                return null;
            }

            return $ipv6Candidate;
        }

        return self::resolveToFirstSafeIp($host);
    }

    public static function isDeniedIp(string $ip): bool
    {
        if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            return self::isDeniedIpv4($ip);
        }

        if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
            return self::isDeniedIpv6($ip);
        }

        return true;
    }

    private static function isHostnameResolvingToSafe(string $host): bool
    {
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
            if (self::isDeniedIp($ip)) {
                return false;
            }
        }

        return true;
    }

    private static function isDeniedIpv4(string $ip): bool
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
        if (($long & 0xFFC00000) === 0x64400000) {
            return true;
        }
        if (($long & 0xFFFE0000) === 0xC6120000) {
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

    private static function resolveToFirstSafeIp(string $host): ?string
    {
        $ips = gethostbynamel($host);
        if ($ips === false) {
            return null;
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
            return null;
        }

        foreach ($ips as $ip) {
            if (self::isDeniedIp($ip)) {
                return null;
            }
        }

        foreach ($ips as $ip) {
            if (filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)) {
                return $ip;
            }
        }

        return $ips[0];
    }

    private static function isDeniedIpv6(string $ip): bool
    {
        $bin = inet_pton($ip);
        if ($bin === false || strlen($bin) !== 16) {
            return true;
        }

        if ($ip === '::1' || $ip === '::') {
            return true;
        }

        if (self::isIpv4MappedIpv6($bin)) {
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

    private static function isIpv4MappedIpv6(string $bin): bool
    {
        for ($i = 0; $i < 10; $i++) {
            if ($bin[$i] !== "\x00") {
                return false;
            }
        }

        return $bin[10] === "\xFF" && $bin[11] === "\xFF";
    }
}
