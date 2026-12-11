<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BytePlus;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Providers\BytePlus\Images\AbstractBytePlusImageModelDriver;
use App\Services\AI\Providers\BytePlus\Images\Seedream40;
use App\Services\AI\Providers\BytePlus\Images\Seedream45;
use App\Services\AI\Providers\BytePlus\Images\Seedream50Lite;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Request;

final class BytePlusProviderDriver extends AbstractProviderDriver
{
    public function key(): string
    {
        return 'byteplus';
    }

    /**
     * @return array<string, class-string<AbstractModelDriver>>
     */
    public function models(): array
    {
        return [
            'byteplus/seedream/seedream-5-0-lite' => Seedream50Lite::class,
            'byteplus/seedream/seedream-4-5' => Seedream45::class,
            'byteplus/seedream/seedream-4-0' => Seedream40::class,
        ];
    }

    public function submit(
        ImageGenerationRequestRecord $record,
        AbstractModelDriver $modelDriver,
        array $payload,
    ): ProviderSubmissionResultData {
        $this->assertReadyForSubmission();

        if (! $modelDriver instanceof AbstractBytePlusImageModelDriver) {
            throw new ProviderTransportException(
                'Model driver must be a BytePlus image model driver.',
                ['driver_class' => $modelDriver::class],
            );
        }

        $this->validateConfig();

        $path = '/images/generations';

        try {
            $response = $this->pendingRequest()->post($path, $payload);
        } catch (ConnectionException $e) {
            $sanitizedMessage = $this->sanitizeUrlFromMessage($e->getMessage());

            logger()->warning('BytePlus image request failed', [
                'error_hash' => hash('sha256', $sanitizedMessage),
            ]);

            throw new ProviderTransportException(
                'BytePlus image request failed.',
                ['error_hash' => hash('sha256', $sanitizedMessage)],
            );
        }

        if (! $response->successful()) {
            $errorPayload = $response->json() ?? [];
            $errorData = $errorPayload['error'] ?? [];
            $upstreamCode = is_array($errorData) ? ($errorData['code'] ?? null) : null;
            $upstreamMessage = is_array($errorData) ? ($errorData['message'] ?? null) : null;

            logger()->warning('BytePlus image upstream error', [
                'http_status' => $response->status(),
                'error_hash' => is_string($upstreamMessage) ? hash('sha256', $upstreamMessage) : (is_string($upstreamCode) ? hash('sha256', $upstreamCode) : null),
            ]);

            throw new ProviderResponseException(
                'BytePlus image request returned status '.$response->status(),
                statusCode: $response->status(),
                meta: [
                    'error_type' => $upstreamCode,
                    'raw_response' => $response->json() ?? [],
                ],
            );
        }

        $data = $response->json();

        if (! is_array($data) || $data === []) {
            logger()->warning('BytePlus returned unusable 2xx response', [
                'http_status' => $response->status(),
                'data_type' => gettype($data),
                'body_hash' => hash('sha256', $response->body()),
            ]);

            return new ProviderSubmissionResultData(
                providerRequestId: null,
                providerJobId: null,
                status: GenerationStatus::Failed,
                meta: [
                    'failure_code' => 'byteplus_unusable_response',
                    'failure_message' => 'BytePlus returned a response with no usable data.',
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
                'raw_response' => $this->sanitizeResponseForEvents($data),
                '_raw_response_preserved' => $data,
            ],
        );
    }

    public function verifyWebhook(Request $request): void
    {
        throw new ProviderResponseException(
            'BytePlus provider does not support webhooks.',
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
        $token = config('services.byteplus.api_key');

        return $this->http
            ->baseUrl($this->baseUrl())
            ->withToken($token !== null ? $token : '', 'Bearer')
            ->acceptJson()
            ->asJson()
            ->timeout(120);
    }

    private function baseUrl(): string
    {
        return config('services.byteplus.base_url') ?? 'https://ark.ap-southeast.bytepluses.com/api/v3';
    }

    private function validateConfig(): void
    {
        $apiKey = config('services.byteplus.api_key');

        if ($apiKey === null || $apiKey === '' || $apiKey === '0') {
            throw new ProviderTransportException(
                'BytePlus API key is not configured. Set BYTEPLUS_API_KEY.',
                ['config_key' => 'services.byteplus.api_key'],
            );
        }
    }

    private function sanitizeUrlFromMessage(string $rawMessage): string
    {
        $apiKey = config('services.byteplus.api_key');

        if (is_string($apiKey) && $apiKey !== '' && $apiKey !== '0') {
            $rawMessage = str_replace($apiKey, '[REDACTED]', $rawMessage);
        }

        return $rawMessage;
    }

    /**
     * Replace b64_json values in raw response data with non-decoding metadata stubs
     * so the event recorder never decodes or stores full image blobs before model-level size caps.
     *
     * @param  array<string, mixed>  $data
     * @return array<string, mixed>
     */
    private function sanitizeResponseForEvents(array $data): array
    {
        if (! isset($data['data']) || ! is_array($data['data'])) {
            return $data;
        }

        $data['data'] = array_map(function (mixed $item): mixed {
            if (! is_array($item) || ! isset($item['b64_json']) || ! is_string($item['b64_json'])) {
                return $item;
            }

            $b64 = $item['b64_json'];
            $estimatedBytes = (int) floor(strlen($b64) * 3 / 4);

            $item['b64_json'] = [
                '_b64_omitted' => true,
                '_estimated_bytes' => $estimatedBytes,
                '_b64_length' => strlen($b64),
            ];

            return $item;
        }, $data['data']);

        return $data;
    }
}
