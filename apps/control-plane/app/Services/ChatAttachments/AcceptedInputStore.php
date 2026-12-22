<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Models\ChatAttachment;
use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\TenantLocks;
use App\Services\Wiki\RawObjectStore;
use App\Services\Wiki\WikiException;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;

final class AcceptedInputStore
{
    public function __construct(private RawObjectStore $objects) {}

    public function snapshot(string $inputId): void
    {
        $claim = $this->claim($inputId);
        if ($claim === null) {
            return;
        }

        try {
            $privateFiles = [];
            foreach ($claim['plan'] as $planned) {
                $object = $this->objects->copy(
                    $planned['source_storage_disk'],
                    $planned['source_storage_key'],
                    $planned['source_storage_version_id'],
                    $planned['storage_key'],
                    $planned['sha256'],
                    (int) $planned['bytes'],
                    $planned['mime_type'],
                );
                $privateFiles[] = [
                    'attachment_id' => $planned['attachment_id'],
                    'original_name' => $planned['original_name'],
                    'mime_type' => $planned['mime_type'],
                    'sha256' => $planned['sha256'],
                    'bytes' => (int) $planned['bytes'],
                    'storage_disk' => $planned['storage_disk'],
                    'storage_key' => $planned['storage_key'],
                    'storage_version_id' => $object['version_id'],
                ];
            }
            $this->finalize($claim, $privateFiles);
        } catch (\Throwable) {
            $this->release($claim);

            throw new WikiException('attachment_input_preparation_pending', 503);
        }
    }

    public function read(array $scope, array $content): array
    {
        $projectId = (string) ($scope['project_id'] ?? '');
        $apiKeyId = (string) ($scope['api_key_id'] ?? '');
        $workspaceId = (string) ($scope['workspace_id'] ?? '');
        $chatId = (string) ($scope['chat_id'] ?? '');
        if ($projectId === '' || $apiKeyId === '' || $workspaceId === '' || $chatId === '') {
            throw new WikiException('missing_provenance', 403);
        }
        try {
            app(ProjectAccess::class)->activeKey($projectId, $apiKeyId);
        } catch (\Throwable) {
            throw new WikiException('forbidden_scope', 403);
        }
        $parentExists = $this->parentExists($projectId, $workspaceId, $chatId);
        if (! $parentExists) {
            throw new WikiException('attachment_input_unavailable', 404);
        }
        $row = DB::table('chat_message_inputs')
            ->where('id', $content['input_id'])
            ->where('project_id', $projectId)
            ->where('chat_id', $chatId)
            ->where('workspace_id', $workspaceId)
            ->first();
        if ($row === null || ($row->snapshot_state ?? 'ready') !== 'ready' || $row->accepted_at === null) {
            throw new WikiException('attachment_input_unavailable', 404);
        }
        $acceptedAt = CarbonImmutable::parse($row->accepted_at);
        if ($acceptedAt->addDays((int) $row->retention_days)->lessThanOrEqualTo($this->databaseNow())) {
            throw new WikiException('attachment_input_unavailable', 404);
        }
        $manifest = json_decode((string) $row->manifest, true, 64, JSON_THROW_ON_ERROR);
        $private = json_decode((string) ($row->private_files ?? '[]'), true, 64, JSON_THROW_ON_ERROR);
        $entry = null;
        $object = null;
        foreach ($manifest as $file) {
            if (is_array($file) && ($file['attachment_id'] ?? null) === $content['attachment_id']) {
                $entry = $file;
                break;
            }
        }
        foreach ($private as $file) {
            if (is_array($file) && ($file['attachment_id'] ?? null) === $content['attachment_id']) {
                $object = $file;
                break;
            }
        }
        $purpose = $content['purpose'] ?? null;
        if ($purpose === null) {
            $expectedMode = 'native';
            if (array_key_exists('turn_id', $content) || array_key_exists('claim_token', $content) || array_key_exists('fence', $content)) {
                throw new WikiException('attachment_input_unavailable', 404);
            }
        } elseif ($purpose === 'protected_text') {
            $expectedMode = 'protected_text';
            $this->assertProtectedTurnBinding($projectId, $apiKeyId, $workspaceId, $chatId, $row, $content);
        } elseif ($purpose === 'direct_text') {
            if (! $this->directTextEnabled()) {
                throw new WikiException('attachment_direct_text_unavailable', 426);
            }
            $expectedMode = 'direct_text';
            $this->assertProtectedTurnBinding($projectId, $apiKeyId, $workspaceId, $chatId, $row, $content);
        } else {
            throw new WikiException('attachment_input_unavailable', 404);
        }
        if ($entry === null || $object === null || ($entry['mode'] ?? null) !== $expectedMode || (int) ($entry['revision'] ?? 0) !== (int) $content['revision']) {
            throw new WikiException('attachment_input_unavailable', 404);
        }
        if (! hash_equals((string) ($entry['sha256'] ?? ''), (string) $content['sha256']) || (int) ($entry['bytes'] ?? -1) !== (int) $content['bytes'] || ! hash_equals((string) ($object['sha256'] ?? ''), (string) $entry['sha256']) || (int) ($object['bytes'] ?? -1) !== (int) $entry['bytes']) {
            throw new WikiException('attachment_checksum_mismatch', 409);
        }
        $byteLimit = $expectedMode === 'protected_text' ? min((int) config('chat_attachments.max_original_bytes'), (int) config('chat_attachments.max_protected_bytes')) : ($expectedMode === 'direct_text' ? min(DirectTextInspector::MAX_RAW_BYTES, (int) config('chat_attachments.max_original_bytes')) : (int) config('chat_attachments.max_original_bytes'));
        if ((int) $entry['bytes'] > $byteLimit) {
            throw new WikiException('attachment_original_resource_limit', 422);
        }
        $this->objects->verify($object['storage_disk'], $object['storage_key'], $object['storage_version_id'], $object['sha256'], (int) $object['bytes']);
        $storage = Storage::disk($object['storage_disk']);
        if ($object['storage_version_id'] !== null) {
            $body = $storage->getClient()->getObject(['Bucket' => $storage->getConfig()['bucket'], 'Key' => $storage->path($object['storage_key']), 'VersionId' => $object['storage_version_id']])['Body'];
            $stream = $body->detach();
        } else {
            $stream = $storage->readStream($object['storage_key']);
        }
        if (! is_resource($stream)) {
            throw new WikiException('attachment_storage_unavailable', 503);
        }
        try {
            $data = stream_get_contents($stream, (int) $object['bytes'] + 1);
        } finally {
            fclose($stream);
        }
        if (! is_string($data) || strlen($data) !== (int) $object['bytes'] || ! hash_equals((string) $object['sha256'], hash('sha256', $data))) {
            throw new WikiException('attachment_checksum_mismatch', 503);
        }
        if ($expectedMode === 'direct_text') {
            app(DirectTextInspector::class)->validate($data);
        }
        $this->assertFinalReadStillValid($projectId, $apiKeyId, $workspaceId, $chatId, $content, $expectedMode);

        $result = ['input_id' => $row->id, 'attachment_id' => $object['attachment_id'], 'original_name' => $expectedMode === 'protected_text' ? 'protected.pdf' : ($expectedMode === 'direct_text' ? 'protected.txt' : $object['original_name']), 'mime_type' => $object['mime_type'], 'revision' => (int) $entry['revision'], 'sha256' => $object['sha256'], 'bytes' => (int) $object['bytes'], 'data_base64' => base64_encode($data)];
        if ($expectedMode === 'protected_text') {
            $result['mode'] = 'protected_text';
        }
        if ($expectedMode === 'direct_text') {
            $result['mode'] = 'direct_text';
        }

        return $result;
    }

    private function directTextEnabled(): bool
    {
        return config('chat_attachments.enabled') === true && config('chat_attachments.direct_text_enabled') === true;
    }

    private function parentExists(string $projectId, string $workspaceId, string $chatId): bool
    {
        return DB::table('chats as c')
            ->join('workspaces as w', 'w.id', '=', 'c.workspace_id')
            ->join('projects as p', 'p.id', '=', 'w.project_id')
            ->join('companies as co', 'co.id', '=', 'p.company_id')
            ->where('c.id', $chatId)
            ->where('c.workspace_id', $workspaceId)
            ->where('c.project_id', $projectId)
            ->where('w.project_id', $projectId)
            ->whereNull('c.deleted_at')
            ->whereNull('w.deleted_at')
            ->whereNull('p.deleted_at')
            ->whereNull('co.deleted_at')
            ->exists();
    }

    private function assertFinalReadStillValid(string $projectId, string $apiKeyId, string $workspaceId, string $chatId, array $content, string $expectedMode): void
    {
        DB::transaction(function () use ($projectId, $apiKeyId, $workspaceId, $chatId, $content, $expectedMode): void {
            if ($expectedMode === 'direct_text' && ! $this->directTextEnabled()) {
                throw new WikiException('attachment_direct_text_unavailable', 426);
            }
            $locks = app(TenantLocks::class);
            if (! $locks->lockLiveProjectForContent($projectId)) {
                throw new WikiException('attachment_input_unavailable', 404);
            }
            if (! $locks->lockLiveApiKeyForContent($projectId, $apiKeyId)) {
                throw new WikiException('forbidden_scope', 403);
            }
            if (! $locks->lockLiveWorkspaceForContent($projectId, $workspaceId) || ! $locks->lockLiveChatForContent($projectId, $workspaceId, $chatId)) {
                throw new WikiException('attachment_input_unavailable', 404);
            }
            $row = DB::table('chat_message_inputs')
                ->where('id', $content['input_id'])
                ->where('project_id', $projectId)
                ->where('chat_id', $chatId)
                ->where('workspace_id', $workspaceId)
                ->lockForUpdate()
                ->first();
            if ($row === null || ($row->snapshot_state ?? 'ready') !== 'ready' || $row->accepted_at === null) {
                throw new WikiException('attachment_input_unavailable', 404);
            }
            if ($expectedMode === 'protected_text' || $expectedMode === 'direct_text') {
                $this->assertProtectedTurnBinding($projectId, $apiKeyId, $workspaceId, $chatId, $row, $content, true);
            }
            $row = DB::table('chat_message_inputs')
                ->where('id', $content['input_id'])
                ->where('project_id', $projectId)
                ->where('chat_id', $chatId)
                ->where('workspace_id', $workspaceId)
                ->lockForUpdate()
                ->first();
            if ($row === null || ($row->snapshot_state ?? 'ready') !== 'ready' || $row->accepted_at === null) {
                throw new WikiException('attachment_input_unavailable', 404);
            }
            $databaseNow = $this->databaseNow();
            $activeKey = DB::table('api_keys as k')
                ->join('projects as p', 'p.id', '=', 'k.project_id')
                ->join('companies as co', 'co.id', '=', 'p.company_id')
                ->where('k.id', $apiKeyId)
                ->where('k.project_id', $projectId)
                ->whereNull('k.revoked_at')
                ->where(function ($query) use ($databaseNow): void {
                    $query->whereNull('k.expires_at')->orWhere('k.expires_at', '>', $databaseNow);
                })
                ->whereNull('p.deleted_at')
                ->whereNull('co.deleted_at')
                ->exists();
            if (! $activeKey) {
                throw new WikiException('forbidden_scope', 403);
            }
            if (! $this->parentExists($projectId, $workspaceId, $chatId)) {
                throw new WikiException('attachment_input_unavailable', 404);
            }
            $acceptedAt = CarbonImmutable::parse($row->accepted_at);
            if ($acceptedAt->addDays((int) $row->retention_days)->lessThanOrEqualTo($databaseNow)) {
                throw new WikiException('attachment_input_unavailable', 404);
            }
            $manifest = json_decode((string) $row->manifest, true, 64, JSON_THROW_ON_ERROR);
            $private = json_decode((string) ($row->private_files ?? '[]'), true, 64, JSON_THROW_ON_ERROR);
            $entry = null;
            $object = null;
            foreach ($manifest as $file) {
                if (is_array($file) && ($file['attachment_id'] ?? null) === $content['attachment_id']) {
                    $entry = $file;
                    break;
                }
            }
            foreach ($private as $file) {
                if (is_array($file) && ($file['attachment_id'] ?? null) === $content['attachment_id']) {
                    $object = $file;
                    break;
                }
            }
            if ($entry === null || $object === null || ($entry['mode'] ?? null) !== $expectedMode || (int) ($entry['revision'] ?? 0) !== (int) $content['revision']) {
                throw new WikiException('attachment_input_unavailable', 404);
            }
            if (! hash_equals((string) ($entry['sha256'] ?? ''), (string) $content['sha256']) || (int) ($entry['bytes'] ?? -1) !== (int) $content['bytes'] || ! hash_equals((string) ($object['sha256'] ?? ''), (string) $entry['sha256']) || (int) ($object['bytes'] ?? -1) !== (int) $entry['bytes']) {
                throw new WikiException('attachment_checksum_mismatch', 409);
            }
        });
    }

    private function assertProtectedTurnBinding(string $projectId, string $apiKeyId, string $workspaceId, string $chatId, object $row, array $content, bool $lockJournal = false): void
    {
        $turnId = $content['turn_id'] ?? null;
        $claimToken = $content['claim_token'] ?? null;
        $fence = $content['fence'] ?? null;
        if (! is_string($turnId) || $turnId === '' || ! is_string($claimToken) || $claimToken === '' || ! is_int($fence) && ! (is_string($fence) && ctype_digit($fence)) || (int) $fence < 1) {
            throw new WikiException('attachment_input_unavailable', 404);
        }
        $fence = (int) $fence;
        if (! hash_equals((string) ($row->turn_id ?? ''), $turnId)) {
            throw new WikiException('attachment_input_unavailable', 404);
        }
        $journalQuery = DB::table('execution_turn_journal')
            ->where('turn_id', $turnId)
            ->where('project_id', $projectId)
            ->where('workspace_id', $workspaceId)
            ->where('chat_id', $chatId)
            ->where('api_key_id', $apiKeyId)
            ->where('status', 'running')
            ->where('claim_token', $claimToken)
            ->where('fence', $fence);
        if ($lockJournal) {
            $journalQuery->lockForUpdate();
        }
        $journal = $journalQuery->first();
        if ($journal === null || $journal->lease_expires_at === null || CarbonImmutable::parse($journal->lease_expires_at)->lessThanOrEqualTo($this->databaseNow())) {
            throw new WikiException('attachment_input_unavailable', 404);
        }
        $payload = $journal->completion_payload ?? null;
        if (is_string($payload)) {
            try {
                $payload = json_decode($payload, true, 64, JSON_THROW_ON_ERROR);
            } catch (\Throwable) {
                throw new WikiException('attachment_input_unavailable', 404);
            }
        }
        if (! is_array($payload) || ($payload['anonymize'] ?? null) !== true) {
            throw new WikiException('attachment_input_unavailable', 404);
        }
    }

    public function prune(string $inputId): bool
    {
        return $this->pruneInput($inputId, false);
    }

    public function purgeForParent(string $inputId): bool
    {
        return $this->pruneInput($inputId, true);
    }

    public function forget(array $files): void
    {
        $keys = [];
        $failed = false;
        foreach ($files as $file) {
            if (! is_array($file) || ! is_string($file['storage_disk'] ?? null) || ! is_string($file['storage_key'] ?? null)) {
                $failed = true;

                continue;
            }
            $keys[$file['storage_disk'].'|'.$file['storage_key']] = [$file['storage_disk'], $file['storage_key']];
        }
        foreach ($keys as [$disk, $key]) {
            try {
                $this->objects->deleteAllVersions($disk, $key);
            } catch (\Throwable) {
                $failed = true;
            }
        }
        if ($failed) {
            throw new WikiException('attachment_input_cleanup_pending', 503);
        }
    }

    private function pruneInput(string $inputId, bool $force): bool
    {
        $claim = $this->claimCleanup($inputId, $force);
        if ($claim === null) {
            return $force && ! DB::table('chat_message_inputs')->where('id', $inputId)->exists();
        }

        try {
            $this->forget([...$claim['plan'], ...$claim['private_files']]);

            return DB::transaction(function () use ($claim): bool {
                $row = DB::table('chat_message_inputs')->where('id', $claim['input_id'])->lockForUpdate()->first();
                if ($row === null || $row->snapshot_state !== 'deleting' || $row->snapshot_claim_token !== $claim['token'] || (int) $row->snapshot_fence !== $claim['fence']) {
                    return false;
                }

                return DB::table('chat_message_inputs')->where('id', $claim['input_id'])->where('snapshot_state', 'deleting')->where('snapshot_claim_token', $claim['token'])->where('snapshot_fence', $claim['fence'])->delete() === 1;
            });
        } catch (\Throwable $error) {
            $this->release($claim);

            throw $error;
        }
    }

    private function claim(string $inputId): ?array
    {
        return DB::transaction(function () use ($inputId): ?array {
            $row = DB::table('chat_message_inputs')->where('id', $inputId)->lockForUpdate()->first();
            if ($row === null) {
                throw new WikiException('attachment_input_unavailable', 404);
            }
            $state = $row->snapshot_state ?? 'ready';
            if ($state === 'ready') {
                return null;
            }
            if ($state !== 'pending') {
                throw new WikiException('attachment_input_unavailable', 404);
            }
            $databaseNow = $this->databaseNow();
            if ($this->expired($row, $databaseNow)) {
                throw new WikiException('attachment_input_preparation_pending', 503);
            }
            if ($row->snapshot_claim_token !== null && $row->snapshot_lease_expires_at !== null && CarbonImmutable::parse($row->snapshot_lease_expires_at)->greaterThan($databaseNow)) {
                throw new WikiException('attachment_input_preparation_pending', 503);
            }
            $token = (string) Str::uuid();
            $fence = (int) $row->snapshot_fence + 1;
            DB::table('chat_message_inputs')->where('id', $inputId)->update([
                'snapshot_claim_token' => $token,
                'snapshot_lease_expires_at' => $databaseNow->addSeconds(max(1, (int) config('chat_attachments.snapshot_claim_seconds', 600))),
                'snapshot_fence' => $fence,
                'updated_at' => $databaseNow,
            ]);

            return ['input_id' => $inputId, 'token' => $token, 'fence' => $fence, 'plan' => json_decode((string) $row->snapshot_plan, true, 64, JSON_THROW_ON_ERROR)];
        });
    }

    private function finalize(array $claim, array $privateFiles): void
    {
        DB::transaction(function () use ($claim, $privateFiles): void {
            $row = DB::table('chat_message_inputs')->where('id', $claim['input_id'])->lockForUpdate()->first();
            $databaseNow = $this->databaseNow();
            if ($row === null || $row->snapshot_state !== 'pending' || $row->snapshot_claim_token !== $claim['token'] || (int) $row->snapshot_fence !== $claim['fence'] || $row->snapshot_lease_expires_at === null || CarbonImmutable::parse($row->snapshot_lease_expires_at)->lessThanOrEqualTo($databaseNow) || $this->expired($row, $databaseNow)) {
                throw new WikiException('attachment_input_preparation_pending', 503);
            }
            foreach ($claim['plan'] as $planned) {
                $source = ChatAttachment::query()->whereKey($planned['attachment_id'])->where('project_id', $row->project_id)->where('chat_id', $row->chat_id)->where('workspace_id', $row->workspace_id)->where('source_revision', $planned['revision'])->lockForUpdate()->first();
                if ($source === null || $source->lifecycle !== 'ready' || $source->withdrawn_at !== null || CarbonImmutable::parse($source->expires_at)->lessThanOrEqualTo($databaseNow) || $source->storage_disk !== $planned['source_storage_disk'] || $source->storage_key !== $planned['source_storage_key'] || $source->storage_version_id !== $planned['source_storage_version_id'] || ! hash_equals($source->original_sha256, $planned['sha256']) || (int) $source->byte_size !== (int) $planned['bytes']) {
                    throw new WikiException('attachment_input_preparation_pending', 503);
                }
            }
            $updated = DB::table('chat_message_inputs')->where('id', $claim['input_id'])->where('snapshot_state', 'pending')->where('snapshot_claim_token', $claim['token'])->where('snapshot_fence', $claim['fence'])->update([
                'private_files' => json_encode($privateFiles, JSON_THROW_ON_ERROR),
                'snapshot_state' => 'ready',
                'snapshot_claim_token' => null,
                'snapshot_lease_expires_at' => null,
                'updated_at' => $databaseNow,
            ]);
            if ($updated !== 1) {
                throw new WikiException('attachment_input_preparation_pending', 503);
            }
        });
    }

    private function claimCleanup(string $inputId, bool $force): ?array
    {
        return DB::transaction(function () use ($inputId, $force): ?array {
            $row = DB::table('chat_message_inputs')->where('id', $inputId)->lockForUpdate()->first();
            if ($row === null) {
                return null;
            }
            $databaseNow = $this->databaseNow();
            $state = $row->snapshot_state ?? 'ready';
            if ($state !== 'deleting' && ! $force && ! $this->expired($row, $databaseNow)) {
                return null;
            }
            if ($row->snapshot_claim_token !== null && $row->snapshot_lease_expires_at !== null && CarbonImmutable::parse($row->snapshot_lease_expires_at)->greaterThan($databaseNow)) {
                return null;
            }
            $token = (string) Str::uuid();
            $fence = (int) $row->snapshot_fence + 1;
            DB::table('chat_message_inputs')->where('id', $inputId)->update([
                'snapshot_state' => 'deleting',
                'snapshot_claim_token' => $token,
                'snapshot_lease_expires_at' => $databaseNow->addSeconds(max(1, (int) config('chat_attachments.snapshot_claim_seconds', 600))),
                'snapshot_fence' => $fence,
                'updated_at' => $databaseNow,
            ]);

            return [
                'input_id' => $inputId,
                'token' => $token,
                'fence' => $fence,
                'plan' => json_decode((string) ($row->snapshot_plan ?? '[]'), true, 64, JSON_THROW_ON_ERROR),
                'private_files' => json_decode((string) ($row->private_files ?? '[]'), true, 64, JSON_THROW_ON_ERROR),
            ];
        });
    }

    private function expired(object $row, CarbonImmutable $databaseNow): bool
    {
        if ($row->accepted_at !== null) {
            return CarbonImmutable::parse($row->accepted_at)->addDays((int) $row->retention_days)->lessThanOrEqualTo($databaseNow);
        }

        return CarbonImmutable::parse($row->created_at)->addHours((int) ($row->draft_retention_hours ?? config('chat_attachments.draft_retention_hours')))->lessThanOrEqualTo($databaseNow);
    }

    private function release(array $claim): void
    {
        try {
            DB::table('chat_message_inputs')->where('id', $claim['input_id'])->where('snapshot_claim_token', $claim['token'])->where('snapshot_fence', $claim['fence'])->update(['snapshot_claim_token' => null, 'snapshot_lease_expires_at' => null, 'updated_at' => $this->databaseNow()]);
        } catch (\Throwable) {
        }
    }

    private function databaseNow(): CarbonImmutable
    {
        return CarbonImmutable::parse(DB::scalar(DB::getDriverName() === 'pgsql' ? 'SELECT clock_timestamp()' : 'SELECT CURRENT_TIMESTAMP'));
    }
}
