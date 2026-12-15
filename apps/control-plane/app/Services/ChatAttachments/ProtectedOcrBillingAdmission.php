<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Models\AiInvocation;
use App\Models\AiUsageScope;
use App\Models\BillingReservation;
use App\Models\Project;
use App\Models\UsageCostObservation;
use App\Services\Billing\BillingConfig;
use App\Services\Billing\BillingException;
use App\Services\Billing\BillingLedger;
use App\Services\Billing\Data\ReservationContext;
use App\Services\Billing\Data\ReservationSource;
use App\Services\Billing\Integration\BillingIntegrationService;
use App\Services\Wiki\Conversion\ConversionCostEvidence;
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiException;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Facades\DB;

final class ProtectedOcrBillingAdmission
{
    public function __construct(
        private readonly BillingConfig $billingConfig,
        private readonly BillingLedger $ledger,
        private readonly UsageRecorder $usage,
        private readonly ConversionCostEvidence $costs,
    ) {}

    public function admit(#[\SensitiveParameter] array $bound, object $attempt, object $journal): bool
    {
        if (! $this->billingConfig->enabled()) {
            return false;
        }

        $project = Project::query()->with('company')->whereKey($bound['project_id'])->first();
        if ($project === null || $project->company === null) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        $account = config('wiki_conversion.mistral.account_id');
        $tariff = config('wiki_conversion.mistral.tariff');
        if (! is_string($account) || $account === '' || ! is_array($tariff)) {
            throw new BillingException('billing_quote_unavailable', 503);
        }
        $invocation = $this->usage->prepare([
            'project_id' => $bound['project_id'],
            'api_key_id' => $bound['api_key_id'],
            'actor_user_id' => null,
            'workspace_id' => $bound['workspace_id'],
            'chat_id' => $bound['chat_id'],
            'origin_type' => 'turn',
            'origin_id' => $bound['turn_id'],
            'purpose' => 'ocr',
            'provider' => 'mistral',
            'provider_account' => $account,
            'requested_model' => 'mistral-ocr-4-1',
            'logical_request_id' => (string) $attempt->id,
            'attempt_id' => (string) $attempt->id,
            'owner_token' => $bound['claim_token'],
            'lease_expires_at' => $journal->lease_expires_at,
        ]);
        $metadata = is_array($invocation->metadata) ? $invocation->metadata : [];
        if ($metadata === []) {
            $invocation->forceFill(['metadata' => [
                'tariff' => $tariff,
                'protected_ocr' => $this->proof($attempt),
            ]])->save();
            $invocation->refresh();
        }
        $context = new ReservationContext(
            (string) $project->company_id,
            $bound['project_id'],
            $bound['api_key_id'],
            $bound['workspace_id'],
            $bound['chat_id'],
            $bound['turn_id'],
            'turn',
            $bound['turn_id'],
        );
        $this->ledger->admitProtectedTurnMistralOcr(
            $context,
            new ReservationSource('ai_invocation', (string) $invocation->getKey(), $bound['claim_token'], $bound['claim_token'], $bound['fence']),
            'invocation:'.$invocation->getKey(),
        );
        $this->usage->mark((string) $invocation->getKey(), 'submitting');

        return true;
    }

    public function hasSettlement(string $attemptId): bool
    {
        return BillingReservation::query()
            ->whereIn('invocation_id', $this->invocation($attemptId)->select('id'))
            ->where('admission_mode', BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD)
            ->where('status', BillingReservation::STATUS_SETTLED)
            ->exists();
    }

    public function recordOutcome(string $attemptId, ?int $pages): bool
    {
        $invocation = $this->invocation($attemptId)->first();
        if ($invocation === null) {
            return false;
        }
        $reservation = BillingReservation::query()->where('invocation_id', $invocation->id)
            ->where('admission_mode', BillingReservation::ADMISSION_MODE_MISTRAL_OCR_NO_HOLD)
            ->first();
        if ($reservation === null || $reservation->status === BillingReservation::STATUS_RELEASED) {
            return false;
        }
        $units = $pages !== null && $pages > 0 ? ['pages_processed' => $pages] : [];
        $tariff = $invocation->metadata['tariff'] ?? null;
        $evidence = $this->costs->evidence('mistral', $invocation->provider_account, $units, $invocation->requested_model, $tariff);
        $known = $evidence['provenance'] !== 'unknown';
        $observation = null;
        if ($known) {
            $observation = $this->usage->observe((string) $invocation->id, 'protected_ocr_result', $evidence);
        } elseif ($reservation->status !== BillingReservation::STATUS_SETTLED) {
            if (UsageCostObservation::query()->where('invocation_id', $invocation->id)->where('observation_key', 'protected_ocr_unknown')->exists()) {
                app(BillingIntegrationService::class)->settleAiInvocation((string) $invocation->id);
            } else {
                $this->usage->observe((string) $invocation->id, 'protected_ocr_unknown', $this->costs->evidence('mistral', $invocation->provider_account, [], $invocation->requested_model, $tariff));
            }
        }

        return DB::transaction(function () use ($invocation, $reservation, $known, $units, $observation): bool {
            AiUsageScope::query()->where('origin_type', 'turn')->where('origin_id', $invocation->origin_id)->lockForUpdate()->firstOrFail();
            $current = AiInvocation::query()->lockForUpdate()->findOrFail($invocation->id);
            $settled = $reservation->refresh()->status === BillingReservation::STATUS_SETTLED;
            $matched = $known && $settled && $observation !== null && $reservation->settlement_source_id === $observation->id;
            if ($matched || ($settled && $current->status !== 'completed')) {
                $metadata = $matched ? ['usage' => $units, 'resolved_model' => $invocation->requested_model, 'error_code' => null] : ['error_code' => null];
                $this->usage->mark((string) $invocation->id, 'completed', $metadata);
            } elseif (! $settled && $current->status !== 'outcome_unknown') {
                $this->usage->mark((string) $invocation->id, 'outcome_unknown', ['error_code' => 'provider_submission_outcome_unknown']);
            }

            return $matched;
        });
    }

    private function invocation(string $attemptId): Builder
    {
        return AiInvocation::query()->where('attempt_id', $attemptId)->where('purpose', 'ocr')->where('provider', 'mistral')->where('origin_type', 'turn');
    }

    private function proof(object $attempt): array
    {
        return [
            'attempt_id' => (string) $attempt->id,
            'input_id' => (string) $attempt->input_id,
            'attachment_id' => (string) $attempt->attachment_id,
            'revision' => (int) $attempt->revision,
            'original_sha256' => (string) $attempt->original_sha256,
            'original_bytes' => (int) $attempt->original_bytes,
            'source_format' => (string) $attempt->prepared_source_format,
            'prepared_kind' => (string) $attempt->prepared_kind,
            'prepared_sha256' => (string) $attempt->prepared_sha256,
            'prepared_bytes' => (int) $attempt->prepared_bytes,
            'prepared_pages' => $attempt->prepared_pages === null ? null : (int) $attempt->prepared_pages,
        ];
    }
}
