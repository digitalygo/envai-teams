<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Fal;

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Providers\Fal\Images\AbstractFalImageModelDriver;
use App\Services\AI\Providers\Fal\Images\Flux2Pro;
use App\Services\AI\Providers\Fal\Images\FluxSchnell;
use App\Services\AI\Providers\Fal\Images\NanoBanana2;
use App\Services\AI\Providers\Fal\Images\NanoBanana2Edit;
use App\Services\AI\Providers\Fal\Images\NanoBananaPro;
use App\Services\Media\Exceptions\RetentionWindowClosedException;
use App\Services\Media\MediaClock;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Cache;

final class FalProviderDriver extends AbstractProviderDriver
{
    private const string JWKS_CACHE_KEY = 'fal:jwks';

    private const string JWKS_URL = 'https://rest.fal.ai/.well-known/jwks.json';

    public function key(): string
    {
        return 'fal';
    }

    /**
     * @return array<string, class-string<AbstractModelDriver>>
     */
    public function models(): array
    {
        return [
            'fal/google/nano-banana-2' => NanoBanana2::class,
            'fal/google/nano-banana-2-edit' => NanoBanana2Edit::class,
            'fal/google/nano-banana-pro' => NanoBananaPro::class,
            'fal/flux/flux-2-pro' => Flux2Pro::class,
            'fal/flux/flux-schnell' => FluxSchnell::class,
        ];
    }

    public function submit(
        ImageGenerationRequestRecord $record,
        AbstractModelDriver $modelDriver,
        array $payload,
    ): ProviderSubmissionResultData {
        $this->assertReadyForSubmission();

        if (! $modelDriver instanceof AbstractFalImageModelDriver) {
            throw new ProviderTransportException(
                'Model driver must be a Fal image model driver.',
                ['driver_class' => $modelDriver::class],
            );
        }

        $endpointId = $modelDriver::upstreamModel();
        $webhookUrl = $this->buildWebhookUrl($record->callback_token);

        $url = "/{$endpointId}";
        if ($webhookUrl !== null) {
            $url .= '?fal_webhook='.urlencode($webhookUrl);
        }

        try {
            $response = $this->pendingRequest()->post($url, $payload);
        } catch (ConnectionException) {
            throw new ProviderTransportException(
                'Fal queue submission failed.',
                ['error_code' => 'fal_submit_transport_error'],
            );
        }

        if (! $response->successful()) {
            $errorPayload = $response->json() ?? [];
            $rawDetail = $errorPayload['detail'] ?? ($errorPayload['error'] ?? null);

            logger()->warning('Fal submission returned error status', [
                'status' => $response->status(),
                'error_hash' => is_string($rawDetail) ? hash('sha256', $rawDetail) : null,
            ]);

            throw new ProviderResponseException(
                'Fal queue submission returned status '.$response->status(),
                statusCode: $response->status(),
                meta: [
                    'error_type' => 'fal_provider_error',
                    'raw_response' => $response->json() ?? [],
                ],
            );
        }

        $data = $response->json();

        return new ProviderSubmissionResultData(
            providerRequestId: $data['request_id'] ?? null,
            providerJobId: $data['request_id'] ?? null,
            status: GenerationStatus::Submitted,
            meta: [
                'fal_queue_position' => $data['queue_position'] ?? null,
                'fal_response_url' => $data['response_url'] ?? null,
                'fal_status_url' => $data['status_url'] ?? null,
                'raw_response' => $data,
            ],
        );
    }

    public function verifyWebhook(Request $request): void
    {
        $requestId = $request->header('X-Fal-Webhook-Request-Id');
        $userId = $request->header('X-Fal-Webhook-User-Id');
        $timestamp = $request->header('X-Fal-Webhook-Timestamp');
        $signatureHex = $request->header('X-Fal-Webhook-Signature');

        if ($requestId === null || $userId === null || $timestamp === null || $signatureHex === null) {
            throw new ProviderResponseException(
                'Missing Fal webhook signature headers.',
                statusCode: 401,
            );
        }

        $expectedUserId = config('services.fal.webhook.expected_user_id');
        if ($expectedUserId === null || $expectedUserId === '' || $expectedUserId === '0') {
            if (! app()->environment(['local', 'testing'])) {
                throw new ProviderResponseException(
                    'Fal webhook user ID binding is not configured.',
                    statusCode: 500,
                );
            }
        } elseif ($userId !== $expectedUserId) {
            throw new ProviderResponseException(
                'Fal webhook user ID mismatch.',
                statusCode: 401,
            );
        }

        $toleranceSeconds = (int) config('services.fal.webhook.timestamp_tolerance', 300);
        $now = time();
        $timestampInt = (int) $timestamp;

        if (abs($now - $timestampInt) > $toleranceSeconds) {
            throw new ProviderResponseException(
                'Fal webhook timestamp outside tolerance window.',
                statusCode: 401,
            );
        }

        $body = $request->getContent();
        $bodyHash = hash('sha256', $body);

        $messageParts = [
            $requestId,
            $userId,
            $timestamp,
            $bodyHash,
        ];

        $messageToVerify = implode("\n", $messageParts);

        $signatureBytes = $this->hexDecode($signatureHex);

        $publicKeys = $this->fetchJwksKeys();

        $verified = false;
        foreach ($publicKeys as $publicKeyB64Url) {
            try {
                $publicKeyBytes = $this->base64UrlDecode($publicKeyB64Url);
                if (sodium_crypto_sign_verify_detached($signatureBytes, $messageToVerify, $publicKeyBytes)) {
                    $verified = true;

                    break;
                }
            } catch (\SodiumException) {
                continue;
            }
        }

        if (! $verified) {
            throw new ProviderResponseException(
                'Invalid Fal webhook signature.',
                statusCode: 401,
            );
        }
    }

    public function parseWebhook(Request $request): ProviderWebhookEnvelopeData
    {
        $payload = $request->json()->all() ?? [];
        $callbackToken = $request->query('callback_token');

        return new ProviderWebhookEnvelopeData(
            providerEventId: $payload['request_id'] ?? null,
            providerRequestId: $payload['request_id'] ?? null,
            providerJobId: $payload['request_id'] ?? null,
            callbackToken: is_string($callbackToken) ? $callbackToken : null,
            payload: $payload,
        );
    }

    public function poll(ImageGenerationRequestRecord $record): ProviderWebhookEnvelopeData
    {
        $providerJobId = $record->provider_job_id;
        if ($providerJobId === null || $providerJobId === '' || $providerJobId === '0') {
            return new ProviderWebhookEnvelopeData(
                providerEventId: null,
                providerRequestId: null,
                providerJobId: null,
                callbackToken: null,
                payload: ['error' => 'No provider job ID for polling.'],
            );
        }

        $currentAttemptId = $record->current_attempt_id;
        if ($currentAttemptId === null || $currentAttemptId === '' || $currentAttemptId === '0') {
            return new ProviderWebhookEnvelopeData(
                providerEventId: null,
                providerRequestId: null,
                providerJobId: null,
                callbackToken: null,
                payload: ['error' => 'No current attempt for polling.'],
            );
        }

        $attempt = ImageGenerationAttemptRecord::query()->find($currentAttemptId);
        if ($attempt === null) {
            return new ProviderWebhookEnvelopeData(
                providerEventId: null,
                providerRequestId: null,
                providerJobId: null,
                callbackToken: null,
                payload: ['error' => 'Current attempt not found for polling.'],
            );
        }

        if ($attempt->request_id !== (string) $record->getKey()) {
            return new ProviderWebhookEnvelopeData(
                providerEventId: null,
                providerRequestId: null,
                providerJobId: null,
                callbackToken: null,
                payload: ['error' => 'Current attempt does not belong to this request.'],
            );
        }

        if ($attempt->superseded_at !== null) {
            return new ProviderWebhookEnvelopeData(
                providerEventId: null,
                providerRequestId: null,
                providerJobId: null,
                callbackToken: null,
                payload: ['error' => 'Current attempt has been superseded.'],
            );
        }

        $concreteModel = $attempt->model;
        if ($concreteModel === null || $concreteModel === '' || $concreteModel === '0') {
            return new ProviderWebhookEnvelopeData(
                providerEventId: null,
                providerRequestId: null,
                providerJobId: null,
                callbackToken: null,
                payload: ['error' => 'No concrete model on current attempt.'],
            );
        }

        $registeredModels = $this->models();
        if (! isset($registeredModels[$concreteModel])) {
            return new ProviderWebhookEnvelopeData(
                providerEventId: null,
                providerRequestId: null,
                providerJobId: null,
                callbackToken: null,
                payload: ['error' => 'Concrete model not registered with this provider.'],
            );
        }

        $modelDriver = app($registeredModels[$concreteModel]);
        if (! $modelDriver instanceof AbstractFalImageModelDriver) {
            return new ProviderWebhookEnvelopeData(
                providerEventId: null,
                providerRequestId: null,
                providerJobId: null,
                callbackToken: null,
                payload: ['error' => 'Model driver not a Fal image model driver.'],
            );
        }

        $endpointId = $modelDriver::upstreamModel();
        $statusUrl = "/{$endpointId}/requests/{$providerJobId}/status";

        try {
            $statusResponse = $this->pendingRequest()->get($statusUrl);
        } catch (ConnectionException) {
            throw new ProviderTransportException(
                'Fal poll request failed.',
                ['error_code' => 'fal_poll_transport_error'],
            );
        }

        if (! $statusResponse->successful()) {
            $errorPayload = $statusResponse->json() ?? [];
            $rawDetail = $errorPayload['detail'] ?? ($errorPayload['error'] ?? null);

            logger()->warning('Fal poll returned error status', [
                'status' => $statusResponse->status(),
                'error_hash' => is_string($rawDetail) ? hash('sha256', $rawDetail) : null,
            ]);

            throw new ProviderResponseException(
                'Fal poll returned status '.$statusResponse->status(),
                statusCode: $statusResponse->status(),
                meta: [
                    'error_type' => 'fal_provider_error',
                    'raw_response' => $statusResponse->json() ?? [],
                ],
            );
        }

        $statusData = $statusResponse->json() ?? [];
        $falStatus = $statusData['status'] ?? null;

        $payload = [
            'request_id' => $statusData['request_id'] ?? null,
            'status' => $falStatus,
        ];

        if ($falStatus === 'COMPLETED') {
            if (! app(MediaClock::class)->isActive($record->expires_at)) {
                throw new RetentionWindowClosedException('The generation window is closed.');
            }

            $resultUrl = "/{$endpointId}/requests/{$providerJobId}";

            try {
                $resultResponse = $this->pendingRequest()->get($resultUrl);
            } catch (ConnectionException) {
                throw new ProviderTransportException(
                    'Fal result fetch failed.',
                    ['error_code' => 'fal_result_transport_error'],
                );
            }

            if (! $resultResponse->successful()) {
                $resultErrorPayload = $resultResponse->json() ?? [];
                $rawResultError = $resultErrorPayload['detail'] ?? ($resultErrorPayload['error'] ?? null);

                logger()->warning('Fal result fetch returned error status', [
                    'status' => $resultResponse->status(),
                    'error_hash' => is_string($rawResultError) ? hash('sha256', $rawResultError) : null,
                ]);

                return new ProviderWebhookEnvelopeData(
                    providerEventId: $payload['request_id'] ?? null,
                    providerRequestId: $payload['request_id'] ?? null,
                    providerJobId: $payload['request_id'] ?? null,
                    callbackToken: $record->callback_token,
                    payload: [
                        ...$payload,
                        'status' => 'ERROR',
                        'error' => 'Result fetch failed with HTTP '.$resultResponse->status(),
                    ],
                    syntheticFailure: true,
                );
            }

            $resultData = $resultResponse->json() ?? [];

            if (! $this->hasValidImageUrls($resultData)) {
                logger()->warning('Fal completed result has no valid image URLs', [
                    'request_id' => (string) $record->getKey(),
                ]);

                return new ProviderWebhookEnvelopeData(
                    providerEventId: $payload['request_id'] ?? null,
                    providerRequestId: $payload['request_id'] ?? null,
                    providerJobId: $payload['request_id'] ?? null,
                    callbackToken: $record->callback_token,
                    payload: [
                        ...$payload,
                        'status' => 'ERROR',
                        'error' => 'Completed result contains no valid image URLs.',
                    ],
                    syntheticFailure: true,
                );
            }

            $payload = array_merge($payload, $resultData);
        }

        return new ProviderWebhookEnvelopeData(
            providerEventId: $payload['request_id'] ?? null,
            providerRequestId: $payload['request_id'] ?? null,
            providerJobId: $payload['request_id'] ?? null,
            callbackToken: $record->callback_token,
            payload: $payload,
        );
    }

    protected function pendingRequest(): PendingRequest
    {
        $apiKey = config('services.fal.api_key');

        return $this->http
            ->baseUrl(config('services.fal.base_url'))
            ->withHeader('Authorization', 'Key '.($apiKey !== null ? $apiKey : ''))
            ->acceptJson()
            ->asJson()
            ->timeout(60);

    }

    /**
     * @return string[]
     */
    public function authorizedDownloadHosts(): array
    {
        return [
            'fal.media',
        ];
    }

    protected function downloadPendingRequest(): PendingRequest
    {
        return $this->http->timeout(60);
    }

    private function buildWebhookUrl(?string $callbackToken): ?string
    {
        $appUrl = config('app.url');
        if ($appUrl === null || $appUrl === '' || $appUrl === '0') {
            return null;
        }

        $url = rtrim($appUrl, '/').'/api/v1/webhooks/providers/fal';
        if ($callbackToken !== null && $callbackToken !== '' && $callbackToken !== '0') {
            $url .= '?callback_token='.urlencode($callbackToken);
        }

        return $url;
    }

    /**
     * @param  array<string, mixed>  $data
     */
    private function hasValidImageUrls(array $data): bool
    {
        $candidates = $data['payload'] ?? $data['images'] ?? $data;

        if (! is_array($candidates) || ! array_is_list($candidates)) {
            return false;
        }

        foreach ($candidates as $item) {
            if (is_string($item) && $item !== '' && $item !== '0') {
                return true;
            }
            if (is_array($item) && isset($item['url']) && is_string($item['url']) && $item['url'] !== '' && $item['url'] !== '0') {
                return true;
            }
            if (is_array($item) && isset($item['image']) && is_array($item['image']) && isset($item['image']['url']) && is_string($item['image']['url'])) {
                return true;
            }
        }

        return false;
    }

    /**
     * @return array<int, string>
     */
    private function fetchJwksKeys(): array
    {
        $ttl = (int) config('services.fal.webhook.jwks_cache_ttl', 86400);

        return Cache::remember(self::JWKS_CACHE_KEY, $ttl, function (): array {
            $timeout = (int) config('services.fal.webhook.verification_timeout', 10);

            $response = $this->http
                ->timeout($timeout)
                ->get(self::JWKS_URL);

            if (! $response->successful()) {
                throw new ProviderResponseException(
                    'Failed to fetch Fal JWKS: HTTP '.$response->status(),
                    statusCode: 500,
                );
            }

            $keys = $response->json('keys') ?? [];

            return array_map(fn (array $key): string => $key['x'] ?? '', $keys);
        });
    }

    private function hexDecode(string $hex): string
    {
        $decoded = hex2bin($hex);
        if ($decoded === false) {
            throw new ProviderResponseException(
                'Invalid Fal webhook signature: not hexadecimal.',
                statusCode: 401,
            );
        }

        return $decoded;
    }

    private function base64UrlDecode(string $data): string
    {
        $decoded = base64_decode(strtr($data, '-_', '+/'), true);
        if ($decoded === false) {
            throw new ProviderResponseException(
                'Invalid Fal JWKS key: not base64url.',
                statusCode: 500,
            );
        }

        return $decoded;
    }
}
