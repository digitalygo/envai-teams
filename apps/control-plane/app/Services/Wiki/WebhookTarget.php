<?php

declare(strict_types=1);

namespace App\Services\Wiki;

class WebhookTarget
{
    public function validateUrl(string $url): array
    {
        $parts = parse_url($url);
        if (! is_array($parts) || ($parts['scheme'] ?? null) !== 'https' || empty($parts['host']) || isset($parts['user']) || isset($parts['pass']) || isset($parts['fragment']) || strlen($url) > 4096 || preg_match('/[\x00-\x20\x7f]/', $url)) {
            throw new WikiException('invalid_webhook_url', 422);
        }
        $host = trim($parts['host'], '[]');
        if (strtolower($host) === 'localhost' || str_ends_with(strtolower($host), '.localhost') || str_ends_with(strtolower($host), '.internal') || filter_var($host, FILTER_VALIDATE_IP) && ! $this->publicIp($host)) {
            throw new WikiException('unsafe_webhook_target', 422);
        }

        return $parts;
    }

    public function pinnedOptions(string $url): array
    {
        $parts = $this->validateUrl($url);
        $host = trim($parts['host'], '[]');
        $ips = filter_var($host, FILTER_VALIDATE_IP) ? [$host] : $this->resolve($host);
        if ($ips === []) {
            throw new WikiException('webhook_dns_unavailable', 503);
        }
        foreach ($ips as $ip) {
            if (! $this->publicIp($ip)) {
                throw new WikiException('unsafe_webhook_target', 422);
            }
        }
        $ip = $ips[0];
        $address = str_contains($ip, ':') ? '['.$ip.']' : $ip;

        return ['allow_redirects' => false, 'proxy' => '', 'connect_timeout' => (int) config('wiki.webhooks.connect_timeout', 5), 'timeout' => (int) config('wiki.webhooks.timeout', 15), 'stream' => true, 'read_timeout' => 5, 'curl' => filter_var($host, FILTER_VALIDATE_IP) ? [] : [CURLOPT_RESOLVE => [$host.':'.($parts['port'] ?? 443).':'.$address]]];
    }

    public function publicIp(string $ip): bool
    {
        if (! filter_var($ip, FILTER_VALIDATE_IP, FILTER_FLAG_NO_PRIV_RANGE | FILTER_FLAG_NO_RES_RANGE)) {
            return false;
        }
        $packed = inet_pton($ip);
        if ($packed === false) {
            return false;
        }
        if (strlen($packed) === 16) {
            return (ord($packed[0]) & 224) === 32
                && ! (substr($packed, 0, 2) === "\x20\x01" && (ord($packed[2]) & 254) === 0)
                && substr($packed, 0, 4) !== "\x20\x01\x0d\xb8"
                && substr($packed, 0, 2) !== "\x20\x02"
                && ! (substr($packed, 0, 2) === "\x3f\xff" && (ord($packed[2]) & 240) === 0);
        }
        $number = unpack('N', $packed)[1];

        return ($number & 0xFFC00000) !== 0x64400000 && ($number & 0xFFFE0000) !== 0xC6120000 && ($number & 0xFFFFFF00) !== 0xC0000000 && ($number & 0xFFFFFF00) !== 0xC0000200 && ($number & 0xFFFFFF00) !== 0xC6336400 && ($number & 0xFFFFFF00) !== 0xCB007100 && ($number & 0xF0000000) !== 0xE0000000;
    }

    protected function resolve(string $host): array
    {
        $records = $this->lookup($host);
        if ($records === false) {
            return [];
        }
        $ips = [];
        foreach ($records as $record) {
            if (isset($record['ip'])) {
                $ips[] = $record['ip'];
            }
            if (isset($record['ipv6'])) {
                $ips[] = $record['ipv6'];
            }
        }

        return array_values(array_unique($ips));
    }

    protected function lookup(string $host): array|false
    {
        return dns_get_record($host, DNS_A | DNS_AAAA);
    }
}
