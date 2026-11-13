<?php

declare(strict_types=1);

namespace App\Services\AI;

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Internal\ProviderSubmissionResultData;
use App\Services\AI\Data\Internal\ProviderWebhookEnvelopeData;
use App\Services\AI\Data\Internal\ResolvedDriverPairData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Exceptions\UnknownModelException;
use App\Services\Billing\Integration\BillingIntegrationService;
use Illuminate\Http\Request;

final class ProviderDispatcher
{
    public function __construct(
        private readonly ProviderRegistry $providerRegistry,
        private readonly ProviderReadinessService $providerReadiness,
    ) {}

    public function submitImage(
        ImageGenerationRequestRecord $record,
        ImageGenerationRequestData $request,
    ): ProviderSubmissionResultData {
        $pair = $this->resolveRecord($record);
        $modelDriver = $pair->modelDriver;

        $normalized = $modelDriver->normalizeRequest($request);
        $payload = $modelDriver->buildProviderPayload($normalized);

        $this->providerReadiness->assertReady($pair->providerDriver->key());

        app(BillingIntegrationService::class)->assertImageGenerationReserved($record);

        return $pair->providerDriver->submit($record, $modelDriver, $payload);
    }

    public function parseProviderWebhook(
        string $provider,
        Request $request,
    ): ProviderWebhookEnvelopeData {
        $providerDriver = $this->providerRegistry->provider($provider);
        $providerDriver->verifyWebhook($request);

        return $providerDriver->parseWebhook($request);
    }

    public function resolve(string $model): ResolvedDriverPairData
    {
        return $this->providerRegistry->resolveModel($model);
    }

    public function resolveRecord(ImageGenerationRequestRecord $record): ResolvedDriverPairData
    {
        $model = $record->model;
        if ($model === null || $model === '' || $model === '0') {
            throw new UnknownModelException($model ?? 'null');
        }

        return $this->providerRegistry->resolveModel($model);
    }

    public function poll(ImageGenerationRequestRecord $record): ProviderWebhookEnvelopeData
    {
        $pair = $this->resolveRecord($record);

        return $pair->providerDriver->poll($record);
    }
}
