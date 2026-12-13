<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Models\ChatAttachment;
use App\Services\Tenancy\TenantLocks;
use App\Services\Wiki\Conversion\ConversionMemory;
use App\Services\Wiki\RawObjectStore;
use App\Services\Wiki\WikiException;
use Carbon\CarbonImmutable;
use Illuminate\Database\Query\Builder;
use Illuminate\Filesystem\AwsS3V3Adapter;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;

final class ProtectedOcrAttemptService
{
    public const string MODE_OCR_TEXT = 'ocr_text';

    public const string STATUS_RESERVED = 'reserved';

    public const string STATUS_SUBMITTED = 'submitted';

    public const string STATUS_COMPLETED = 'completed';

    public const string STATUS_FAILED = 'failed';

    public const string PREPARED_KIND_DIRECT = 'direct';

    public const string PREPARED_KIND_SPREADSHEET_PDF = 'spreadsheet_pdf';

    public const string PREPARED_KIND_DOCX_PDF = 'docx_pdf';

    public function __construct(
        private readonly TenantLocks $locks,
        private readonly ProtectedOcrReceipt $receipts,
        private readonly ProtectedOcrBillingAdmission $admission,
        private readonly RawObjectStore $objects,
    ) {}

    public function reserve(#[\SensitiveParameter] array $proof): array
    {
        $bound = $this->boundReserveProof($proof);

        return DB::transaction(function () use ($bound): array {
            $this->lockTenantChain($bound);
            $input = $this->lockedInput($bound['input_id'], $bound);
            if (! hash_equals((string) ($input->turn_id ?? ''), $bound['turn_id'])) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $journal = $this->lockedJournal($bound);
            $source = $this->lockedSource($bound['attachment_id'], $bound, $bound['revision']);
            if ($source === null) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $existingAttempt = $this->lockedAttemptForInput($bound);
            $databaseNow = $this->databaseNow();
            $this->assertActiveKeyAtDatabaseTime($bound, $databaseNow);
            $this->assertTenantChain($bound);
            $this->assertAcceptedUnexpired($input, $databaseNow);
            $this->assertTurnLive($journal, $databaseNow);
            $this->assertOcrPin($input, $bound['attachment_id'], $bound['revision'], $bound['original_sha256'], $bound['original_bytes'], $source, $databaseNow);
            if ($existingAttempt !== null) {
                $this->assertReserveAttemptPin($existingAttempt, $input, $bound);

                return $this->attemptArray($existingAttempt);
            }
            $id = 'pcr_'.Str::ulid();
            $expiresAt = CarbonImmutable::parse((string) $input->accepted_at)->addDays((int) $input->retention_days);
            DB::table('chat_protected_ocr_attempts')->insert([
                'id' => $id,
                'project_id' => $input->project_id,
                'workspace_id' => $input->workspace_id,
                'chat_id' => $input->chat_id,
                'input_id' => $input->id,
                'attachment_id' => $bound['attachment_id'],
                'revision' => $bound['revision'],
                'original_sha256' => $bound['original_sha256'],
                'original_bytes' => $bound['original_bytes'],
                'turn_id' => $input->turn_id,
                'api_key_id' => $input->api_key_id,
                'status' => self::STATUS_RESERVED,
                'submitted_at' => null,
                'completed_at' => null,
                'receipt_sealed' => null,
                'expires_at' => $expiresAt,
                'created_at' => $databaseNow,
                'updated_at' => $databaseNow,
            ]);
            $created = DB::table('chat_protected_ocr_attempts')->where('id', $id)->firstOrFail();

            return $this->attemptArray($created);
        });
    }

    public function markSubmitted(#[\SensitiveParameter] array $proof): array
    {
        $bound = $this->boundSubmissionProof($proof);

        return DB::transaction(function () use ($bound): array {
            $this->lockTenantChain($bound, true);
            $locator = $this->locateAttempt($bound);
            if (! hash_equals((string) $locator->turn_id, $bound['turn_id'])) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $input = $this->lockedInput($locator->input_id, $bound);
            $journal = $this->lockedJournal($bound);
            $source = $this->lockedSource($locator->attachment_id, $bound, (int) $locator->revision);
            if ($source === null) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $attempt = $this->lockedAttempt($bound);
            $this->assertAttemptPinConsistency($locator, $attempt);
            $databaseNow = $this->databaseNow();
            $this->assertActiveKeyAtDatabaseTime($bound, $databaseNow);
            $this->assertTenantChain($bound);
            $this->assertAcceptedUnexpired($input, $databaseNow);
            $this->assertAttemptUnexpired($attempt, $databaseNow);
            $this->assertAttemptInputConsistency($attempt, $input);
            if (! hash_equals((string) ($input->turn_id ?? ''), $bound['turn_id']) || ! hash_equals((string) $attempt->turn_id, $bound['turn_id'])) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $this->assertTurnLive($journal, $databaseNow);
            $this->assertOcrPin($input, (string) $attempt->attachment_id, (int) $attempt->revision, (string) $attempt->original_sha256, (int) $attempt->original_bytes, $source, $databaseNow);
            if ((string) $attempt->status !== self::STATUS_RESERVED) {
                throw new WikiException('protected_ocr_submission_already_consumed', 409);
            }
            $this->assertPreparedBinding($attempt, $source);
            $freshNow = $this->databaseNow();
            $this->assertAllLive($input, $journal, $attempt, $source, $freshNow);
            $this->assertActiveKeyAtDatabaseTime($bound, $freshNow);
            $this->assertTenantChain($bound);
            $this->assertPreparedObject($attempt, $source, $freshNow);
            $billingRequired = $this->admission->admit($bound, $attempt, $journal);
            $nowExpression = $this->nowExpression();
            $update = DB::table('chat_protected_ocr_attempts')
                ->where('id', $attempt->id)
                ->where('status', self::STATUS_RESERVED)
                ->whereRaw('expires_at > '.$nowExpression)
                ->whereExists(function ($query) use ($bound, $nowExpression): void {
                    $query->select(DB::raw(1))->from('chat_message_inputs')
                        ->whereColumn('chat_message_inputs.id', 'chat_protected_ocr_attempts.input_id')
                        ->where('chat_message_inputs.project_id', $bound['project_id'])
                        ->where('chat_message_inputs.api_key_id', $bound['api_key_id'])
                        ->where('chat_message_inputs.workspace_id', $bound['workspace_id'])
                        ->where('chat_message_inputs.chat_id', $bound['chat_id'])
                        ->where('chat_message_inputs.turn_id', $bound['turn_id'])
                        ->whereRaw('chat_message_inputs.accepted_at + chat_message_inputs.retention_days * INTERVAL \'1 day\' > '.$nowExpression);
                })
                ->whereExists(function ($query) use ($bound, $nowExpression): void {
                    $query->select(DB::raw(1))->from('execution_turn_journal')
                        ->whereColumn('execution_turn_journal.turn_id', 'chat_protected_ocr_attempts.turn_id')
                        ->where('execution_turn_journal.project_id', $bound['project_id'])
                        ->where('execution_turn_journal.workspace_id', $bound['workspace_id'])
                        ->where('execution_turn_journal.chat_id', $bound['chat_id'])
                        ->where('execution_turn_journal.api_key_id', $bound['api_key_id'])
                        ->where('execution_turn_journal.status', 'running')
                        ->where('execution_turn_journal.claim_token', $bound['claim_token'])
                        ->where('execution_turn_journal.fence', $bound['fence'])
                        ->whereRaw('execution_turn_journal.lease_expires_at > '.$nowExpression)
                        ->whereRaw("(execution_turn_journal.completion_payload->>'anonymize') = 'true'");
                })
                ->whereExists(function ($query) use ($bound, $nowExpression): void {
                    $query->select(DB::raw(1))->from('chat_attachments')
                        ->whereColumn('chat_attachments.id', 'chat_protected_ocr_attempts.attachment_id')
                        ->where('chat_attachments.project_id', $bound['project_id'])
                        ->where('chat_attachments.chat_id', $bound['chat_id'])
                        ->where('chat_attachments.workspace_id', $bound['workspace_id'])
                        ->where('chat_attachments.lifecycle', 'ready')
                        ->whereNull('chat_attachments.withdrawn_at')
                        ->whereRaw('chat_attachments.expires_at > '.$nowExpression);
                })
                ->whereExists(function ($query) use ($nowExpression): void {
                    $query->select(DB::raw(1))->from('chat_protected_ocr_provider_objects')
                        ->whereColumn('chat_protected_ocr_provider_objects.attempt_id', 'chat_protected_ocr_attempts.id')
                        ->whereColumn('chat_protected_ocr_provider_objects.storage_key', 'chat_protected_ocr_attempts.prepared_storage_key')
                        ->whereRaw('chat_protected_ocr_provider_objects.expires_at > '.$nowExpression." + INTERVAL '".ProtectedOcrProviderInput::SUBMISSION_WINDOW_SECONDS." seconds'");
                });
            $this->whereLiveActorScope($update, $bound, $nowExpression);
            $updated = $update->update(['status' => self::STATUS_SUBMITTED, 'submitted_at' => $freshNow, 'billing_required' => $billingRequired, 'updated_at' => $freshNow]);
            if ($updated !== 1) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $refreshed = DB::table('chat_protected_ocr_attempts')->where('id', $attempt->id)->firstOrFail();

            return $this->attemptArray($refreshed);
        });
    }

    public function storeReceipt(array $proof, #[\SensitiveParameter] array $receipt): array
    {
        $bound = $this->boundScopeProof($proof);

        return DB::transaction(function () use ($bound, $receipt): array {
            if (count($receipt) !== 2 || ! array_key_exists('response', $receipt) || ! array_key_exists('request_id', $receipt)) {
                throw new WikiException('protected_ocr_receipt_invalid', 503);
            }
            $this->lockTenantChain($bound);
            $locator = $this->locateAttempt($bound);
            $input = $this->lockedInput($locator->input_id, $bound);
            $attempt = $this->lockedAttempt($bound);
            $this->assertAttemptPinConsistency($locator, $attempt);
            $databaseNow = $this->databaseNow();
            $this->assertActiveKeyAtDatabaseTime($bound, $databaseNow);
            $this->assertTenantChain($bound);
            $this->assertAcceptedUnexpired($input, $databaseNow);
            $this->assertAttemptUnexpired($attempt, $databaseNow);
            $this->assertAttemptInputConsistency($attempt, $input);
            $context = $this->receiptContext($attempt);
            if ((string) $attempt->status === self::STATUS_COMPLETED) {
                return $this->attemptArray($attempt);
            }
            if ((string) $attempt->status !== self::STATUS_SUBMITTED) {
                throw new WikiException('protected_ocr_attempt_conflict', 409);
            }
            $sealed = $this->receipts->seal($receipt, $context);
            $freshNow = $this->databaseNow();
            $this->assertActiveKeyAtDatabaseTime($bound, $freshNow);
            $this->assertTenantChain($bound);
            $this->assertAcceptedUnexpired($input, $freshNow);
            $this->assertAttemptUnexpired($attempt, $freshNow);
            $nowExpression = $this->nowExpression();
            $update = DB::table('chat_protected_ocr_attempts')
                ->where('id', $attempt->id)
                ->where('status', self::STATUS_SUBMITTED)
                ->whereRaw('expires_at > '.$nowExpression)
                ->whereExists(function ($query) use ($bound, $nowExpression): void {
                    $query->select(DB::raw(1))->from('chat_message_inputs')
                        ->whereColumn('chat_message_inputs.id', 'chat_protected_ocr_attempts.input_id')
                        ->where('chat_message_inputs.project_id', $bound['project_id'])
                        ->where('chat_message_inputs.api_key_id', $bound['api_key_id'])
                        ->where('chat_message_inputs.workspace_id', $bound['workspace_id'])
                        ->where('chat_message_inputs.chat_id', $bound['chat_id'])
                        ->whereRaw('chat_message_inputs.accepted_at + chat_message_inputs.retention_days * INTERVAL \'1 day\' > '.$nowExpression);
                });
            $this->whereLiveActorScope($update, $bound, $nowExpression);
            $updated = $update->update(['status' => self::STATUS_COMPLETED, 'completed_at' => $freshNow, 'receipt_sealed' => $sealed, 'updated_at' => $freshNow]);
            if ($updated !== 1) {
                throw new WikiException('protected_ocr_attempt_conflict', 409);
            }
            $refreshed = DB::table('chat_protected_ocr_attempts')->where('id', $attempt->id)->firstOrFail();

            return $this->attemptArray($refreshed);
        });
    }

    public function prepareProviderArtifact(#[\SensitiveParameter] array $proof, ProtectedOcrInputPreparer $preparer, ProtectedOcrProviderInput $providerInput): array
    {
        $locator = $this->snapshotLocatorForReservedAttempt($proof);
        $reused = $this->verifiedBoundDocxArtifact($proof, $locator);
        if ($reused !== null) {
            return $reused;
        }
        $document = $preparer->prepareSnapshot($locator);
        try {
            $validate = function () use ($proof, $locator): void {
                if ($this->snapshotLocatorForReservedAttempt($proof) !== $locator) {
                    throw new WikiException('protected_ocr_attempt_unavailable', 404);
                }
            };

            return $providerInput->store($locator, $document, $validate, function (array $stored) use ($proof, $document): array {
                $this->bindPreparedArtifact($proof, $stored + [
                    'prepared_kind' => $document->metadata['prepared_kind'],
                    'source_format' => $document->metadata['source_format'],
                    'prepared_sha256' => $document->metadata['prepared_sha256'],
                    'prepared_bytes' => $document->metadata['prepared_bytes'],
                    'prepared_pages' => $document->metadata['pages'] ?? null,
                ]);

                return $stored + ['prepared_bytes' => $document->metadata['prepared_bytes'], 'prepared_pages' => $document->metadata['pages'] ?? null];
            });
        } finally {
            $document->remove();
        }
    }

    private function verifiedBoundDocxArtifact(array $proof, array $locator): ?array
    {
        $bound = $this->boundSubmissionProof($proof);

        return DB::transaction(function () use ($bound, $locator): ?array {
            $this->lockTenantChain($bound);
            $located = $this->locateAttempt($bound);
            if (! hash_equals((string) $located->turn_id, $bound['turn_id'])) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $input = $this->lockedInput($located->input_id, $bound);
            $journal = $this->lockedJournal($bound);
            $source = $this->lockedSource($located->attachment_id, $bound, (int) $located->revision);
            if ($source === null) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $attempt = $this->lockedAttempt($bound);
            $this->assertAttemptPinConsistency($located, $attempt);
            if (($attempt->prepared_kind ?? null) === null || (string) $attempt->prepared_kind !== self::PREPARED_KIND_DOCX_PDF) {
                return null;
            }
            $databaseNow = $this->databaseNow();
            $this->assertActiveKeyAtDatabaseTime($bound, $databaseNow);
            $this->assertTenantChain($bound);
            $this->assertAcceptedUnexpired($input, $databaseNow);
            $this->assertAttemptUnexpired($attempt, $databaseNow);
            $this->assertAttemptInputConsistency($attempt, $input);
            if (! hash_equals((string) ($input->turn_id ?? ''), $bound['turn_id']) || ! hash_equals((string) $attempt->turn_id, $bound['turn_id'])) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $this->assertTurnLive($journal, $databaseNow);
            $this->assertOcrPin($input, (string) $attempt->attachment_id, (int) $attempt->revision, (string) $attempt->original_sha256, (int) $attempt->original_bytes, $source, $databaseNow);
            if ((string) $attempt->status !== self::STATUS_RESERVED) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            if (! hash_equals((string) ($locator['attempt_id'] ?? ''), (string) $attempt->id) || ! hash_equals((string) ($locator['input_id'] ?? ''), (string) $attempt->input_id) || ! hash_equals((string) ($locator['attachment_id'] ?? ''), (string) $attempt->attachment_id) || (int) ($locator['revision'] ?? 0) !== (int) $attempt->revision || (int) ($locator['original_bytes'] ?? 0) !== (int) $attempt->original_bytes || ! hash_equals((string) ($locator['original_sha256'] ?? ''), (string) $attempt->original_sha256) || ! hash_equals((string) ($locator['turn_id'] ?? ''), (string) $attempt->turn_id)) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $this->assertPreparedBinding($attempt, $source);
            $freshNow = $this->databaseNow();
            $this->assertAllLive($input, $journal, $attempt, $source, $freshNow);
            $this->assertActiveKeyAtDatabaseTime($bound, $freshNow);
            $this->assertTenantChain($bound);
            $this->assertPreparedObject($attempt, $source, $freshNow);

            return [
                'storage_disk' => (string) $source->storage_disk,
                'prepared_storage_key' => (string) $attempt->prepared_storage_key,
                'prepared_storage_version_id' => $attempt->prepared_storage_version_id === null ? null : (string) $attempt->prepared_storage_version_id,
                'prepared_bytes' => (int) $attempt->prepared_bytes,
                'prepared_pages' => (int) $attempt->prepared_pages,
            ];
        });
    }

    private function bindPreparedArtifact(#[\SensitiveParameter] array $proof, #[\SensitiveParameter] array $artifact): array
    {
        $bound = $this->boundSubmissionProof($proof);
        $values = $this->boundArtifact($artifact);

        return DB::transaction(function () use ($bound, $values): array {
            $this->lockTenantChain($bound);
            $locator = $this->locateAttempt($bound);
            if (! hash_equals((string) $locator->turn_id, $bound['turn_id'])) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $input = $this->lockedInput($locator->input_id, $bound);
            $journal = $this->lockedJournal($bound);
            $source = $this->lockedSource($locator->attachment_id, $bound, (int) $locator->revision);
            if ($source === null) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $attempt = $this->lockedAttempt($bound);
            $this->assertAttemptPinConsistency($locator, $attempt);
            $databaseNow = $this->databaseNow();
            $this->assertActiveKeyAtDatabaseTime($bound, $databaseNow);
            $this->assertTenantChain($bound);
            $this->assertAcceptedUnexpired($input, $databaseNow);
            $this->assertAttemptUnexpired($attempt, $databaseNow);
            $this->assertAttemptInputConsistency($attempt, $input);
            $this->assertTurnLive($journal, $databaseNow);
            $this->assertOcrPin($input, (string) $attempt->attachment_id, (int) $attempt->revision, (string) $attempt->original_sha256, (int) $attempt->original_bytes, $source, $databaseNow);
            if ((string) $attempt->status !== self::STATUS_RESERVED) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $this->assertArtifactMatchesSource($values, $attempt, $source);
            $this->assertArtifactObject($values);
            if ($this->sameArtifact($attempt, $values)) {
                return $this->attemptArray($attempt);
            }
            if (($attempt->prepared_kind ?? null) !== null) {
                throw new WikiException('protected_ocr_prepared_artifact_conflict', 409);
            }
            $freshNow = $this->databaseNow();
            $this->assertAllLive($input, $journal, $attempt, $source, $freshNow);
            $updated = DB::table('chat_protected_ocr_attempts')
                ->where('id', $attempt->id)
                ->where('status', self::STATUS_RESERVED)
                ->whereNull('prepared_kind')
                ->update([
                    'prepared_kind' => $values['prepared_kind'],
                    'prepared_source_format' => $values['source_format'],
                    'prepared_sha256' => $values['prepared_sha256'],
                    'prepared_bytes' => $values['prepared_bytes'],
                    'prepared_pages' => $values['prepared_pages'],
                    'prepared_storage_key' => $values['prepared_storage_key'],
                    'prepared_storage_version_id' => $values['prepared_storage_version_id'],
                    'updated_at' => $freshNow,
                ]);
            if ($updated !== 1) {
                throw new WikiException('protected_ocr_prepared_artifact_conflict', 409);
            }
            $refreshed = DB::table('chat_protected_ocr_attempts')->where('id', $attempt->id)->firstOrFail();

            return $this->attemptArray($refreshed);
        });
    }

    public function markFailed(array $proof, string $failureCode, string $expectedStatus): array
    {
        $bound = $this->boundScopeProof($proof);
        if (preg_match('/^[a-z0-9_]{1,64}$/D', $failureCode) !== 1) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }

        return DB::transaction(function () use ($bound, $failureCode, $expectedStatus): array {
            $this->lockTenantChain($bound);
            $locator = $this->locateAttempt($bound);
            $input = $this->lockedInput($locator->input_id, $bound);
            $attempt = $this->lockedAttempt($bound);
            $this->assertAttemptPinConsistency($locator, $attempt);
            $this->assertAttemptInputConsistency($attempt, $input);
            if ((string) $attempt->status !== $expectedStatus) {
                return $this->attemptArray($attempt);
            }
            $updated = DB::table('chat_protected_ocr_attempts')
                ->where('id', $attempt->id)
                ->whereIn('status', [self::STATUS_RESERVED, self::STATUS_SUBMITTED])
                ->update([
                    'status' => self::STATUS_FAILED,
                    'completed_at' => $this->databaseNow(),
                    'failure_code' => $failureCode,
                    'receipt_sealed' => null,
                    'updated_at' => $this->databaseNow(),
                ]);
            if ($updated !== 1) {
                throw new WikiException('protected_ocr_attempt_conflict', 409);
            }
            $refreshed = DB::table('chat_protected_ocr_attempts')->where('id', $attempt->id)->firstOrFail();

            return $this->attemptArray($refreshed);
        });
    }

    public function claimWorkDispatch(string $attemptId, string $projectId, string $apiKeyId, string $workspaceId, string $chatId): ?array
    {
        return DB::transaction(function () use ($attemptId, $projectId, $apiKeyId, $workspaceId, $chatId): ?array {
            $attempt = DB::table('chat_protected_ocr_attempts')
                ->where('id', $attemptId)
                ->where('project_id', $projectId)
                ->where('api_key_id', $apiKeyId)
                ->where('workspace_id', $workspaceId)
                ->where('chat_id', $chatId)
                ->where('status', self::STATUS_RESERVED)
                ->lockForUpdate()
                ->first();
            if ($attempt === null) {
                return null;
            }
            $now = $this->databaseNow();
            $staleBefore = $now->subSeconds(max(1, (int) config('chat_attachments.protected_ocr_work_claim_seconds', 300)));
            $claimed = DB::table('chat_protected_ocr_attempts')
                ->where('id', $attempt->id)
                ->where('status', self::STATUS_RESERVED)
                ->where(function ($query) use ($staleBefore): void {
                    $query->whereNull('work_queued_at')->orWhere('work_queued_at', '<=', $staleBefore);
                })
                ->update(['work_queued_at' => $now, 'updated_at' => $now]);
            if ($claimed !== 1) {
                return null;
            }

            return [
                'attempt_id' => (string) $attempt->id,
                'project_id' => (string) $attempt->project_id,
                'api_key_id' => (string) $attempt->api_key_id,
                'workspace_id' => (string) $attempt->workspace_id,
                'chat_id' => (string) $attempt->chat_id,
                'turn_id' => (string) $attempt->turn_id,
            ];
        });
    }

    public function openReceipt(#[\SensitiveParameter] array $proof, ?\Closure $project = null): array|string
    {
        $bound = $this->boundSubmissionProof($proof);

        return DB::transaction(function () use ($bound, $project): array|string {
            $this->lockTenantChain($bound);
            $locator = $this->locateAttempt($bound);
            if (! hash_equals((string) $locator->turn_id, $bound['turn_id'])) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $input = $this->lockedInput($locator->input_id, $bound);
            $journal = $this->lockedJournal($bound);
            $source = $this->lockedSource($locator->attachment_id, $bound, (int) $locator->revision);
            if ($source === null) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $attempt = $this->lockedAttempt($bound);
            $this->assertAttemptPinConsistency($locator, $attempt);
            $databaseNow = $this->databaseNow();
            $this->assertActiveKeyAtDatabaseTime($bound, $databaseNow);
            $this->assertTenantChain($bound);
            $this->assertAcceptedUnexpired($input, $databaseNow);
            $this->assertAttemptUnexpired($attempt, $databaseNow);
            $this->assertAttemptInputConsistency($attempt, $input);
            if (! hash_equals((string) ($input->turn_id ?? ''), $bound['turn_id']) || ! hash_equals((string) $attempt->turn_id, $bound['turn_id'])) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $this->assertTurnLive($journal, $databaseNow);
            $this->assertOcrPin($input, (string) $attempt->attachment_id, (int) $attempt->revision, (string) $attempt->original_sha256, (int) $attempt->original_bytes, $source, $databaseNow);
            if ((string) $attempt->status !== self::STATUS_COMPLETED || ($attempt->receipt_sealed ?? null) === null || (string) $attempt->receipt_sealed === '') {
                throw new WikiException('protected_ocr_receipt_unavailable', 404);
            }
            $freshNow = $this->databaseNow();
            $this->assertAllLive($input, $journal, $attempt, $source, $freshNow);
            $this->assertActiveKeyAtDatabaseTime($bound, $freshNow);
            $this->assertTenantChain($bound);
            $receipt = $this->receipts->open((string) $attempt->receipt_sealed, $this->receiptContext($attempt));
            $opened = $project === null ? $receipt : $project($receipt, $attempt->prepared_pages === null ? null : (int) $attempt->prepared_pages);
            $afterNow = $this->databaseNow();
            $this->assertAllLive($input, $journal, $attempt, $source, $afterNow);
            $this->assertActiveKeyAtDatabaseTime($bound, $afterNow);
            $this->assertTenantChain($bound);

            return $opened;
        });
    }

    public function snapshotLocatorForReservedAttempt(#[\SensitiveParameter] array $proof): array
    {
        $bound = $this->boundSubmissionProof($proof);

        return DB::transaction(function () use ($bound): array {
            $this->lockTenantChain($bound);
            $locator = $this->locateAttempt($bound);
            if (! hash_equals((string) $locator->turn_id, $bound['turn_id'])) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $input = $this->lockedInput($locator->input_id, $bound);
            $journal = $this->lockedJournal($bound);
            $source = $this->lockedSource($locator->attachment_id, $bound, (int) $locator->revision);
            if ($source === null) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $attempt = $this->lockedAttempt($bound);
            $this->assertAttemptPinConsistency($locator, $attempt);
            $databaseNow = $this->databaseNow();
            $this->assertActiveKeyAtDatabaseTime($bound, $databaseNow);
            $this->assertTenantChain($bound);
            $this->assertAcceptedUnexpired($input, $databaseNow);
            $this->assertAttemptUnexpired($attempt, $databaseNow);
            $this->assertAttemptInputConsistency($attempt, $input);
            if (! hash_equals((string) ($input->turn_id ?? ''), $bound['turn_id']) || ! hash_equals((string) $attempt->turn_id, $bound['turn_id'])) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $this->assertTurnLive($journal, $databaseNow);
            $this->assertOcrPin($input, (string) $attempt->attachment_id, (int) $attempt->revision, (string) $attempt->original_sha256, (int) $attempt->original_bytes, $source, $databaseNow);
            if ((string) $attempt->status !== self::STATUS_RESERVED) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            [, $private] = $this->snapshotEntries($input);
            $privateEntry = null;
            $privateHits = 0;
            foreach ($private as $entry) {
                $entryId = is_array($entry) ? ($entry['attachment_id'] ?? null) : null;
                if (is_string($entryId) && $entryId === (string) $attempt->attachment_id) {
                    $privateEntry = $entry;
                    $privateHits++;
                }
            }
            if (! is_array($privateEntry) || $privateHits !== 1) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $disk = $privateEntry['storage_disk'] ?? null;
            $storageKey = $privateEntry['storage_key'] ?? null;
            $versionId = array_key_exists('storage_version_id', $privateEntry) ? $privateEntry['storage_version_id'] : null;
            if (! is_string($disk) || $disk === '' || str_contains($disk, "\0") || ! is_string($storageKey) || $storageKey === '' || str_contains($storageKey, "\0")) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            if ($versionId !== null && (! is_string($versionId) || $versionId === '' || str_contains($versionId, "\0"))) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $expectedKey = 'chat-message-inputs/'.(string) $attempt->project_id.'/'.(string) $attempt->workspace_id.'/'.(string) $attempt->chat_id.'/'.(string) $attempt->input_id.'/'.(string) $attempt->attachment_id;
            if (! hash_equals($expectedKey, $storageKey) || ! hash_equals((string) $source->storage_disk, $disk)) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            $privateMime = $privateEntry['mime_type'] ?? null;
            if (! is_string($privateMime) || ! hash_equals((string) $source->mime_type, $privateMime)) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            if (! app()->environment('testing')) {
                try {
                    $storage = Storage::disk($disk);
                } catch (\Throwable) {
                    throw new WikiException('protected_ocr_attempt_unavailable', 404);
                }
                if (! $storage instanceof AwsS3V3Adapter) {
                    throw new WikiException('protected_ocr_attempt_unavailable', 404);
                }
            }
            $sourceFormat = is_array($source->metadata) ? ($source->metadata['format'] ?? null) : null;

            return [
                'attempt_id' => (string) $attempt->id,
                'project_id' => (string) $attempt->project_id,
                'api_key_id' => (string) $attempt->api_key_id,
                'workspace_id' => (string) $attempt->workspace_id,
                'chat_id' => (string) $attempt->chat_id,
                'input_id' => (string) $attempt->input_id,
                'attachment_id' => (string) $attempt->attachment_id,
                'revision' => (int) $attempt->revision,
                'original_sha256' => (string) $attempt->original_sha256,
                'original_bytes' => (int) $attempt->original_bytes,
                'turn_id' => (string) $attempt->turn_id,
                'storage_disk' => $disk,
                'storage_key' => $storageKey,
                'storage_version_id' => $versionId,
                'expires_at' => $attempt->expires_at,
                'source_format' => $sourceFormat,
                'source_mime_type' => (string) $source->mime_type,
                'private_mime_type' => is_string($privateMime) ? $privateMime : null,
            ];
        });
    }

    public function pruneExpired(): int
    {
        $nowExpression = $this->nowExpression();

        return DB::table('chat_protected_ocr_attempts')
            ->whereRaw('expires_at <= '.$nowExpression)
            ->whereNotNull('receipt_sealed')
            ->update(['receipt_sealed' => null, 'updated_at' => DB::raw($nowExpression)]);
    }

    private function boundArtifact(#[\SensitiveParameter] array $artifact): array
    {
        $keys = ['prepared_kind', 'source_format', 'prepared_sha256', 'prepared_bytes', 'prepared_pages', 'storage_disk', 'prepared_storage_key', 'prepared_storage_version_id'];
        if (count($artifact) !== count($keys)) {
            throw new WikiException('missing_provenance', 403);
        }
        foreach ($keys as $key) {
            if (! array_key_exists($key, $artifact)) {
                throw new WikiException('missing_provenance', 403);
            }
        }
        if (! in_array($artifact['prepared_kind'], [self::PREPARED_KIND_DIRECT, self::PREPARED_KIND_SPREADSHEET_PDF, self::PREPARED_KIND_DOCX_PDF], true)) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        if (! in_array($artifact['source_format'], ['pdf', 'docx', 'csv', 'xlsx'], true)) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        $sha = $artifact['prepared_sha256'];
        if (! is_string($sha) || preg_match('/^[0-9a-f]{64}$/D', $sha) !== 1) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        $bytes = $artifact['prepared_bytes'];
        $pages = $artifact['prepared_pages'];
        if (! is_int($bytes) || $bytes < 1 || $bytes > (int) config('wiki_conversion.mistral.max_document_bytes', 50000000)) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        if ($pages !== null && (! is_int($pages) || $pages < 1)) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        if (($artifact['prepared_kind'] === self::PREPARED_KIND_SPREADSHEET_PDF || $artifact['prepared_kind'] === self::PREPARED_KIND_DOCX_PDF) && $pages === null) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        foreach (['storage_disk', 'prepared_storage_key'] as $key) {
            $value = $artifact[$key];
            if (! is_string($value) || $value === '' || strlen($value) > 255 || str_contains($value, "\0")) {
                throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
            }
        }
        $version = $artifact['prepared_storage_version_id'];
        if ($version !== null && (! is_string($version) || $version === '' || strlen($version) > 255 || str_contains($version, "\0"))) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }

        return [
            'prepared_kind' => $artifact['prepared_kind'],
            'source_format' => $artifact['source_format'],
            'prepared_sha256' => $sha,
            'prepared_bytes' => $bytes,
            'prepared_pages' => $pages,
            'storage_disk' => $artifact['storage_disk'],
            'prepared_storage_key' => $artifact['prepared_storage_key'],
            'prepared_storage_version_id' => $version,
        ];
    }

    private function assertArtifactMatchesSource(#[\SensitiveParameter] array $values, object $attempt, ChatAttachment $source): void
    {
        $format = is_array($source->metadata) ? ($source->metadata['format'] ?? null) : null;
        if (! is_string($format) || ! hash_equals($format, $values['source_format'])) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        $kind = $values['prepared_kind'];
        if ($kind === self::PREPARED_KIND_DIRECT && $format !== 'pdf') {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        if ($kind === self::PREPARED_KIND_DOCX_PDF && ($format !== 'docx' || $values['prepared_pages'] === null)) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        if ($kind === self::PREPARED_KIND_SPREADSHEET_PDF && ! in_array($format, ['csv', 'xlsx'], true)) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        if ($kind === self::PREPARED_KIND_DIRECT && (! hash_equals((string) $attempt->original_sha256, $values['prepared_sha256']) || (int) $attempt->original_bytes !== $values['prepared_bytes'])) {
            throw new WikiException('attachment_checksum_mismatch', 409);
        }
        if ($kind !== self::PREPARED_KIND_DIRECT && hash_equals((string) $attempt->original_sha256, $values['prepared_sha256'])) {
            throw new WikiException('attachment_checksum_mismatch', 409);
        }
        $expectedKey = $this->expectedPreparedStorageKey($attempt, $values);
        if ($expectedKey === null || ! hash_equals($expectedKey, $values['prepared_storage_key'])) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        if (! hash_equals((string) $source->storage_disk, $values['storage_disk'])) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
    }

    private function expectedPreparedStorageKey(object $attempt, #[\SensitiveParameter] array $values): ?string
    {
        foreach (['project_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id'] as $key) {
            $value = $attempt->{$key} ?? null;
            if (! is_string($value) || $value === '' || str_contains($value, "\0") || str_contains($value, '/')) {
                return null;
            }
        }

        return 'chat-protected-ocr/'.$attempt->project_id.'/'.$attempt->workspace_id.'/'.$attempt->chat_id.'/'.$attempt->input_id.'/'.$attempt->attachment_id.'/'.(int) $attempt->revision.'/'.$values['prepared_sha256'];
    }

    private function assertArtifactObject(#[\SensitiveParameter] array $values): void
    {
        try {
            $storage = Storage::disk($values['storage_disk']);
        } catch (\Throwable) {
            throw new WikiException('protected_ocr_prepared_artifact_unavailable', 503);
        }
        if (! app()->environment('testing') && ! $storage instanceof AwsS3V3Adapter) {
            throw new WikiException('protected_ocr_prepared_artifact_unavailable', 503);
        }
        try {
            $verified = $this->objects->verify($values['storage_disk'], $values['prepared_storage_key'], $values['prepared_storage_version_id'], $values['prepared_sha256'], $values['prepared_bytes']);
            if ($verified['version_id'] !== $values['prepared_storage_version_id']) {
                throw new WikiException('protected_ocr_prepared_artifact_unavailable', 503);
            }
        } catch (WikiException $error) {
            throw new WikiException('protected_ocr_prepared_artifact_unavailable', 503);
        }
    }

    private function sameArtifact(object $attempt, #[\SensitiveParameter] array $values): bool
    {
        return ($attempt->prepared_kind ?? null) === $values['prepared_kind']
            && ($attempt->prepared_source_format ?? null) === $values['source_format']
            && hash_equals((string) ($attempt->prepared_sha256 ?? ''), $values['prepared_sha256'])
            && (int) ($attempt->prepared_bytes ?? 0) === $values['prepared_bytes']
            && ($attempt->prepared_pages === null ? null : (int) $attempt->prepared_pages) === $values['prepared_pages']
            && hash_equals((string) ($attempt->prepared_storage_key ?? ''), $values['prepared_storage_key'])
            && ($attempt->prepared_storage_version_id === null ? null : (string) $attempt->prepared_storage_version_id) === $values['prepared_storage_version_id'];
    }

    private function assertPreparedBinding(object $attempt, ChatAttachment $source): void
    {
        $kind = $attempt->prepared_kind ?? null;
        if (! is_string($kind) || ! in_array($kind, [self::PREPARED_KIND_DIRECT, self::PREPARED_KIND_SPREADSHEET_PDF, self::PREPARED_KIND_DOCX_PDF], true)) {
            throw new WikiException('protected_ocr_prepared_artifact_required', 409);
        }
        if (($attempt->prepared_object_pruned_at ?? null) !== null || ! is_string($attempt->prepared_storage_key ?? null) || $attempt->prepared_storage_key === '') {
            throw new WikiException('protected_ocr_prepared_artifact_required', 409);
        }
        $format = is_array($source->metadata) ? ($source->metadata['format'] ?? null) : null;
        if (! is_string($format) || ! hash_equals($format, (string) $attempt->prepared_source_format)) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
        if ($kind === self::PREPARED_KIND_DIRECT) {
            if ($format !== 'pdf'
                || ! hash_equals((string) $attempt->original_sha256, (string) $attempt->prepared_sha256)
                || (int) $attempt->original_bytes !== (int) $attempt->prepared_bytes) {
                throw new WikiException('attachment_checksum_mismatch', 409);
            }

            return;
        }
        if ($kind === self::PREPARED_KIND_DOCX_PDF) {
            if ($format !== 'docx' || (int) ($attempt->prepared_pages ?? 0) < 1 || hash_equals((string) $attempt->original_sha256, (string) $attempt->prepared_sha256)) {
                throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
            }

            return;
        }
        if (! in_array($format, ['csv', 'xlsx'], true) || (int) ($attempt->prepared_pages ?? 0) < 1) {
            throw new WikiException('protected_ocr_prepared_artifact_invalid', 422);
        }
    }

    private function assertPreparedObject(object $attempt, ChatAttachment $source, CarbonImmutable $now): void
    {
        $values = $this->boundArtifact([
            'prepared_kind' => $attempt->prepared_kind,
            'source_format' => $attempt->prepared_source_format,
            'storage_disk' => $source->storage_disk,
            'prepared_storage_key' => $attempt->prepared_storage_key,
            'prepared_storage_version_id' => $attempt->prepared_storage_version_id,
            'prepared_sha256' => $attempt->prepared_sha256,
            'prepared_bytes' => (int) $attempt->prepared_bytes,
            'prepared_pages' => $attempt->prepared_pages === null ? null : (int) $attempt->prepared_pages,
        ]);
        $this->assertArtifactMatchesSource($values, $attempt, $source);
        $cleanupDeadline = DB::table('chat_protected_ocr_provider_objects')->where('attempt_id', $attempt->id)->where('storage_disk', $values['storage_disk'])->where('storage_key', $values['prepared_storage_key'])->value('expires_at');
        if ($cleanupDeadline === null || CarbonImmutable::parse($cleanupDeadline)->lessThanOrEqualTo($now->addSeconds(ProtectedOcrProviderInput::SUBMISSION_WINDOW_SECONDS))) {
            throw new WikiException('protected_ocr_prepared_artifact_unavailable', 503);
        }
        $this->assertArtifactObject($values);
    }

    private function boundReserveProof(#[\SensitiveParameter] array $proof): array
    {
        if (count($proof) !== 12) {
            throw new WikiException('missing_provenance', 403);
        }
        foreach (['project_id', 'api_key_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id', 'revision', 'original_sha256', 'original_bytes', 'turn_id', 'claim_token', 'fence'] as $key) {
            if (! array_key_exists($key, $proof)) {
                throw new WikiException('missing_provenance', 403);
            }
        }
        foreach (['project_id', 'api_key_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id', 'turn_id', 'claim_token'] as $key) {
            if (! $this->boundedId($proof[$key])) {
                throw new WikiException('missing_provenance', 403);
            }
        }
        $revision = $proof['revision'];
        $bytes = $proof['original_bytes'];
        $fence = $proof['fence'];
        if (! is_int($revision) || $revision < 1 || ! is_int($bytes) || $bytes < 1 || $bytes > (int) config('chat_attachments.max_original_bytes') || ! is_int($fence) || $fence < 1) {
            throw new WikiException('missing_provenance', 403);
        }
        $sha256 = $proof['original_sha256'];
        if (! is_string($sha256) || preg_match('/^[0-9a-f]{64}$/D', $sha256) !== 1) {
            throw new WikiException('missing_provenance', 403);
        }

        return [
            'project_id' => $proof['project_id'],
            'api_key_id' => $proof['api_key_id'],
            'workspace_id' => $proof['workspace_id'],
            'chat_id' => $proof['chat_id'],
            'input_id' => $proof['input_id'],
            'attachment_id' => $proof['attachment_id'],
            'revision' => $revision,
            'original_sha256' => $sha256,
            'original_bytes' => $bytes,
            'turn_id' => $proof['turn_id'],
            'claim_token' => $proof['claim_token'],
            'fence' => $fence,
        ];
    }

    private function boundSubmissionProof(#[\SensitiveParameter] array $proof): array
    {
        if (count($proof) !== 8) {
            throw new WikiException('missing_provenance', 403);
        }
        foreach (['project_id', 'api_key_id', 'workspace_id', 'chat_id', 'attempt_id', 'turn_id', 'claim_token', 'fence'] as $key) {
            if (! array_key_exists($key, $proof)) {
                throw new WikiException('missing_provenance', 403);
            }
        }
        foreach (['project_id', 'api_key_id', 'workspace_id', 'chat_id', 'attempt_id', 'turn_id', 'claim_token'] as $key) {
            if (! $this->boundedId($proof[$key])) {
                throw new WikiException('missing_provenance', 403);
            }
        }
        if (! is_int($proof['fence']) || $proof['fence'] < 1) {
            throw new WikiException('missing_provenance', 403);
        }

        return [
            'project_id' => $proof['project_id'],
            'api_key_id' => $proof['api_key_id'],
            'workspace_id' => $proof['workspace_id'],
            'chat_id' => $proof['chat_id'],
            'attempt_id' => $proof['attempt_id'],
            'turn_id' => $proof['turn_id'],
            'claim_token' => $proof['claim_token'],
            'fence' => $proof['fence'],
        ];
    }

    private function boundScopeProof(array $proof): array
    {
        if (count($proof) !== 5) {
            throw new WikiException('missing_provenance', 403);
        }
        foreach (['project_id', 'api_key_id', 'workspace_id', 'chat_id', 'attempt_id'] as $key) {
            if (! array_key_exists($key, $proof) || ! $this->boundedId($proof[$key])) {
                throw new WikiException('missing_provenance', 403);
            }
        }

        return [
            'project_id' => $proof['project_id'],
            'api_key_id' => $proof['api_key_id'],
            'workspace_id' => $proof['workspace_id'],
            'chat_id' => $proof['chat_id'],
            'attempt_id' => $proof['attempt_id'],
        ];
    }

    private function boundedId(mixed $value): bool
    {
        return is_string($value) && $value !== '' && strlen($value) <= 128 && trim($value) === $value && ! str_contains($value, "\0");
    }

    private function lockTenantChain(#[\SensitiveParameter] array $bound, bool $forGrant = false): void
    {
        $companyId = DB::table('projects')->where('id', $bound['project_id'])->value('company_id');
        $live = $companyId !== null
            && DB::table('companies')->where('id', $companyId)->whereNull('deleted_at')->sharedLock()->first(['id']) !== null
            && DB::table('projects')->where('id', $bound['project_id'])->where('company_id', $companyId)->whereNull('deleted_at')->sharedLock()->first(['id']) !== null
            && ($forGrant
                ? $this->locks->lockLiveApiKeyExclusiveForContent($bound['project_id'], $bound['api_key_id'])
                : $this->locks->lockLiveApiKeyForContent($bound['project_id'], $bound['api_key_id']))
            && $this->locks->lockLiveWorkspaceForContent($bound['project_id'], $bound['workspace_id'])
            && $this->locks->lockLiveChatForContent($bound['project_id'], $bound['workspace_id'], $bound['chat_id']);
        if (! $live) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
    }

    private function assertActiveKeyAtDatabaseTime(#[\SensitiveParameter] array $bound, CarbonImmutable $databaseNow): void
    {
        $active = DB::table('api_keys')
            ->where('id', $bound['api_key_id'])
            ->where('project_id', $bound['project_id'])
            ->whereNull('revoked_at')
            ->where(function ($query) use ($databaseNow): void {
                $query->whereNull('expires_at')->orWhere('expires_at', '>', $databaseNow);
            })
            ->exists();
        if (! $active) {
            throw new WikiException('forbidden_scope', 403);
        }
    }

    private function whereLiveActorScope(Builder $query, #[\SensitiveParameter] array $bound, string $nowExpression): void
    {
        $query->whereExists(function ($query) use ($bound, $nowExpression): void {
            $query->select(DB::raw(1))->from('api_keys')
                ->whereColumn('api_keys.id', 'chat_protected_ocr_attempts.api_key_id')
                ->where('api_keys.project_id', $bound['project_id'])
                ->whereNull('api_keys.revoked_at')
                ->where(function ($query) use ($nowExpression): void {
                    $query->whereNull('api_keys.expires_at')->orWhereRaw('api_keys.expires_at > '.$nowExpression);
                });
        })->whereExists(function ($query) use ($bound): void {
            $query->select(DB::raw(1))->from('chats as c')
                ->join('workspaces as w', 'w.id', '=', 'c.workspace_id')
                ->join('projects as p', 'p.id', '=', 'w.project_id')
                ->join('companies as co', 'co.id', '=', 'p.company_id')
                ->whereColumn('c.id', 'chat_protected_ocr_attempts.chat_id')
                ->where('c.workspace_id', $bound['workspace_id'])
                ->where('c.project_id', $bound['project_id'])
                ->where('w.project_id', $bound['project_id'])
                ->whereNull('c.deleted_at')->whereNull('w.deleted_at')->whereNull('p.deleted_at')->whereNull('co.deleted_at');
        });
    }

    private function databaseNow(): CarbonImmutable
    {
        return CarbonImmutable::parse(DB::scalar(DB::getDriverName() === 'pgsql' ? 'SELECT clock_timestamp()' : 'SELECT CURRENT_TIMESTAMP'));
    }

    private function nowExpression(): string
    {
        return DB::getDriverName() === 'pgsql' ? 'clock_timestamp()' : 'CURRENT_TIMESTAMP';
    }

    private function locateAttempt(#[\SensitiveParameter] array $bound): object
    {
        $attempt = DB::table('chat_protected_ocr_attempts')
            ->where('id', $bound['attempt_id'])
            ->where('project_id', $bound['project_id'])
            ->where('api_key_id', $bound['api_key_id'])
            ->where('workspace_id', $bound['workspace_id'])
            ->where('chat_id', $bound['chat_id'])
            ->first();
        if ($attempt === null) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }

        return $attempt;
    }

    private function lockedInput(string $inputId, #[\SensitiveParameter] array $bound): object
    {
        $input = DB::table('chat_message_inputs')
            ->where('id', $inputId)
            ->where('project_id', $bound['project_id'])
            ->where('api_key_id', $bound['api_key_id'])
            ->where('workspace_id', $bound['workspace_id'])
            ->where('chat_id', $bound['chat_id'])
            ->lockForUpdate()
            ->first();
        if ($input === null) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }

        return $input;
    }

    private function lockedJournal(#[\SensitiveParameter] array $bound): object
    {
        $journal = DB::table('execution_turn_journal')
            ->where('turn_id', $bound['turn_id'])
            ->where('project_id', $bound['project_id'])
            ->where('workspace_id', $bound['workspace_id'])
            ->where('chat_id', $bound['chat_id'])
            ->where('api_key_id', $bound['api_key_id'])
            ->where('status', 'running')
            ->where('claim_token', $bound['claim_token'])
            ->where('fence', $bound['fence'])
            ->lockForUpdate()
            ->first();
        if ($journal === null) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }

        return $journal;
    }

    private function lockedSource(string $attachmentId, #[\SensitiveParameter] array $bound, int $revision): ?ChatAttachment
    {
        return ChatAttachment::query()
            ->whereKey($attachmentId)
            ->where('project_id', $bound['project_id'])
            ->where('chat_id', $bound['chat_id'])
            ->where('workspace_id', $bound['workspace_id'])
            ->where('source_revision', $revision)
            ->lockForUpdate()
            ->first();
    }

    private function lockedAttempt(#[\SensitiveParameter] array $bound): object
    {
        $attempt = DB::table('chat_protected_ocr_attempts')
            ->where('id', $bound['attempt_id'])
            ->where('project_id', $bound['project_id'])
            ->where('api_key_id', $bound['api_key_id'])
            ->where('workspace_id', $bound['workspace_id'])
            ->where('chat_id', $bound['chat_id'])
            ->lockForUpdate()
            ->first();
        if ($attempt === null) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }

        return $attempt;
    }

    private function lockedAttemptForInput(#[\SensitiveParameter] array $bound): ?object
    {
        return DB::table('chat_protected_ocr_attempts')
            ->where('input_id', $bound['input_id'])
            ->where('attachment_id', $bound['attachment_id'])
            ->lockForUpdate()
            ->first();
    }

    private function assertAttemptPinConsistency(object $locator, object $attempt): void
    {
        if (! hash_equals((string) $locator->id, (string) $attempt->id)
            || ! hash_equals((string) $locator->input_id, (string) $attempt->input_id)
            || ! hash_equals((string) $locator->attachment_id, (string) $attempt->attachment_id)
            || (int) $locator->revision !== (int) $attempt->revision
            || (int) $locator->original_bytes !== (int) $attempt->original_bytes
            || ! hash_equals((string) $locator->original_sha256, (string) $attempt->original_sha256)
            || ! hash_equals((string) $locator->turn_id, (string) $attempt->turn_id)
            || ! hash_equals((string) $locator->api_key_id, (string) $attempt->api_key_id)) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
    }

    private function assertAttemptInputConsistency(object $attempt, object $input): void
    {
        if (! hash_equals((string) $attempt->project_id, (string) $input->project_id)
            || ! hash_equals((string) $attempt->workspace_id, (string) $input->workspace_id)
            || ! hash_equals((string) $attempt->chat_id, (string) $input->chat_id)
            || ! hash_equals((string) $attempt->turn_id, (string) ($input->turn_id ?? ''))
            || ! hash_equals((string) $attempt->api_key_id, (string) $input->api_key_id)
            || ! hash_equals((string) $attempt->input_id, (string) $input->id)) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
    }

    private function assertReserveAttemptPin(object $attempt, object $input, #[\SensitiveParameter] array $bound): void
    {
        if (! hash_equals((string) $attempt->project_id, (string) $input->project_id)
            || ! hash_equals((string) $attempt->workspace_id, (string) $input->workspace_id)
            || ! hash_equals((string) $attempt->chat_id, (string) $input->chat_id)
            || ! hash_equals((string) $attempt->turn_id, (string) ($input->turn_id ?? ''))
            || ! hash_equals((string) $attempt->api_key_id, (string) $input->api_key_id)
            || (int) $attempt->revision !== $bound['revision']
            || (int) $attempt->original_bytes !== $bound['original_bytes']
            || ! hash_equals((string) $attempt->original_sha256, $bound['original_sha256'])) {
            throw new WikiException('attachment_checksum_mismatch', 409);
        }
    }

    private function assertAcceptedUnexpired(object $input, CarbonImmutable $databaseNow): void
    {
        if (($input->snapshot_state ?? 'ready') !== 'ready' || ($input->accepted_at ?? null) === null) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if (! is_numeric($input->retention_days ?? null) || (int) $input->retention_days < 0) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        try {
            $acceptedAt = CarbonImmutable::parse((string) $input->accepted_at);
        } catch (\Throwable) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if ($acceptedAt->addDays((int) $input->retention_days)->lessThanOrEqualTo($databaseNow)) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
    }

    private function assertAttemptUnexpired(object $attempt, CarbonImmutable $databaseNow): void
    {
        if (($attempt->expires_at ?? null) === null) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        try {
            $expiresAt = CarbonImmutable::parse((string) $attempt->expires_at);
        } catch (\Throwable) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if ($expiresAt->lessThanOrEqualTo($databaseNow)) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
    }

    private function assertTenantChain(#[\SensitiveParameter] array $bound): void
    {
        $exists = DB::table('chats as c')
            ->join('workspaces as w', 'w.id', '=', 'c.workspace_id')
            ->join('projects as p', 'p.id', '=', 'w.project_id')
            ->join('companies as co', 'co.id', '=', 'p.company_id')
            ->where('c.id', $bound['chat_id'])
            ->where('c.workspace_id', $bound['workspace_id'])
            ->where('c.project_id', $bound['project_id'])
            ->where('w.project_id', $bound['project_id'])
            ->whereNull('c.deleted_at')
            ->whereNull('w.deleted_at')
            ->whereNull('p.deleted_at')
            ->whereNull('co.deleted_at')
            ->exists();
        if (! $exists) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
    }

    private function assertTurnLive(object $journal, CarbonImmutable $databaseNow): void
    {
        if (($journal->status ?? null) !== 'running') {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if (($journal->lease_expires_at ?? null) === null) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        try {
            $leaseExpiresAt = CarbonImmutable::parse((string) $journal->lease_expires_at);
        } catch (\Throwable) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if ($leaseExpiresAt->lessThanOrEqualTo($databaseNow)) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        $payload = $journal->completion_payload ?? null;
        if (is_string($payload)) {
            try {
                $payload = json_decode($payload, true, 64, JSON_THROW_ON_ERROR);
            } catch (\Throwable) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
        }
        if (! is_array($payload) || ($payload['anonymize'] ?? null) !== true) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
    }

    private function snapshotEntries(object $input): array
    {
        $limit = ConversionMemory::limit((int) config('wiki_conversion.provider_response_max_bytes', 8388608), 32);
        $manifest = $this->decodeSnapshot($input->manifest ?? null, $limit);
        $private = $this->decodeSnapshot($input->private_files ?? '[]', $limit);

        return [$manifest, $private];
    }

    private function decodeSnapshot(mixed $raw, int $limit): array
    {
        if (is_array($raw)) {
            $decoded = $raw;
        } elseif (is_string($raw)) {
            if ($raw === '' || strlen($raw) > $limit) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
            try {
                $decoded = json_decode($raw, true, 64, JSON_THROW_ON_ERROR);
            } catch (\Throwable) {
                throw new WikiException('protected_ocr_attempt_unavailable', 404);
            }
        } else {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if (! is_array($decoded) || ! array_is_list($decoded)) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }

        return $decoded;
    }

    private function assertOcrPin(object $input, string $attachmentId, int $revision, string $sha, int $bytes, ChatAttachment $source, CarbonImmutable $databaseNow): void
    {
        [$manifest, $private] = $this->snapshotEntries($input);
        $manifestEntry = null;
        $privateEntry = null;
        $manifestHits = 0;
        $privateHits = 0;
        foreach ($manifest as $entry) {
            $entryId = is_array($entry) ? ($entry['attachment_id'] ?? null) : null;
            if (is_string($entryId) && $entryId === $attachmentId) {
                $manifestEntry = $entry;
                $manifestHits++;
            }
        }
        foreach ($private as $entry) {
            $entryId = is_array($entry) ? ($entry['attachment_id'] ?? null) : null;
            if (is_string($entryId) && $entryId === $attachmentId) {
                $privateEntry = $entry;
                $privateHits++;
            }
        }
        if (! is_array($manifestEntry) || ! is_array($privateEntry) || $manifestHits !== 1 || $privateHits !== 1) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        $mode = $manifestEntry['mode'] ?? null;
        if (! is_string($mode) || $mode !== self::MODE_OCR_TEXT) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        $entryRevision = $manifestEntry['revision'] ?? null;
        if (! is_int($entryRevision)) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if ($entryRevision !== $revision) {
            throw new WikiException('attachment_checksum_mismatch', 409);
        }
        $entrySha = $manifestEntry['sha256'] ?? null;
        if (! is_string($entrySha) || preg_match('/^[0-9a-f]{64}$/D', $entrySha) !== 1) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if (! hash_equals($sha, $entrySha)) {
            throw new WikiException('attachment_checksum_mismatch', 409);
        }
        $entryBytes = $manifestEntry['bytes'] ?? null;
        if (! is_int($entryBytes)) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if ($entryBytes !== $bytes) {
            throw new WikiException('attachment_checksum_mismatch', 409);
        }
        $privateSha = $privateEntry['sha256'] ?? null;
        if (! is_string($privateSha) || preg_match('/^[0-9a-f]{64}$/D', $privateSha) !== 1) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if (! hash_equals($sha, $privateSha)) {
            throw new WikiException('attachment_checksum_mismatch', 409);
        }
        $privateBytes = $privateEntry['bytes'] ?? null;
        if (! is_int($privateBytes)) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if ($privateBytes !== $bytes) {
            throw new WikiException('attachment_checksum_mismatch', 409);
        }
        $disk = $privateEntry['storage_disk'] ?? null;
        $storageKey = $privateEntry['storage_key'] ?? null;
        if (! is_string($disk) || $disk === '' || str_contains($disk, "\0") || ! is_string($storageKey) || $storageKey === '' || str_contains($storageKey, "\0")) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        $this->assertSourceLive($source, $sha, $bytes, $databaseNow);
    }

    private function assertAllLive(object $input, object $journal, object $attempt, ChatAttachment $source, CarbonImmutable $databaseNow): void
    {
        $this->assertAcceptedUnexpired($input, $databaseNow);
        $this->assertAttemptUnexpired($attempt, $databaseNow);
        $this->assertTurnLive($journal, $databaseNow);
        $this->assertSourceLive($source, (string) $attempt->original_sha256, (int) $attempt->original_bytes, $databaseNow);
    }

    private function assertSourceLive(ChatAttachment $source, string $sha, int $bytes, CarbonImmutable $databaseNow): void
    {
        if ($source->lifecycle !== 'ready' || $source->withdrawn_at !== null || ($source->expires_at ?? null) === null) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        try {
            $sourceExpiresAt = CarbonImmutable::parse((string) $source->expires_at);
        } catch (\Throwable) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if ($sourceExpiresAt->lessThanOrEqualTo($databaseNow)) {
            throw new WikiException('protected_ocr_attempt_unavailable', 404);
        }
        if (! hash_equals($sha, (string) $source->original_sha256) || (int) $source->byte_size !== $bytes) {
            throw new WikiException('attachment_checksum_mismatch', 409);
        }
    }

    private function receiptContext(object $attempt): array
    {
        return [
            'project_id' => (string) $attempt->project_id,
            'workspace_id' => (string) $attempt->workspace_id,
            'chat_id' => (string) $attempt->chat_id,
            'input_id' => (string) $attempt->input_id,
            'attachment_id' => (string) $attempt->attachment_id,
            'revision' => (int) $attempt->revision,
            'original_sha256' => (string) $attempt->original_sha256,
            'attempt_id' => (string) $attempt->id,
        ];
    }

    private function attemptArray(object $attempt): array
    {
        return [
            'attempt_id' => (string) $attempt->id,
            'project_id' => (string) $attempt->project_id,
            'workspace_id' => (string) $attempt->workspace_id,
            'chat_id' => (string) $attempt->chat_id,
            'input_id' => (string) $attempt->input_id,
            'attachment_id' => (string) $attempt->attachment_id,
            'revision' => (int) $attempt->revision,
            'original_sha256' => (string) $attempt->original_sha256,
            'original_bytes' => (int) $attempt->original_bytes,
            'turn_id' => (string) $attempt->turn_id,
            'api_key_id' => (string) $attempt->api_key_id,
            'status' => (string) $attempt->status,
            'billing_required' => (bool) $attempt->billing_required,
            'submission_timed_out' => $attempt->status === self::STATUS_SUBMITTED && CarbonImmutable::parse($attempt->submitted_at)->addSeconds(ProtectedOcrProviderInput::SUBMISSION_WINDOW_SECONDS)->lessThanOrEqualTo($this->databaseNow()),
            'prepared_kind' => $attempt->prepared_kind === null ? null : (string) $attempt->prepared_kind,
            'prepared_source_format' => $attempt->prepared_source_format === null ? null : (string) $attempt->prepared_source_format,
            'prepared_sha256' => $attempt->prepared_sha256 === null ? null : (string) $attempt->prepared_sha256,
            'prepared_bytes' => $attempt->prepared_bytes === null ? null : (int) $attempt->prepared_bytes,
            'prepared_pages' => $attempt->prepared_pages === null ? null : (int) $attempt->prepared_pages,
            'failure_code' => $attempt->failure_code === null ? null : (string) $attempt->failure_code,
            'expires_at' => $attempt->expires_at !== null ? CarbonImmutable::parse((string) $attempt->expires_at)->toISOString() : null,
        ];
    }
}
