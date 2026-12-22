<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use App\Models\ChatAttachment;
use App\Models\ConversionSource;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Services\Billing\Integration\BillingIntegrationService;
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiOrigin;
use Illuminate\Support\Facades\DB;

final class ConversionAttempts
{
    public function __construct(
        private ConversionClaims $claims,
        private UsageRecorder $usage,
        private ConversionCostEvidence $costs,
        private BillingIntegrationService $billing,
    ) {}

    public function latest(FileConversionJob $job): ?FileConversionAttempt
    {
        if ($job->metadata['new_attempt'] ?? false) {
            return null;
        }
        if ($job->active_attempt_id !== null) {
            return FileConversionAttempt::query()->where('conversion_job_id', $job->id)->findOrFail($job->active_attempt_id);
        }

        return FileConversionAttempt::query()->where('conversion_job_id', $job->id)->orderByDesc('id')->first();
    }

    public function prepare(ConversionSource $source, FileConversionJob $claim, string $provider, array $metadata): FileConversionAttempt
    {
        return DB::transaction(function () use ($source, $claim, $provider, $metadata): FileConversionAttempt {
            ConversionOwner::lock($source);
            $currentSource = $source->newQuery()->lockForUpdate()->findOrFail($source->id);
            $current = FileConversionJob::query()->lockForUpdate()->findOrFail($claim->id);
            $this->claims->assertCurrent($claim, $current);
            if ($this->claims->withdrawn($currentSource)) {
                throw new ConversionException('source_withdrawn');
            }
            $existing = $this->latest($current);
            if ($existing !== null) {
                return $existing;
            }
            $account = (string) config('wiki_conversion.'.$provider.'.account_id');
            $attempt = FileConversionAttempt::query()->create(['conversion_job_id' => $current->id, 'provider' => $provider, 'provider_account' => $account, 'raw_result_mutation_id' => $current->mutation_id, 'status' => 'prepared', 'metadata' => [...$metadata, 'callback_nonce' => bin2hex(random_bytes(24)), 'tariff' => config('wiki_conversion.'.$provider.'.tariff'), 'requested_model' => $provider === 'mistral' ? 'mistral-ocr-4-1' : ElevenLabsProvider::MODEL]]);
            $origin = WikiOrigin::fromSource($source);
            $invocation = $this->usage->prepare(['project_id' => $origin->projectId, 'api_key_id' => $origin->apiKeyId, 'actor_user_id' => $origin->actorUserId, 'origin_type' => 'upload', 'origin_id' => ConversionOwner::scopeId($source), 'chat_id' => $source instanceof ChatAttachment ? $source->chat_id : null, 'workspace_id' => $source->workspace_id, 'purpose' => $provider === 'mistral' ? 'ocr' : 'transcription', 'provider' => $provider, 'provider_account' => $account, 'requested_model' => $attempt->metadata['requested_model'], 'logical_request_id' => $current->id, 'attempt_id' => $attempt->id, 'owner_token' => $claim->claim_token, 'lease_expires_at' => $claim->lease_expires_at]);
            $attempt->update(['invocation_id' => $invocation->id]);
            $metadata = $current->metadata;
            unset($metadata['new_attempt']);
            $current->update(['invocation_id' => $invocation->id, 'active_attempt_id' => $attempt->id, 'metadata' => $metadata]);
            $this->claims->assertCurrent($claim, $current);
            $this->billing->reserveConversion($invocation, $attempt, $current);

            return $attempt;
        });
    }

    public function begin(ConversionSource $source, FileConversionJob $claim, FileConversionAttempt $attempt): void
    {
        DB::transaction(function () use ($source, $claim, $attempt): void {
            ConversionOwner::lock($source);
            $currentSource = $source->newQuery()->lockForUpdate()->findOrFail($source->id);
            $current = FileConversionJob::query()->lockForUpdate()->findOrFail($claim->id);
            $currentAttempt = FileConversionAttempt::query()->lockForUpdate()->findOrFail($attempt->id);
            $this->claims->assertCurrent($claim, $current);
            if ($this->claims->withdrawn($currentSource) || $currentAttempt->status !== 'prepared') {
                throw new ConversionException('provider_submission_not_permitted');
            }
            $this->billing->assertConversionSubmissionAdmission($currentAttempt, $current);
            $currentAttempt->update(['status' => 'submitting']);
            $this->usage->mark($attempt->invocation_id, 'submitting');
            $this->claims->assertCurrent($claim, $current);
        });
    }

    public function cancelUnsubmitted(FileConversionJob $job): void
    {
        DB::transaction(function () use ($job): void {
            $attempts = FileConversionAttempt::query()->where('conversion_job_id', $job->id)->where('status', 'prepared')->lockForUpdate()->get();
            foreach ($attempts as $attempt) {
                $attempt->update(['status' => 'failed']);
                $this->usage->mark($attempt->invocation_id, 'cancelled', ['error_code' => 'provider_not_submitted']);
                $this->billing->releaseInvocationNoCall($attempt->invocation_id);
            }
        });
    }

    public function acknowledge(FileConversionAttempt $attempt, array $acknowledgement): void
    {
        DB::transaction(function () use ($attempt, $acknowledgement): void {
            $current = FileConversionAttempt::query()->lockForUpdate()->findOrFail($attempt->id);
            if ($current->request_id !== null && $current->request_id !== $acknowledgement['request_id']) {
                throw new ConversionException('provider_request_identity_conflict');
            }
            if ($current->transcription_id !== null && $acknowledgement['transcription_id'] !== null && $current->transcription_id !== $acknowledgement['transcription_id']) {
                throw new ConversionException('provider_transcript_identity_conflict');
            }
            $current->update(['request_id' => $acknowledgement['request_id'], 'transcription_id' => $current->transcription_id ?? $acknowledgement['transcription_id'], 'status' => in_array($current->status, ['result_received', 'completed'], true) ? $current->status : 'accepted']);
            if (! in_array($current->status, ['result_received', 'completed'], true)) {
                $this->usage->mark($current->invocation_id, 'running', ['provider_request_id' => $current->request_id]);
            }
        });
    }

    public function recordResult(FileConversionAttempt $attempt, array $usage, ?string $model): void
    {
        $evidence = $this->costs->evidence($attempt->provider, $attempt->provider_account, $usage, $model, $attempt->metadata['tariff'] ?? null);
        $key = 'result:'.hash('sha256', json_encode([$usage, $model], JSON_THROW_ON_ERROR));
        $this->usage->observe($attempt->invocation_id, $key, $evidence);
        $this->usage->mark($attempt->invocation_id, 'completed', ['provider_request_id' => $attempt->request_id, 'resolved_model' => $model, 'usage' => $usage]);
    }

    public function unknown(FileConversionAttempt $attempt): void
    {
        DB::transaction(function () use ($attempt): void {
            $current = FileConversionAttempt::query()->lockForUpdate()->findOrFail($attempt->id);
            if (in_array($current->status, ['result_received', 'completed', 'failed'], true)) {
                return;
            }
            $current->update(['status' => 'outcome_unknown']);
            $this->usage->observe($current->invocation_id, 'submission_unknown', ['provenance' => 'unknown', 'amount' => null, 'reason' => 'provider_submission_outcome_unknown']);
            $this->usage->mark($current->invocation_id, 'outcome_unknown', ['error_code' => 'provider_submission_outcome_unknown']);
        });
    }
}
