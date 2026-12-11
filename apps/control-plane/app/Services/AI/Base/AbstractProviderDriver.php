<?php

declare(strict_types=1);

namespace App\Services\AI\Base;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\ProviderReadinessService;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Request;

abstract class AbstractProviderDriver
{
    public function __construct(
        protected Factory $http,
    ) {}

    abstract public function key(): string;

    /**
     * @return array<string, class-string<AbstractModelDriver>>
     */
    abstract public function models(): array;

    abstract public function submit(
        ImageGenerationRequestRecord $record,
        AbstractModelDriver $modelDriver,
        array $payload,
    ): ProviderSubmissionResultData;

    abstract public function verifyWebhook(Request $request): void;

    abstract public function parseWebhook(Request $request): ProviderWebhookEnvelopeData;

    abstract public function poll(ImageGenerationRequestRecord $record): ProviderWebhookEnvelopeData;

    abstract protected function pendingRequest(): PendingRequest;

    protected function assertReadyForSubmission(): void
    {
        app(ProviderReadinessService::class)->assertReady($this->key());
    }

    public function submitsSynchronously(): bool
    {
        return false;
    }

    /**
     * @return string[]
     */
    public function authorizedDownloadHosts(): array
    {
        return [];
    }

    protected function downloadPendingRequest(): PendingRequest
    {
        return $this->pendingRequest();
    }

    public function downloadOutput(string $url): string
    {
        $scheme = parse_url($url, PHP_URL_SCHEME);
        $host = parse_url($url, PHP_URL_HOST);

        if ($scheme !== 'https') {
            throw new ProviderTransportException('Artifact download URL must use HTTPS: '.parse_url($url, PHP_URL_HOST));
        }

        if ($host === null || $host === '' || $host === '0') {
            throw new ProviderTransportException('Artifact download URL has no valid host: '.$url);
        }

        $allowedHosts = $this->authorizedDownloadHosts();
        if ($allowedHosts !== []) {
            $host = mb_strtolower($host);

            $allowed = false;
            foreach ($allowedHosts as $allowedHost) {
                $allowedLower = mb_strtolower($allowedHost);
                if ($host === $allowedLower || str_ends_with($host, '.'.$allowedLower)) {
                    $allowed = true;

                    break;
                }
            }

            if (! $allowed) {
                throw new ProviderTransportException("Artifact download host not authorized: {$host}");
            }
        }

        $response = $this->downloadPendingRequest()
            ->withOptions(['allow_redirects' => false])
            ->get($url);

        if (! $response->successful()) {
            throw new ProviderTransportException(
                'Download failed with status '.$response->status().': '.$url,
            );
        }

        $contentType = $response->header('Content-Type');
        if ($contentType === null || ! str_starts_with($contentType, 'image/')) {
            throw new ProviderTransportException(
                "Unacceptable Content-Type for artifact download: {$contentType}",
            );
        }

        $body = $response->body();
        $bodyLength = strlen($body);

        if ($bodyLength === 0) {
            throw new ProviderTransportException('Downloaded artifact body is empty: '.$url);
        }

        if ($bodyLength > 50 * 1024 * 1024) {
            throw new ProviderTransportException(
                'Downloaded artifact exceeds 50 MB limit: '.$bodyLength.' bytes',
            );
        }

        return $body;
    }
}
