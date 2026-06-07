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
     * Decode a base64 payload, detect the actual MIME type from binary bytes,
     * and validate it against the supported raster set.
     *
     * @return string The verified MIME type (image/png, image/jpeg, image/webp).
     *
     * @throws ProviderResponseException
     */
    public function validateBase64ImageContent(string $base64Payload): string
    {
        $binary = base64_decode($base64Payload, true);
        if ($binary === false || $binary === '') {
            throw new ProviderResponseException(
                'Input image base64 payload could not be decoded.',
                meta: ['field' => 'input_images'],
            );
        }

        $finfo = new \finfo(FILEINFO_MIME_TYPE);
        $actualMime = $finfo->buffer($binary);

        if ($actualMime === false || ! in_array($actualMime, ImageFormatConverter::SUPPORTED_RASTER_MIME_TYPES, true)) {
            throw new ProviderResponseException(
                'Input image has unsupported format. Detected: '.($actualMime !== false ? "'{$actualMime}'" : 'unknown').'. Supported formats: png, jpeg, webp.',
                meta: ['field' => 'input_images', 'detected_mime_type' => $actualMime !== false ? $actualMime : null],
            );
        }

        return $actualMime;
    }

    /**
     * @param  InputImageData[]  $images
     * @return array<int, string>
     */
    public function toUriArray(array $images): array
    {
        return array_map(function (InputImageData $image): string {
            if ($image->type->value === 'url') {
                $this->validateUrlImageContent($image->payload);

                return $image->payload;
            }

            if ($image->type->value === 'base64') {
                if (str_starts_with($image->payload, 'data:')) {
                    $base64Payload = $this->extractBase64FromDataUri($image->payload);
                    $actualMime = $this->validateBase64ImageContent($base64Payload);

                    return "data:{$actualMime};base64,{$base64Payload}";
                }

                $actualMime = $this->validateBase64ImageContent($image->payload);

                return "data:{$actualMime};base64,{$image->payload}";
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
     * @param  InputImageData[]  $images
     *
     * @throws ProviderResponseException
     */
    public function firstDataUri(array $images): ?string
    {
        if (empty($images)) {
            return null;
        }

        return $this->toDataUriArray([$images[0]])[0];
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
     * Envai-controlled egress. Fails closed on any fetch or binary validation
     * failure.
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
                    $base64Payload = $this->extractBase64FromDataUri($image->payload);
                    $actualMime = $this->validateBase64ImageContent($base64Payload);

                    return "data:{$actualMime};base64,{$base64Payload}";
                }

                $actualMime = $this->validateBase64ImageContent($image->payload);

                return "data:{$actualMime};base64,{$image->payload}";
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
     * Fetch a URL image and validate content-type, actual binary format,
     * size, and structural integrity before any provider sees the data.
     *
     * Shared by toDataUriArray (which wraps the result in a data URI) and
     * toUriArray (which preserves the original URL after validation).
     *
     * @return array{body: string, contentType: string}
     *
     * @throws ProviderResponseException
     */
    private function fetchAndValidateUrlImage(string $url): array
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

        if (! in_array($contentType, ImageFormatConverter::SUPPORTED_RASTER_MIME_TYPES, true)) {
            throw new ProviderResponseException(
                "Input image URL has unsupported content type '{$contentType}'. Supported formats: png, jpeg, webp.",
                meta: ['url' => $url, 'content_type' => $contentType],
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

        $finfo = new \finfo(FILEINFO_MIME_TYPE);
        $actualMime = $finfo->buffer($body);

        if ($actualMime === false || ! in_array($actualMime, ImageFormatConverter::SUPPORTED_RASTER_MIME_TYPES, true)) {
            throw new ProviderResponseException(
                'Input image URL has unsupported binary format. Detected: '.($actualMime !== false ? "'{$actualMime}'" : 'unknown').'. Supported formats: png, jpeg, webp.',
                meta: ['url' => $url, 'content_type' => $contentType, 'detected_mime_type' => $actualMime !== false ? $actualMime : null],
            );
        }

        return ['body' => $body, 'contentType' => $actualMime];
    }

    /**
     * Validate a URL image input by fetching and checking the actual binary
     * format before provider dispatch. Keeps the URL as-is for providers that
     * accept raw URLs.
     *
     * @throws ProviderResponseException
     */
    public function validateUrlImageContent(string $url): void
    {
        $this->fetchAndValidateUrlImage($url);
    }

    /**
     * Parse a data URI (data:[<type>][;base64],<data>) and return the raw
     * base64 payload portion.
     *
     * @throws ProviderResponseException
     */
    private function extractBase64FromDataUri(string $dataUri): string
    {
        $commaPos = strpos($dataUri, ',');
        if ($commaPos === false) {
            throw new ProviderResponseException(
                'Input image data URI is malformed.',
                meta: ['field' => 'input_images'],
            );
        }

        $header = substr($dataUri, 0, $commaPos);
        $data = substr($dataUri, $commaPos + 1);

        if (! str_contains($header, ';base64')) {
            throw new ProviderResponseException(
                'Input image data URI is not base64 encoded.',
                meta: ['field' => 'input_images'],
            );
        }

        return $data;
    }

    /**
     * @throws ProviderResponseException
     */
    private function fetchUrlAsDataUri(string $url): string
    {
        ['body' => $body, 'contentType' => $contentType] = $this->fetchAndValidateUrlImage($url);

        return "data:{$contentType};base64,".base64_encode($body);
    }
}
