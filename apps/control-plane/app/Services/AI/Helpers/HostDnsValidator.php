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
        $ips = app(DnsResolver::class)->resolve($host);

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
        $ips = app(DnsResolver::class)->resolve($host);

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
        $packed = inet_pton($ip);
        if ($packed === false || strlen($packed) !== 16) {
            return true;
        }

        return (ord($packed[0]) & 224) !== 32
            || (substr($packed, 0, 2) === "\x20\x01" && (ord($packed[2]) & 254) === 0)
            || substr($packed, 0, 4) === "\x20\x01\x0d\xb8"
            || substr($packed, 0, 2) === "\x20\x02"
            || (substr($packed, 0, 2) === "\x3f\xff" && (ord($packed[2]) & 240) === 0);
    }
}
