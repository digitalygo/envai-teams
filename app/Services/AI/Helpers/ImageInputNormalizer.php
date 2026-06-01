<?php

declare(strict_types=1);

namespace App\Services\AI\Helpers;

use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\ProviderResponseException;
use Illuminate\Http\Client\Factory;

final class ImageInputNormalizer
{
    private const int MAX_FETCH_BYTES = 10 * 1024 * 1024;

    private const int FETCH_TIMEOUT_SECONDS = 10;

    private const int FETCH_CONNECT_TIMEOUT_SECONDS = 5;

    public function __construct(
        private readonly Factory $http,
        private readonly DnsPinner $dnsPinner = new HostDnsPinner,
    ) {}

    /**
     * @param  InputImageData[]  $images
     * @return array<int, string>
     */
    public function toUriArray(array $images): array
    {
        return array_map(function (InputImageData $image): string {
            if ($image->type->value === 'url') {
                return $image->payload;
            }

            if ($image->type->value === 'base64') {
                if (str_starts_with($image->payload, 'data:')) {
                    return $image->payload;
                }

                $mime = $image->mimeType ?? 'image/png';

                return "data:{$mime};base64,{$image->payload}";
            }

            return $image->payload;
        }, $images);
    }

    /**
     * @param  InputImageData[]  $images
     */
    public function firstUri(array $images): ?string
    {
        if (empty($images)) {
            return null;
        }

        return $this->toUriArray([$images[0]])[0];
    }

    /**
     * @param  InputImageData[]|null  $images
     * @return array<int, string>
     */
    public function normalizeForProvider(?array $images, bool $singleImage): ?array
    {
        if ($images === null || $images === []) {
            return $singleImage ? null : [];
        }

        if ($singleImage) {
            return [$this->firstUri($images)];
        }

        return $this->toUriArray($images);
    }

    /**
     * Convert all input images to data URIs, fetching URL images through strict
     * Envai-controlled egress. Fails closed on any fetch or validation failure.
     *
     * @param  InputImageData[]  $images
     * @return array<int, string>
     *
     * @throws ProviderResponseException
     */
    public function toDataUriArray(array $images): array
    {
        return array_map(function (InputImageData $image): string {
            if ($image->type === InputImageType::Url) {
                return $this->fetchUrlAsDataUri($image->payload);
            }

            if ($image->type === InputImageType::Base64) {
                if (str_starts_with($image->payload, 'data:')) {
                    return $image->payload;
                }

                $mime = $image->mimeType ?? 'image/png';

                return "data:{$mime};base64,{$image->payload}";
            }

            return $image->payload;
        }, $images);
    }

    /**
     * @return array{timeout: int, allow_redirects: false, connect_timeout: int, curl?: array<int, mixed>}
     */
    private function buildHttpOptions(string $url): array
    {
        $options = [
            'timeout' => self::FETCH_TIMEOUT_SECONDS,
            'allow_redirects' => false,
            'connect_timeout' => self::FETCH_CONNECT_TIMEOUT_SECONDS,
        ];

        if ($this->hostIsLiteralIp($url)) {
            return $options;
        }

        $resolvedIp = $this->dnsPinner->resolveSafeIp($url);
        if ($resolvedIp === null) {
            throw new ProviderResponseException(
                'Input image URL failed DNS pinning validation.',
                meta: ['url' => $url],
            );
        }

        $host = parse_url($url, PHP_URL_HOST);
        if (! is_string($host) || $host === '' || $host === '0') {
            return $options;
        }

        $port = (int) (parse_url($url, PHP_URL_PORT) ?? $this->defaultPort($url));

        $resolveAddr = filter_var($resolvedIp, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6)
            ? "[{$resolvedIp}]"
            : $resolvedIp;

        $options['curl'] = [
            \CURLOPT_RESOLVE => ["{$host}:{$port}:{$resolveAddr}"],
        ];

        return $options;
    }

    private function hostIsLiteralIp(string $url): bool
    {
        $host = parse_url($url, PHP_URL_HOST);
        if (! is_string($host) || $host === '' || $host === '0') {
            return false;
        }

        if (filter_var($host, FILTER_VALIDATE_IP, FILTER_FLAG_IPV4)) {
            return true;
        }

        $stripped = $host;
        if (str_starts_with($host, '[') && str_ends_with($host, ']')) {
            $stripped = substr($host, 1, -1);
        }

        return filter_var($stripped, FILTER_VALIDATE_IP, FILTER_FLAG_IPV6) !== false;
    }

    private function defaultPort(string $url): int
    {
        $scheme = parse_url($url, PHP_URL_SCHEME);

        return $scheme === 'http' ? 80 : 443;
    }

    /**
     * @throws ProviderResponseException
     */
    private function fetchUrlAsDataUri(string $url): string
    {
        if (! HostDnsValidator::isHostSafe($url)) {
            throw new ProviderResponseException(
                'Input image URL failed safety validation.',
                meta: ['url' => $url],
            );
        }

        $options = $this->buildHttpOptions($url);

        try {
            $response = $this->http
                ->withOptions($options)
                ->withHeaders(['Accept' => 'image/*'])
                ->get($url);
        } catch (\Throwable $e) {
            throw new ProviderResponseException(
                'Failed to fetch input image URL.',
                meta: ['url' => $url, 'error' => $e->getMessage()],
            );
        }

        if (! $response->successful()) {
            throw new ProviderResponseException(
                'Failed to fetch input image URL.',
                meta: ['url' => $url, 'http_status' => $response->status()],
            );
        }

        $contentType = $response->header('Content-Type');
        if (! is_string($contentType) || ! str_starts_with($contentType, 'image/')) {
            throw new ProviderResponseException(
                'Input image URL returned non-image content.',
                meta: ['url' => $url, 'content_type' => $contentType ?? 'missing'],
            );
        }

        $body = $response->body();
        $bodyLength = strlen($body);

        if ($bodyLength === 0) {
            throw new ProviderResponseException(
                'Input image URL returned empty body.',
                meta: ['url' => $url],
            );
        }

        if ($bodyLength > self::MAX_FETCH_BYTES) {
            throw new ProviderResponseException(
                'Input image exceeds maximum allowed size.',
                meta: ['url' => $url, 'size' => $bodyLength],
            );
        }

        $info = @getimagesizefromstring($body);
        if ($info === false || ! isset($info[0], $info[1]) || $info[0] === 0 || $info[1] === 0) {
            throw new ProviderResponseException(
                'Input image URL returned invalid image data.',
                meta: ['url' => $url],
            );
        }

        return "data:{$contentType};base64,".base64_encode($body);
    }
}
