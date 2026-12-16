<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\Replicate;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Providers\Replicate\Images\AbstractReplicateImageModelDriver;
use App\Services\AI\Providers\Replicate\Images\Flux2Max;
use App\Services\AI\Providers\Replicate\Images\FluxKontextMax;
use App\Services\AI\Providers\Replicate\Images\GptImage15;
use App\Services\AI\Providers\Replicate\Images\GptImage2;
use App\Services\AI\Providers\Replicate\Images\NanoBanana2;
use App\Services\AI\Providers\Replicate\Images\NanoBananaPro;
use App\Services\AI\Providers\Replicate\Images\PImage;
use App\Services\AI\Providers\Replicate\Images\PImageEdit;
use App\Services\AI\Providers\Replicate\Images\QwenImage;
use App\Services\AI\Providers\Replicate\Images\RecraftV4Pro;
use App\Services\AI\Providers\Replicate\Images\Seedream5Lite;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Request;

final class ReplicateProviderDriver extends AbstractProviderDriver
{
    public function key(): string
    {
        return 'replicate';
    }

    /**
     * @return array<string, class-string<AbstractModelDriver>>
     */
    public function models(): array
    {
        return [
            'replicate/google/nano-banana-2' => NanoBanana2::class,
            'replicate/google/nano-banana-pro' => NanoBananaPro::class,
            'replicate/qwen/qwen-image' => QwenImage::class,
            'replicate/black-forest-labs/flux-2-max' => Flux2Max::class,
            'replicate/black-forest-labs/flux-kontext-max' => FluxKontextMax::class,
            'replicate/prunaai/p-image' => PImage::class,
            'replicate/prunaai/p-image-edit' => PImageEdit::class,
            'replicate/openai/gpt-image-1.5' => GptImage15::class,
            'replicate/openai/gpt-image-2' => GptImage2::class,
            'replicate/bytedance/seedream-5-lite' => Seedream5Lite::class,
            'replicate/recraft-ai/recraft-v4-pro' => RecraftV4Pro::class,
        ];
    }

    public function submit(
        ImageGenerationRequestRecord $record,
        AbstractModelDriver $modelDriver,
        array $payload,
    ): ProviderSubmissionResultData {
        $this->assertReadyForSubmission();

        if (! $modelDriver instanceof AbstractReplicateImageModelDriver) {
            throw new ProviderTransportException(
                'Model driver must be a Replicate image model driver.',
                ['driver_class' => $modelDriver::class],
            );
        }

        $webhookUrl = $this->buildWebhookUrl($record->callback_token);

        $body = [
            'version' => $modelDriver::upstreamModel(),
            'input' => $payload,
        ];

        if ($webhookUrl !== null) {
            $body['webhook'] = $webhookUrl;
            $body['webhook_events_filter'] = ['start', 'output', 'logs', 'completed'];
        }

        try {
            $response = $this->pendingRequest()->post('/predictions', $body);
        } catch (ConnectionException $e) {
            throw new ProviderTransportException(
                'Replicate prediction submission failed.',
                [
                    'error_hash' => hash('sha256', $e->getMessage()),
                    'error_code' => 'replicate_transport_error',
                ],
            );
        }

        if (! $response->successful()) {
            $errorPayload = $response->json() ?? [];
            $rawError = $errorPayload['error'] ?? $errorPayload['detail'] ?? null;

            throw new ProviderResponseException(
                'Replicate prediction submission returned status '.$response->status(),
                statusCode: $response->status(),
                meta: [
                    'error_type' => $response->status() >= 500 ? 'replicate_server_error' : 'replicate_client_error',
                    'error_hash' => is_string($rawError) ? hash('sha256', $rawError) : null,
                    'raw_response' => $response->json() ?? [],
                ],
            );
        }

        $data = $response->json();

        $status = match ($data['status'] ?? null) {
            'succeeded' => GenerationStatus::Succeeded,
            'failed' => GenerationStatus::Failed,
            'canceled' => GenerationStatus::Cancelled,
            'processing' => GenerationStatus::Processing,
            'starting' => GenerationStatus::Queued,
            default => GenerationStatus::Submitted,
        };

        return new ProviderSubmissionResultData(
            providerRequestId: $data['id'] ?? null,
            providerJobId: $data['id'] ?? null,
            status: $status,
            meta: [
                'replicate_status' => $data['status'] ?? null,
                'replicate_version' => $data['version'] ?? null,
                'raw_response' => $data,
            ],
            providerConfirmedFailure: $status === GenerationStatus::Failed,
        );
    }

    public function verifyWebhook(Request $request): void
    {
        $secret = config('services.replicate.webhook_secret');

        if ($secret === null || $secret === '' || $secret === '0') {
            if (! app()->environment(['local', 'testing'])) {
                throw new ProviderResponseException(
                    'Webhook secret not configured.',
                    statusCode: 500,
                );
            }

            return;
        }

        $webhookId = $request->header('webhook-id');
        $webhookTimestamp = $request->header('webhook-timestamp');
        $webhookSignature = $request->header('webhook-signature');

        if ($webhookId === null || $webhookTimestamp === null || $webhookSignature === null) {
            throw new ProviderResponseException(
                'Missing Replicate webhook signature headers.',
                statusCode: 401,
            );
        }

        $toleranceSeconds = 300;
        $now = time();
        $timestamp = (int) $webhookTimestamp;

        if (abs($now - $timestamp) > $toleranceSeconds) {
            throw new ProviderResponseException(
                'Replicate webhook timestamp outside tolerance window.',
                statusCode: 401,
            );
        }

        $body = $request->getContent();
        $signedContent = "{$webhookId}.{$webhookTimestamp}.{$body}";

        $secretBytes = $this->decodeWebhookSecret($secret);
        $expectedSignature = base64_encode(hash_hmac('sha256', $signedContent, $secretBytes, true));

        $signatures = explode(' ', $webhookSignature);
        $valid = false;

        foreach ($signatures as $sig) {
            $versionDelimiter = strpos($sig, ',');
            $sigValue = $versionDelimiter !== false
                ? substr($sig, $versionDelimiter + 1)
                : $sig;

            if (hash_equals($expectedSignature, $sigValue)) {
                $valid = true;

                break;
            }
        }

        if (! $valid) {
            throw new ProviderResponseException(
                'Invalid Replicate webhook signature.',
                statusCode: 401,
            );
        }
    }

    private function decodeWebhookSecret(string $secret): string
    {
        if (str_starts_with($secret, 'whsec_')) {
            $encoded = substr($secret, 6);
            $decoded = base64_decode($encoded, true);

            return is_string($decoded) ? $decoded : $secret;
        }

        return $secret;
    }

    public function parseWebhook(Request $request): ProviderWebhookEnvelopeData
    {
        $payload = $request->json()->all() ?? [];
        $callbackToken = $request->query('callback_token');

        return new ProviderWebhookEnvelopeData(
            providerEventId: $payload['id'] ?? null,
            providerRequestId: $payload['id'] ?? null,
            providerJobId: $payload['id'] ?? null,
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

        try {
            $response = $this->pendingRequest()->get("/predictions/{$providerJobId}");
        } catch (ConnectionException $e) {
            throw new ProviderTransportException(
                'Replicate poll request failed.',
                [
                    'error_hash' => hash('sha256', $e->getMessage()),
                    'error_code' => 'replicate_poll_transport_error',
                ],
            );
        }

        if (! $response->successful()) {
            $errorPayload = $response->json() ?? [];
            $rawError = $errorPayload['error'] ?? $errorPayload['detail'] ?? null;

            throw new ProviderResponseException(
                'Replicate poll returned status '.$response->status(),
                statusCode: $response->status(),
                meta: [
                    'error_type' => $response->status() >= 500 ? 'replicate_server_error' : 'replicate_client_error',
                    'error_hash' => is_string($rawError) ? hash('sha256', $rawError) : null,
                    'raw_response' => $response->json() ?? [],
                ],
            );
        }

        $data = $response->json();

        return new ProviderWebhookEnvelopeData(
            providerEventId: $data['id'] ?? null,
            providerRequestId: $data['id'] ?? null,
            providerJobId: $data['id'] ?? null,
            callbackToken: $record->callback_token,
            payload: $data,
        );
    }

    protected function pendingRequest(): PendingRequest
    {
        $token = config('services.replicate.api_token');

        return $this->http
            ->baseUrl(config('services.replicate.base_url'))
            ->withToken($token !== null ? $token : '', 'Bearer')
            ->acceptJson()
            ->asJson()
            ->timeout(60);
    }

    /**
     * @return string[]
     */
    public function authorizedDownloadHosts(): array
    {
        $baseHost = parse_url((string) config('services.replicate.base_url'), PHP_URL_HOST);

        return array_values(array_filter([
            $baseHost,
            'replicate.delivery',
        ]));
    }

    protected function downloadPendingRequest(): PendingRequest
    {
        $token = config('services.replicate.api_token');

        return $this->http
            ->withToken($token !== null ? $token : '', 'Bearer')
            ->timeout(60);
    }

    private function buildWebhookUrl(?string $callbackToken): ?string
    {
        $appUrl = config('app.url');
        if ($appUrl === null || $appUrl === '' || $appUrl === '0') {
            return null;
        }

        $url = rtrim($appUrl, '/').'/api/v1/webhooks/providers/replicate';
        if ($callbackToken !== null && $callbackToken !== '' && $callbackToken !== '0') {
            $url .= '?callback_token='.urlencode($callbackToken);
        }

        return $url;
    }
}
