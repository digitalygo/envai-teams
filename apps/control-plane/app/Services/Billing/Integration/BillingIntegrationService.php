<?php

declare(strict_types=1);

namespace App\Services\Billing\Integration;

use App\Models\AiInvocation;
use App\Models\BillingReservation;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Models\ImageGenerationRequestRecord;
use App\Models\Project;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Routing\RoutingDecisionData;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSnapshot;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\Internal\BillingInternalService;
use App\Services\Billing\Internal\Quote\ConversionQuoteService;
use App\Services\Billing\Internal\Quote\ImageGenerationQuoteService;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;

final class BillingIntegrationService
{
    public function __construct(
        private readonly BillingConfig $config,
        private readonly BillingLedger $ledger,
        private readonly ImageGenerationQuoteService $imageQuotes,
        private readonly ConversionQuoteService $conversionQuotes,
    ) {}

    public function reserveImageGeneration(
        ImageGenerationRequestRecord $record,
        ImageGenerationRequestData $request,
        RoutingDecisionData $decision,
    ): ?ReservationSnapshot {
        if (! $this->config->enabled()) {
            return null;
        }

        $this->assertBillingSchemaAvailable();
        $project = Project::query()->with('company')->whereKey($record->project_id)->first();

        if ($project === null || $project->company === null) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $quote = $this->imageQuotes->quote($record, $request, $decision);
        $context = new ReservationContext(
            (string) $project->company_id,
            (string) $record->project_id,
            (string) $record->api_key_id,
            null,
            null,
            null,
            'media_generation',
            (string) $record->getKey(),
        );

        try {
            return $this->ledger->reserve(
                $context,
                new ReservationSource('media_generation', (string) $record->getKey(), null, null, null),
                $quote->maximumAmount,
                'media_generation:'.$record->getKey(),
            );
        } catch (BillingException $exception) {
            if ($exception->status !== 402) {
                throw $exception;
            }

            throw new BillingException($exception->errorCode, $exception->status, ['quote_max_amount' => $quote->maximumAmount]);
        }
    }

    public function assertImageGenerationReserved(ImageGenerationRequestRecord $record): void
    {
        if (! $this->config->enabled()) {
            return;
        }

        $this->assertBillingSchemaAvailable();
        $reservation = BillingReservation::query()
            ->where('image_generation_request_id', $record->getKey())
            ->whereIn('status', [BillingReservation::STATUS_HELD, BillingReservation::STATUS_UNKNOWN])
            ->first();

        if ($reservation === null) {
            throw new BillingException('billing_reservation_required', 503);
        }
    }

    public function reserveConversion(
        AiInvocation $invocation,
        FileConversionAttempt $attempt,
        FileConversionJob $claim,
    ): ?ReservationSnapshot {
        if (! $this->config->enabled()) {
            return null;
        }

        $this->assertBillingSchemaAvailable();
        $project = Project::query()->with('company')->whereKey($invocation->project_id)->first();
        $scope = DB::table('ai_usage_scopes')
            ->where('origin_type', $invocation->origin_type)
            ->where('origin_id', $invocation->origin_id)
            ->where('project_id', $invocation->project_id)
            ->where('api_key_id', $invocation->api_key_id)
            ->where('workspace_id', $invocation->workspace_id)
            ->first();

        if ($project === null || $project->company === null || $scope === null) {
            throw new BillingException('billing_source_mismatch', 409);
        }

        $quote = $this->conversionQuotes->quote($invocation, $attempt->metadata);
        $context = new ReservationContext(
            (string) $project->company_id,
            (string) $invocation->project_id,
            (string) $invocation->api_key_id,
            (string) $invocation->workspace_id,
            is_string($scope->chat_id) ? $scope->chat_id : null,
            null,
            (string) $invocation->origin_type,
            (string) $invocation->origin_id,
        );

        try {
            return $this->ledger->reserve(
                $context,
                new ReservationSource(
                    'ai_invocation',
                    (string) $invocation->getKey(),
                    (string) $invocation->owner_token,
                    (string) $claim->claim_token,
                    (int) $claim->fence,
                ),
                $quote->maximumAmount,
                'invocation:'.$invocation->getKey(),
            );
        } catch (BillingException $exception) {
            if ($exception->status !== 402) {
                throw $exception;
            }

            throw new BillingException($exception->errorCode, $exception->status, ['quote_max_amount' => $quote->maximumAmount]);
        }
    }

    public function settleAiInvocation(string $invocationId): void
    {
        if (! Schema::hasTable('billing_reservations')) {
            return;
        }

        $reservation = BillingReservation::query()
            ->where('invocation_id', $invocationId)
            ->first();

        if ($reservation === null || $reservation->status === BillingReservation::STATUS_RELEASED) {
            return;
        }

        $result = $this->ledger->settle((string) $reservation->getKey());

        if (! $result->unknown) {
            app(BillingInternalService::class)->thresholdNotices($result->reservation);
        }
    }

    public function releaseInvocationNoCall(string $invocationId): void
    {
        if (! Schema::hasTable('billing_reservations')) {
            return;
        }

        $reservation = BillingReservation::query()
            ->where('invocation_id', $invocationId)
            ->first();

        if ($reservation === null || $reservation->status === BillingReservation::STATUS_RELEASED) {
            return;
        }

        $this->ledger->release((string) $reservation->getKey(), 'provider_not_submitted');
    }

    public function settleMediaGeneration(string $generationId): void
    {
        if (! Schema::hasTable('billing_reservations')) {
            return;
        }

        $reservation = BillingReservation::query()
            ->where('image_generation_request_id', $generationId)
            ->first();

        if ($reservation === null || $reservation->status === BillingReservation::STATUS_RELEASED) {
            return;
        }

        $result = $this->ledger->settle((string) $reservation->getKey());

        if (! $result->unknown) {
            app(BillingInternalService::class)->thresholdNotices($result->reservation);
        }
    }

    private function assertBillingSchemaAvailable(): void
    {
        if (! Schema::hasTable('billing_reservations')) {
            throw new BillingException('billing_service_unavailable', 503);
        }
    }

    public function recordDenial(
        BillingException $exception,
        string $projectId,
        string $apiKeyId,
        ?string $workspaceId,
        ?string $chatId,
        ?string $turnId,
        ?string $maxAmount = null,
    ): BillingException {
        return app(BillingInternalService::class)->recordDenial(
            $exception,
            $projectId,
            $apiKeyId,
            $workspaceId,
            $chatId,
            $turnId,
            $maxAmount,
        );
    }
}
