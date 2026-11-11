<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Vertex;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Providers\Vertex\Images\AbstractVertexImageModelDriver;
use App\Services\AI\Providers\Vertex\Images\NanoBanana2;
use App\Services\AI\Providers\Vertex\Images\NanoBananaPro;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Request;

final class VertexProviderDriver extends AbstractProviderDriver
{
    public function key(): string
    {
        return 'vertex';
    }

    /**
     * @return array<string, class-string<AbstractModelDriver>>
     */
    public function models(): array
    {
        return [
            'vertex/google/nano-banana-2' => NanoBanana2::class,
            'vertex/google/nano-banana-pro' => NanoBananaPro::class,
        ];
    }

    public function submit(
        ImageGenerationRequestRecord $record,
        AbstractModelDriver $modelDriver,
        array $payload,
    ): ProviderSubmissionResultData {
        $this->assertReadyForSubmission();

        if (! $modelDriver instanceof AbstractVertexImageModelDriver) {
            throw new ProviderTransportException(
                'Model driver must be a Vertex image model driver.',
                ['driver_class' => $modelDriver::class],
            );
        }

        $this->validateConfig();

        $path = $this->buildPath($modelDriver::upstreamModel());

        try {
            $response = $this->pendingRequest()->post($path, $payload);
        } catch (ConnectionException $e) {
            $sanitizedMessage = $this->sanitizeUrlFromMessage($e->getMessage());

            logger()->warning('Vertex generateContent request failed', [
                'error_hash' => hash('sha256', $sanitizedMessage),
            ]);

            throw new ProviderTransportException(
                'Vertex generateContent request failed.',
                ['error_hash' => hash('sha256', $sanitizedMessage)],
            );
        }

        if (! $response->successful()) {
            $errorPayload = $response->json() ?? [];
            $upstreamCode = $errorPayload['error']['code'] ?? null;
            $upstreamMessage = $errorPayload['error']['message']
                ?? $errorPayload['error']['status']
                ?? null;

            logger()->warning('Vertex generateContent upstream error', [
                'http_status' => $response->status(),
                'upstream_code' => $upstreamCode,
                'error_hash' => is_string($upstreamMessage) ? hash('sha256', $upstreamMessage) : null,
            ]);

            throw new ProviderResponseException(
                'Vertex generateContent returned status '.$response->status(),
                statusCode: $response->status(),
                meta: [
                    'error_type' => $upstreamCode,
                    'raw_response' => $response->json() ?? [],
                ],
            );
        }

        $data = $response->json();

        if (! is_array($data) || $data === []) {
            logger()->warning('Vertex returned unusable 2xx response', [
                'http_status' => $response->status(),
                'data_type' => gettype($data),
                'body_hash' => hash('sha256', $response->body()),
            ]);

            return new ProviderSubmissionResultData(
                providerRequestId: null,
                providerJobId: null,
                status: GenerationStatus::Failed,
                meta: [
                    'failure_code' => 'vertex_unusable_response',
                    'failure_message' => 'Vertex returned a response with no usable data.',
                    ...(is_array($data) ? ['raw_response' => $data] : [
                        'raw_body_hash' => hash('sha256', (string) $response->body()),
                        'raw_body_size' => strlen((string) $response->body()),
                    ]),
                ],
            );
        }

        return new ProviderSubmissionResultData(
            providerRequestId: null,
            providerJobId: null,
            status: GenerationStatus::Succeeded,
            meta: [
                'raw_response' => $data,
            ],
        );
    }

    public function verifyWebhook(Request $request): void
    {
        throw new ProviderResponseException(
            'Vertex provider does not support webhooks.',
            statusCode: 405,
        );
    }

    public function parseWebhook(Request $request): ProviderWebhookEnvelopeData
    {
        return new ProviderWebhookEnvelopeData(
            providerEventId: null,
            providerRequestId: null,
            providerJobId: null,
            callbackToken: null,
            payload: [],
        );
    }

    public function submitsSynchronously(): bool
    {
        return true;
    }

    public function poll(ImageGenerationRequestRecord $record): ProviderWebhookEnvelopeData
    {
        return new ProviderWebhookEnvelopeData(
            providerEventId: null,
            providerRequestId: null,
            providerJobId: null,
            callbackToken: null,
            payload: [],
        );
    }

    protected function pendingRequest(): PendingRequest
    {
        return $this->http
            ->baseUrl($this->baseUrl())
            ->acceptJson()
            ->asJson()
            ->timeout(120)
            ->withOptions(['expect' => false]);
    }

    private function baseUrl(): string
    {
        return 'https://aiplatform.googleapis.com/v1';
    }

    private function buildPath(string $upstreamModel): string
    {
        $apiKey = config('services.vertex.api_key');

        return "/publishers/google/models/{$upstreamModel}:generateContent?key=".urlencode($apiKey !== null ? $apiKey : '');
    }

    private function sanitizeUrlFromMessage(string $rawMessage): string
    {
        $apiKey = config('services.vertex.api_key');

        if (is_string($apiKey) && $apiKey !== '' && $apiKey !== '0') {
            $rawMessage = str_replace(
                ['?key='.urlencode($apiKey), '?key='.$apiKey],
                '?key=[REDACTED]',
                $rawMessage,
            );
        }

        return $rawMessage;
    }

    private function validateConfig(): void
    {
        $apiKey = config('services.vertex.api_key');

        if ($apiKey === null || $apiKey === '' || $apiKey === '0') {
            throw new ProviderTransportException(
                'Vertex AI API key is not configured. Set VERTEX_AI_API_KEY.',
                ['config_key' => 'services.vertex.api_key'],
            );
        }
    }
}
