<?php

declare(strict_types=1);

namespace App\Services\AI\Providers\BlackForestLabs;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Base\AbstractProviderDriver;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Providers\BlackForestLabs\Images\AbstractBflImageModelDriver;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Flex;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Klein4b;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Klein9b;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Max;
use App\Services\AI\Providers\BlackForestLabs\Images\Flux2Pro;
use App\Services\AI\Providers\BlackForestLabs\Images\FluxEraseV1;
use App\Services\AI\Providers\BlackForestLabs\Images\FluxOutpaintingV1;
use App\Services\AI\Providers\BlackForestLabs\Images\FluxPro10Fill;
use App\Services\AI\Providers\BlackForestLabs\Images\FluxVtoV1;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\PendingRequest;
use Illuminate\Http\Request;

final class BlackForestLabsProviderDriver extends AbstractProviderDriver
{
    public function key(): string
    {
        return 'black-forest-labs';
    }

    /**
     * @return array<string, class-string<AbstractModelDriver>>
     */
    public function models(): array
    {
        return [
            'black-forest-labs/flux/flux-2-max' => Flux2Max::class,
            'black-forest-labs/flux/flux-2-pro' => Flux2Pro::class,
            'black-forest-labs/flux/flux-2-flex' => Flux2Flex::class,
            'black-forest-labs/flux/flux-2-klein-4b' => Flux2Klein4b::class,
            'black-forest-labs/flux/flux-2-klein-9b' => Flux2Klein9b::class,
            'black-forest-labs/flux-tools/outpainting-v1' => FluxOutpaintingV1::class,
            'black-forest-labs/flux-tools/erase-v1' => FluxEraseV1::class,
            'black-forest-labs/flux-tools/vto-v1' => FluxVtoV1::class,
            'black-forest-labs/flux/flux-pro-1.0-fill' => FluxPro10Fill::class,
        ];
    }

    public function submit(
        ImageGenerationRequestRecord $record,
        AbstractModelDriver $modelDriver,
        array $payload,
    ): ProviderSubmissionResultData {
        $this->assertReadyForSubmission();

        if (! $modelDriver instanceof AbstractBflImageModelDriver) {
            throw new ProviderTransportException(
                'Model driver must be a BFL image model driver.',
                ['driver_class' => $modelDriver::class],
            );
        }

        $endpoint = $modelDriver::upstreamModel();
        $webhookUrl = $this->buildWebhookUrl();

        $body = $payload;
        if ($webhookUrl !== null) {
            $body['webhook_url'] = $webhookUrl;

            $webhookSecret = config('services.black_forest_labs.webhook_secret');
            if ($webhookSecret !== null && $webhookSecret !== '' && $webhookSecret !== '0') {
                $body['webhook_secret'] = $webhookSecret;
            }
        }

        try {
            $response = $this->pendingRequest()->post($endpoint, $body);
        } catch (ConnectionException $e) {
            throw new ProviderTransportException(
                'BFL submission failed.',
                [
                    'error_hash' => hash('sha256', $e->getMessage()),
                    'error_code' => 'bfl_transport_error',
                ],
            );
        }

        if (! $response->successful()) {
            $errorPayload = $response->json() ?? [];
            $rawError = $errorPayload['error'] ?? ($errorPayload['message'] ?? null);
            $isExplicit4xx = $response->status() >= 400 && $response->status() < 500 && $response->status() !== 408;
            $priceObservation = $isExplicit4xx && is_array($errorPayload)
                ? $modelDriver->extractPriceObservation($errorPayload, 'submit_4xx', false)
                : null;
            $priceEvidenceRejected = $isExplicit4xx && is_array($errorPayload)
                && $modelDriver->hasRejectedProviderPriceEvidence($errorPayload);

            logger()->warning('BFL submission returned error status', [
                'status' => $response->status(),
                'error_hash' => is_string($rawError) ? hash('sha256', $rawError) : null,
            ]);

            throw new ProviderResponseException(
                'BFL submission returned status '.$response->status(),
                statusCode: $response->status(),
                meta: [
                    'error_type' => $response->status() >= 500 ? 'bfl_server_error' : 'bfl_client_error',
                    'error_hash' => is_string($rawError) ? hash('sha256', $rawError) : null,
                    'raw_response' => $errorPayload,
                ],
                priceObservation: $priceObservation,
                priceEvidenceRejected: $priceEvidenceRejected,
            );
        }

        $data = $response->json();

        $bflStatus = $data['status'] ?? null;

        $status = match ($bflStatus) {
            'Ready' => GenerationStatus::Succeeded,
            'Error', 'Failed', 'Request Moderated', 'Content Moderated' => GenerationStatus::Failed,
            'Pending' => GenerationStatus::Queued,
            'Processing', 'In Progress' => GenerationStatus::Processing,
            default => GenerationStatus::Submitted,
        };

        $isTerminalFailure = $status === GenerationStatus::Failed;
        $price = $isTerminalFailure && is_array($data)
            ? $modelDriver->extractExplicitProviderPrice($data)
            : null;
        $priceEvidenceRejected = is_array($data)
            && $price === null
            && $modelDriver->hasRejectedProviderPriceEvidence($data);
        $observationStage = $isTerminalFailure
            ? 'submit_status'
            : ($status->isNonTerminal() ? 'submit_ack' : 'submit_status');
        $priceObservation = is_array($data)
            ? $modelDriver->extractPriceObservation($data, $observationStage, $isTerminalFailure && $price !== null)
            : null;

        return new ProviderSubmissionResultData(
            providerRequestId: $data['id'] ?? null,
            providerJobId: $data['id'] ?? null,
            status: $status,
            meta: [
                'bfl_status' => $bflStatus,
                'bfl_polling_url' => $data['polling_url'] ?? null,
                'bfl_cost' => $data['cost'] ?? null,
                'bfl_input_mp' => $data['input_mp'] ?? null,
                'bfl_output_mp' => $data['output_mp'] ?? null,
                'raw_response' => $data,
            ],
            providerConfirmedFailure: $isTerminalFailure,
            price: $price,
            priceEvidenceRejected: $priceEvidenceRejected,
            priceObservation: $priceObservation,
        );
    }

    public function verifyWebhook(Request $request): void
    {
        $secret = config('services.black_forest_labs.webhook_secret');

        if ($secret === null || $secret === '' || $secret === '0') {
            if (! app()->environment(['local', 'testing'])) {
                throw new ProviderResponseException(
                    'BFL webhook secret not configured.',
                    statusCode: 500,
                );
            }

            return;
        }

        $signatureHeader = $request->header('X-BFL-Signature');

        if ($signatureHeader === null || $signatureHeader === '' || $signatureHeader === '0') {
            throw new ProviderResponseException(
                'Missing BFL webhook signature header.',
                statusCode: 401,
            );
        }

        if (! str_starts_with($signatureHeader, 'sha256=')) {
            throw new ProviderResponseException(
                'BFL webhook signature header has invalid format (expected sha256=<hex>).',
                statusCode: 401,
            );
        }

        $providedSignature = substr($signatureHeader, 7);
        $body = $request->getContent();
        $expectedSignature = hash_hmac('sha256', $body, $secret);

        if (! hash_equals($expectedSignature, $providedSignature)) {
            throw new ProviderResponseException(
                'Invalid BFL webhook signature.',
                statusCode: 401,
            );
        }
    }

    public function parseWebhook(Request $request): ProviderWebhookEnvelopeData
    {
        $payload = $request->json()->all() ?? [];

        return new ProviderWebhookEnvelopeData(
            providerEventId: $payload['id'] ?? null,
            providerRequestId: $payload['id'] ?? null,
            providerJobId: $payload['id'] ?? null,
            callbackToken: null,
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

        $pollingUrl = $this->resolvePollingUrl($providerJobId);

        try {
            $response = $this->http
                ->withHeader('x-key', $this->apiKey())
                ->acceptJson()
                ->timeout(30)
                ->get($pollingUrl);
        } catch (ConnectionException $e) {
            throw new ProviderTransportException(
                'BFL poll request failed.',
                [
                    'error_hash' => hash('sha256', $e->getMessage()),
                    'error_code' => 'bfl_poll_transport_error',
                ],
            );
        }

        if (! $response->successful()) {
            $errorPayload = $response->json() ?? [];
            $rawError = $errorPayload['error'] ?? ($errorPayload['message'] ?? null);

            logger()->warning('BFL poll returned error status', [
                'status' => $response->status(),
                'error_hash' => is_string($rawError) ? hash('sha256', $rawError) : null,
            ]);

            throw new ProviderResponseException(
                'BFL poll returned status '.$response->status(),
                statusCode: $response->status(),
                meta: [
                    'error_type' => 'bfl_provider_error',
                    'raw_response' => $errorPayload,
                ],
            );
        }

        $data = $response->json() ?? [];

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
        return $this->http
            ->baseUrl($this->baseUrl())
            ->withHeader('x-key', $this->apiKey())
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
            'bfl.ai',
            'delivery.bfl.ai',
        ];
    }

    protected function downloadPendingRequest(): PendingRequest
    {
        return $this->http->timeout(60);
    }

    private function buildWebhookUrl(): ?string
    {
        $appUrl = config('app.url');
        if ($appUrl === null || $appUrl === '' || $appUrl === '0') {
            return null;
        }

        $url = rtrim($appUrl, '/').'/api/v1/webhooks/providers/black-forest-labs';

        return $url;
    }

    private function baseUrl(): string
    {
        return config('services.black_forest_labs.base_url') ?? 'https://api.bfl.ai';
    }

    private function apiKey(): string
    {
        return config('services.black_forest_labs.api_key') ?? '';
    }

    private function resolvePollingUrl(string $providerJobId): string
    {
        return $this->baseUrl().'/v1/get_result?id='.urlencode($providerJobId);
    }
}
