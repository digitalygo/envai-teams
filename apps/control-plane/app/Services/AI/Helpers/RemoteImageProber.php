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
            $resolvedIp = HostDnsValidator::resolveSafeIp($url);
            if ($resolvedIp === null) {
                return null;
            }
        } catch (\Throwable) {
            return null;
        }

        $host = trim((string) parse_url($url, PHP_URL_HOST), '[]');
        $port = parse_url($url, PHP_URL_PORT) ?? ($scheme === 'https' ? 443 : 80);
        $address = str_contains($resolvedIp, ':') ? '['.$resolvedIp.']' : $resolvedIp;
        $options = [
            'timeout' => self::TIMEOUT_SECONDS,
            'allow_redirects' => false,
            'connect_timeout' => self::CONNECT_TIMEOUT_SECONDS,
            'proxy' => '',
        ];
        if (! filter_var($host, FILTER_VALIDATE_IP)) {
            $options['curl'] = [CURLOPT_RESOLVE => [$host.':'.$port.':'.$address]];
        }

        try {
            $response = $this->http
                ->withOptions($options)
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
}
