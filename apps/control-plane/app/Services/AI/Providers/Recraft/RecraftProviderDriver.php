<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Recraft;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Providers\Recraft\Images\AbstractRecraftImageModelDriver;
use App\Services\AI\Providers\Recraft\Images\RecraftV2;
use App\Services\AI\Providers\Recraft\Images\RecraftV2Vector;
use App\Services\AI\Providers\Recraft\Images\RecraftV3;
use App\Services\AI\Providers\Recraft\Images\RecraftV3Vector;
use App\Services\AI\Providers\Recraft\Images\RecraftV4;
use App\Services\AI\Providers\Recraft\Images\RecraftV41;
use App\Services\AI\Providers\Recraft\Images\RecraftV41Pro;
use App\Services\AI\Providers\Recraft\Images\RecraftV41ProVector;
use App\Services\AI\Providers\Recraft\Images\RecraftV41Utility;
use App\Services\AI\Providers\Recraft\Images\RecraftV41UtilityPro;
use App\Services\AI\Providers\Recraft\Images\RecraftV41UtilityProVector;
use App\Services\AI\Providers\Recraft\Images\RecraftV41UtilityVector;
use App\Services\AI\Providers\Recraft\Images\RecraftV41Vector;
use App\Services\AI\Providers\Recraft\Images\RecraftV4Pro;
use App\Services\AI\Providers\Recraft\Images\RecraftV4ProVector;
use App\Services\AI\Providers\Recraft\Images\RecraftV4Vector;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Request;

final class RecraftProviderDriver extends AbstractProviderDriver
{
    public function key(): string
    {
        return 'recraft';
    }

    /**
     * @return array<string, class-string<AbstractModelDriver>>
     */
    public function models(): array
    {
        return [
            'recraft/recraft-ai/recraft-v4.1' => RecraftV41::class,
            'recraft/recraft-ai/recraft-v4.1-vector' => RecraftV41Vector::class,
            'recraft/recraft-ai/recraft-v4.1-pro' => RecraftV41Pro::class,
            'recraft/recraft-ai/recraft-v4.1-pro-vector' => RecraftV41ProVector::class,
            'recraft/recraft-ai/recraft-v4.1-utility' => RecraftV41Utility::class,
            'recraft/recraft-ai/recraft-v4.1-utility-vector' => RecraftV41UtilityVector::class,
            'recraft/recraft-ai/recraft-v4.1-utility-pro' => RecraftV41UtilityPro::class,
            'recraft/recraft-ai/recraft-v4.1-utility-pro-vector' => RecraftV41UtilityProVector::class,
            'recraft/recraft-ai/recraft-v4' => RecraftV4::class,
            'recraft/recraft-ai/recraft-v4-vector' => RecraftV4Vector::class,
            'recraft/recraft-ai/recraft-v4-pro' => RecraftV4Pro::class,
            'recraft/recraft-ai/recraft-v4-pro-vector' => RecraftV4ProVector::class,
            'recraft/recraft-ai/recraft-v3' => RecraftV3::class,
            'recraft/recraft-ai/recraft-v3-vector' => RecraftV3Vector::class,
            'recraft/recraft-ai/recraft-v2' => RecraftV2::class,
            'recraft/recraft-ai/recraft-v2-vector' => RecraftV2Vector::class,
        ];
    }

    public function submit(
        ImageGenerationRequestRecord $record,
        AbstractModelDriver $modelDriver,
        array $payload,
    ): ProviderSubmissionResultData {
        $this->assertReadyForSubmission();

        if (! $modelDriver instanceof AbstractRecraftImageModelDriver) {
            throw new ProviderTransportException(
                'Model driver must be a Recraft image model driver.',
                ['driver_class' => $modelDriver::class],
            );
        }

        $this->validateConfig();

        $subPath = $modelDriver->isVector() ? 'vector' : 'raster';
        $path = "/v1/images/generations/{$subPath}";

        try {
            $response = $this->pendingRequest()->post($path, $payload);
        } catch (ConnectionException $e) {
            $sanitizedMessage = $this->sanitizeUrlFromMessage($e->getMessage());

            logger()->warning('Recraft image request failed', [
                'error_hash' => hash('sha256', $sanitizedMessage),
            ]);

            throw new ProviderTransportException(
                'Recraft image request failed.',
                ['error_hash' => hash('sha256', $sanitizedMessage)],
            );
        }

        if (! $response->successful()) {
            $errorPayload = $response->json() ?? [];
            $errorMessage = $errorPayload['message'] ?? ($errorPayload['error'] ?? null);

            logger()->warning('Recraft image upstream error', [
                'http_status' => $response->status(),
                'error_hash' => is_string($errorMessage) ? hash('sha256', $errorMessage) : null,
            ]);

            throw new ProviderResponseException(
                'Recraft image request returned status '.$response->status(),
                statusCode: $response->status(),
                meta: [
                    'error_type' => $response->status() >= 500 ? 'recraft_server_error' : 'recraft_client_error',
                    'raw_response' => $response->json() ?? [],
                ],
            );
        }

        $data = $response->json();

        if (! is_array($data) || $data === []) {
            logger()->warning('Recraft returned unusable 2xx response', [
                'http_status' => $response->status(),
                'data_type' => gettype($data),
                'body_hash' => hash('sha256', $response->body()),
            ]);

            return new ProviderSubmissionResultData(
                providerRequestId: null,
                providerJobId: null,
                status: GenerationStatus::Failed,
                meta: [
                    'failure_code' => 'recraft_unusable_response',
                    'failure_message' => 'Recraft returned a response with no usable data.',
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
            'Recraft provider does not support webhooks.',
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

    /**
     * @return string[]
     */
    public function authorizedDownloadHosts(): array
    {
        return [
            'img.recraft.ai',
        ];
    }

    protected function pendingRequest(): PendingRequest
    {
        $token = config('services.recraft.api_key');

        return $this->http
            ->baseUrl($this->baseUrl())
            ->withToken($token !== null ? $token : '', 'Bearer')
            ->acceptJson()
            ->asJson()
            ->timeout(120);
    }

    protected function downloadPendingRequest(): PendingRequest
    {
        return $this->http->timeout(60);
    }

    private function baseUrl(): string
    {
        return config('services.recraft.base_url') ?? 'https://external.api.recraft.ai';
    }

    private function validateConfig(): void
    {
        $apiKey = config('services.recraft.api_key');

        if ($apiKey === null || $apiKey === '' || $apiKey === '0') {
            throw new ProviderTransportException(
                'Recraft API key is not configured. Set RECRAFT_API_KEY.',
                ['config_key' => 'services.recraft.api_key'],
            );
        }
    }

    private function sanitizeUrlFromMessage(string $rawMessage): string
    {
        $apiKey = config('services.recraft.api_key');

        if (is_string($apiKey) && $apiKey !== '' && $apiKey !== '0') {
            $rawMessage = str_replace($apiKey, '[REDACTED]', $rawMessage);
        }

        return $rawMessage;
    }
}
