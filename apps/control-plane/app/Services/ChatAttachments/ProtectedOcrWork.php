<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Jobs\RunProtectedOcr;
use App\Services\Billing\BillingException;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\MistralOcrProvider;
use App\Services\Wiki\Conversion\MistralTextOnlyOcrProjection;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;

final class ProtectedOcrWork
{
    public function __construct(
        private readonly ProtectedOcrAttemptService $attempts,
        private readonly ProtectedOcrQueue $queue,
        private readonly ProtectedOcrInputPreparer $preparer,
        private readonly ProtectedOcrProviderInput $providerInput,
        private readonly ProtectedOcrBillingAdmission $billing,
        private readonly MistralOcrProvider $provider,
        private readonly MistralTextOnlyOcrProjection $projection,
    ) {}

    public function poll(#[\SensitiveParameter] array $proof): array
    {
        $attempt = DB::transaction(function () use ($proof): array {
            $attempt = $this->attempts->reserve($proof);
            if ($attempt['status'] === ProtectedOcrAttemptService::STATUS_RESERVED && $this->attempts->claimWorkDispatch($attempt['attempt_id'], $attempt['project_id'], $attempt['api_key_id'], $attempt['workspace_id'], $attempt['chat_id']) !== null) {
                $this->queue->push(new RunProtectedOcr($attempt['attempt_id']));
            }

            return $attempt;
        });
        $result = [
            'status' => 'pending',
            'input_id' => $attempt['input_id'],
            'attachment_id' => $attempt['attachment_id'],
            'revision' => $attempt['revision'],
            'sha256' => $attempt['original_sha256'],
            'bytes' => $attempt['original_bytes'],
            'turn_id' => $attempt['turn_id'],
        ];
        if ($attempt['status'] === ProtectedOcrAttemptService::STATUS_FAILED
            || ($attempt['status'] === ProtectedOcrAttemptService::STATUS_SUBMITTED
                && ($this->recoverSubmission($attempt['attempt_id']) || $attempt['submission_timed_out']))) {
            return [...$result, 'status' => 'failed'];
        }
        if ($attempt['status'] !== ProtectedOcrAttemptService::STATUS_COMPLETED) {
            return $result;
        }
        if ($attempt['billing_required'] && ! $this->billing->hasSettlement($attempt['attempt_id'])) {
            return [...$result, 'status' => 'failed'];
        }
        try {
            $text = $this->attempts->openReceipt(
                $this->scope($attempt) + array_intersect_key($proof, array_flip(['turn_id', 'claim_token', 'fence'])),
                fn (array $receipt, ?int $pages): string => $this->projection->project($receipt['response'], $pages),
            );
        } catch (WikiException|ConversionException) {
            return [...$result, 'status' => 'failed'];
        }

        return [...$result, 'status' => 'ready', 'text' => $text];
    }

    public function run(string $attemptId): void
    {
        if ($this->recoverSubmission($attemptId) || ! config('chat_attachments.protected_ocr_enabled')) {
            return;
        }
        $proof = $this->workerProof($attemptId);
        if ($proof === null) {
            return;
        }
        $scope = $this->scope($proof);
        try {
            $artifact = $this->attempts->prepareProviderArtifact($proof, $this->preparer, $this->providerInput);
            $this->provider->assertConfigured($artifact['prepared_bytes']);
            $url = $this->providerInput->temporaryUrl($attemptId, $artifact['storage_disk'], $artifact['prepared_storage_key'], $artifact['prepared_storage_version_id']);
            $submission = $this->attempts->markSubmitted($proof);
        } catch (BillingException|ConversionException|WikiException $exception) {
            if ($exception instanceof WikiException && in_array($exception->errorCode, ['protected_ocr_attempt_unavailable', 'protected_ocr_submission_already_consumed', 'forbidden_scope'], true)) {
                return;
            }
            $this->fail($scope, 'protected_ocr_preparation_or_admission_failed', ProtectedOcrAttemptService::STATUS_RESERVED);

            return;
        }

        try {
            $receipt = $this->provider->submitTextOnly($url, $artifact['prepared_bytes']);
        } catch (\Throwable) {
            if ($submission['billing_required']) {
                $this->billing->recordOutcome($attemptId, null);
            }
            $this->fail($scope, 'provider_submission_outcome_unknown', ProtectedOcrAttemptService::STATUS_SUBMITTED);

            return;
        }
        $pages = $receipt['response']['usage_info']['pages_processed'] ?? null;
        if ($submission['billing_required'] && ! $this->billing->recordOutcome($attemptId, is_int($pages) && $pages > 0 ? $pages : null)) {
            $this->fail($scope, 'protected_ocr_accounting_unavailable', ProtectedOcrAttemptService::STATUS_SUBMITTED);

            return;
        }
        try {
            $this->projection->project($receipt['response'], $artifact['prepared_pages'], $url);
            $this->attempts->storeReceipt($scope, $receipt);
        } catch (WikiException|ConversionException) {
            $this->fail($scope, 'protected_ocr_receipt_unavailable', ProtectedOcrAttemptService::STATUS_SUBMITTED);
        }
    }

    public function cleanup(string $attemptId): bool
    {
        if (! $this->providerInput->forgetExpired($attemptId)) {
            return false;
        }
        $this->billing->recordOutcome($attemptId, null);

        return true;
    }

    private function recoverSubmission(string $attemptId): bool
    {
        $attempt = DB::table('chat_protected_ocr_attempts')
            ->where('id', $attemptId)
            ->where('status', ProtectedOcrAttemptService::STATUS_SUBMITTED)
            ->where(function ($query): void {
                $query->whereRaw("submitted_at <= clock_timestamp() - INTERVAL '".ProtectedOcrProviderInput::SUBMISSION_WINDOW_SECONDS." seconds'")
                    ->orWhereExists(function ($invocation): void {
                        $invocation->selectRaw('1')->from('ai_invocations')
                            ->whereColumn('ai_invocations.attempt_id', 'chat_protected_ocr_attempts.id')
                            ->where('origin_type', 'turn')->where('purpose', 'ocr')->where('provider', 'mistral')
                            ->where('status', 'outcome_unknown');
                    });
            })
            ->first();
        if ($attempt === null) {
            return false;
        }

        if ($attempt->billing_required) {
            $this->billing->recordOutcome($attemptId, null);
        }
        $this->fail($this->scope(['attempt_id' => $attemptId, ...((array) $attempt)]), 'provider_submission_outcome_unknown', ProtectedOcrAttemptService::STATUS_SUBMITTED);

        return true;
    }

    private function workerProof(string $attemptId): ?array
    {
        $attempt = DB::table('chat_protected_ocr_attempts')->where('id', $attemptId)->where('status', ProtectedOcrAttemptService::STATUS_RESERVED)->first();
        if ($attempt === null) {
            return null;
        }
        $scope = $this->scope(['attempt_id' => $attemptId, ...((array) $attempt)]);
        $journal = DB::table('execution_turn_journal')
            ->where('turn_id', $attempt->turn_id)
            ->where('status', 'running')
            ->where('project_id', $scope['project_id'])
            ->where('api_key_id', $scope['api_key_id'])
            ->where('workspace_id', $scope['workspace_id'])
            ->where('chat_id', $scope['chat_id'])
            ->whereRaw('lease_expires_at > clock_timestamp()')
            ->first(['claim_token', 'fence']);
        if ($journal === null) {
            return null;
        }

        return $scope + ['turn_id' => (string) $attempt->turn_id, 'claim_token' => (string) $journal->claim_token, 'fence' => (int) $journal->fence];
    }

    private function scope(array $source): array
    {
        return array_intersect_key($source, array_flip(['attempt_id', 'project_id', 'api_key_id', 'workspace_id', 'chat_id']));
    }

    private function fail(array $scope, string $code, string $expectedStatus): void
    {
        try {
            $this->attempts->markFailed($scope, $code, $expectedStatus);
        } catch (WikiException $exception) {
            if ($exception->status !== 404) {
                throw $exception;
            }
        }
    }
}
