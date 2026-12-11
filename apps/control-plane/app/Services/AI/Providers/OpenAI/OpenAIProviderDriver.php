<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\OpenAI;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Providers\OpenAI\Images\AbstractOpenAIImageModelDriver;
use App\Services\AI\Providers\OpenAI\Images\GptImage15;
use App\Services\AI\Providers\OpenAI\Images\GptImage2;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Request;

final class OpenAIProviderDriver extends AbstractProviderDriver
{
    public function key(): string
    {
        return 'openai';
    }

    /**
     * @return array<string, class-string<AbstractModelDriver>>
     */
    public function models(): array
    {
        return [
            'openai/openai/gpt-image-2' => GptImage2::class,
            'openai/openai/gpt-image-1.5' => GptImage15::class,
        ];
    }

    public function submit(
        ImageGenerationRequestRecord $record,
        AbstractModelDriver $modelDriver,
        array $payload,
    ): ProviderSubmissionResultData {
        $this->assertReadyForSubmission();

        if (! $modelDriver instanceof AbstractOpenAIImageModelDriver) {
            throw new ProviderTransportException(
                'Model driver must be an OpenAI image model driver.',
                ['driver_class' => $modelDriver::class],
            );
        }

        $this->validateConfig();

        $endpoint = isset($payload['images']) ? 'edits' : 'generations';

        $path = "/v1/images/{$endpoint}";

        try {
            $response = $this->pendingRequest()->post($path, $payload);
        } catch (ConnectionException $e) {
            $sanitizedMessage = $this->sanitizeUrlFromMessage($e->getMessage());

            logger()->warning('OpenAI image request failed', [
                'error_hash' => hash('sha256', $sanitizedMessage),
            ]);

            throw new ProviderTransportException(
                'OpenAI image request failed.',
                ['error_hash' => hash('sha256', $sanitizedMessage)],
            );
        }

        if (! $response->successful()) {
            $errorPayload = $response->json() ?? [];
            $errorData = $errorPayload['error'] ?? [];
            $upstreamCode = is_array($errorData) ? ($errorData['code'] ?? null) : null;
            $upstreamMessage = is_array($errorData) ? ($errorData['message'] ?? null) : null;

            logger()->warning('OpenAI image upstream error', [
                'http_status' => $response->status(),
                'error_hash' => is_string($upstreamMessage) ? hash('sha256', $upstreamMessage) : (is_string($upstreamCode) ? hash('sha256', $upstreamCode) : null),
            ]);

            throw new ProviderResponseException(
                'OpenAI image request returned status '.$response->status(),
                statusCode: $response->status(),
                meta: [
                    'error_type' => $upstreamCode,
                    'raw_response' => $response->json() ?? [],
                ],
            );
        }

        $data = $response->json();

        if (! is_array($data) || $data === []) {
            logger()->warning('OpenAI returned unusable 2xx response', [
                'http_status' => $response->status(),
                'data_type' => gettype($data),
                'body_hash' => hash('sha256', $response->body()),
            ]);

            return new ProviderSubmissionResultData(
                providerRequestId: null,
                providerJobId: null,
                status: GenerationStatus::Failed,
                meta: [
                    'failure_code' => 'openai_unusable_response',
                    'failure_message' => 'OpenAI returned a response with no usable data.',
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
            'OpenAI provider does not support webhooks.',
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
        $token = config('services.openai.api_key');

        return $this->http
            ->baseUrl($this->baseUrl())
            ->withToken($token !== null ? $token : '', 'Bearer')
            ->acceptJson()
            ->asJson()
            ->timeout(120);
    }

    private function baseUrl(): string
    {
        return config('services.openai.base_url') ?? 'https://api.openai.com';
    }

    private function validateConfig(): void
    {
        $apiKey = config('services.openai.api_key');

        if ($apiKey === null || $apiKey === '' || $apiKey === '0') {
            throw new ProviderTransportException(
                'OpenAI API key is not configured. Set OPENAI_API_KEY.',
                ['config_key' => 'services.openai.api_key'],
            );
        }
    }

    private function sanitizeUrlFromMessage(string $rawMessage): string
    {
        $apiKey = config('services.openai.api_key');

        if (is_string($apiKey) && $apiKey !== '' && $apiKey !== '0') {
            $rawMessage = str_replace($apiKey, '[REDACTED]', $rawMessage);
        }

        return $rawMessage;
    }
}
