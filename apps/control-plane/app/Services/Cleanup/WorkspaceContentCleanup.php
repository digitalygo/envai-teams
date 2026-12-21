<?php

declare(strict_types=1);

namespace App\Services\Cleanup;

use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\ContentCleanupIntent;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Models\WikiArtifact;
use App\Models\WikiCategory;
use App\Models\WikiCategoryEntry;
use App\Models\WikiClassification;
use App\Models\WikiMutationIntent;
use App\Models\WikiOperation;
use App\Models\WikiOperationFile;
use App\Models\WikiSource;
use App\Models\WikiUploadIntent;
use App\Models\WikiWebhookDeliveryAttempt;
use App\Models\WikiWebhookEvent;
use App\Models\WikiWorkspaceState;
use App\Services\ChatAttachments\AcceptedInputStore;
use App\Services\ChatAttachments\AttachmentService;
use App\Services\ChatAttachments\ProtectedOcrProviderInput;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemException;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemFailure;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\Reporting\TraceMetadata;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\RawObjectStore;
use App\Services\Wiki\WikiException;
use Aws\Exception\AwsException;
use Illuminate\Database\Eloquent\Builder;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Throwable;

final class WorkspaceContentCleanup
{
    public function __construct(
        private readonly TraceMetadata $trace,
        private readonly ProtectedOcrProviderInput $protectedOcr,
    ) {}

    public function cleanupWorkspace(ContentCleanupIntent $intent): void
    {
        $workspaceId = (string) $intent->workspace_id;

        if ($workspaceId === '') {
            throw new CleanupException('cleanup_target_missing');
        }

        $this->protectedOcr->purgeForParent((string) $intent->project_id, $workspaceId);
        $chatIds = Chat::withTrashed()->where('workspace_id', $workspaceId)->pluck('id')->all();
        $this->purgeAttachments(ChatAttachment::query()->where('workspace_id', $workspaceId));
        $this->purgeChatDatabase($chatIds);
        $this->purgeCronContent((string) $intent->project_id, $workspaceId, $chatIds);
        $this->purgeWikiStorage($intent, $workspaceId);
        $this->purgeWikiDatabase($workspaceId);
        $managedShell = $this->purgeRawWorkspace($workspaceId);
        $this->purgeManagedWorkspace($intent, $workspaceId, $managedShell);

        $this->assertWorkspaceClean($workspaceId, $managedShell);
    }

    public function cleanupChat(ContentCleanupIntent $intent): void
    {
        $chatId = (string) $intent->chat_id;

        if ($chatId === '') {
            throw new CleanupException('cleanup_target_missing');
        }

        $workspaceId = (string) $intent->workspace_id;
        $this->protectedOcr->purgeForParent((string) $intent->project_id, $workspaceId, $chatId);
        $this->purgeAttachments(ChatAttachment::query()->where('chat_id', $chatId));
        $this->purgeChatDatabase([$chatId]);
        $this->purgeCronContent((string) $intent->project_id, $workspaceId, [$chatId]);
        $this->assertChatClean((string) $intent->project_id, $workspaceId, $chatId);
    }

    private function purgeAttachments(Builder $query): void
    {
        $failure = null;

        foreach ($query->orderBy('id')->pluck('id') as $id) {
            $attachment = ChatAttachment::query()->find($id);

            if ($attachment === null) {
                continue;
            }

            $error = null;

            try {
                app(AttachmentService::class)->purge($attachment);
            } catch (Throwable $exception) {
                $error = $exception;
            }

            $current = ChatAttachment::query()->find($id);

            if ($current !== null && ! $this->attachmentObjectsAbsent($current)) {
                $failure ??= $error ?? new CleanupException('cleanup_purge_unconfirmed');

                continue;
            }

            $this->deleteAttachmentRows((string) $id);
        }

        if ($failure !== null) {
            throw new CleanupException($this->mapFailure($failure));
        }
    }

    private function deleteAttachmentRows(string $attachmentId): void
    {
        $jobIds = FileConversionJob::query()->where('chat_attachment_id', $attachmentId)->pluck('id');

        FileConversionAttempt::query()->whereIn('conversion_job_id', $jobIds)->delete();
        FileConversionJob::query()->whereIn('id', $jobIds)->delete();
        ChatAttachment::query()->whereKey($attachmentId)->delete();
    }

    private function attachmentObjectsAbsent(ChatAttachment $attachment): bool
    {
        $storage = Storage::disk($attachment->storage_disk);
        $objects = [$attachment->storage_key => $attachment->storage_version_id];

        foreach ($attachment->metadata['prepared_objects'] ?? [] as $key => $version) {
            $objects[$key] = $version;
        }

        if (isset($attachment->metadata['derived']['key'])) {
            $objects[$attachment->metadata['derived']['key']] = $attachment->metadata['derived']['version_id'] ?? null;
        }

        foreach (app(RawObjectStore::class)->objects($attachment->storage_disk, 'chat-attachments/'.$attachment->project_id.'/'.$attachment->workspace_id.'/'.$attachment->chat_id.'/'.$attachment->id) as $object) {
            $objects[$object['key']] = $object['version_id'];
        }

        foreach (app(RawObjectStore::class)->objects($attachment->storage_disk, 'conversion-prepared/'.$attachment->workspace_id.'/'.$attachment->id) as $object) {
            $objects[$object['key']] = $object['version_id'];
        }

        foreach ($objects as $key => $version) {
            if ($this->rawObjectPresent($storage, (string) $key, $version)) {
                return false;
            }
        }

        return true;
    }

    private function purgeCronContent(string $projectId, string $workspaceId, array $chatIds): void
    {
        $cronIds = DB::table('chat_crons')
            ->where('project_id', $projectId)
            ->where('workspace_id', $workspaceId)
            ->whereIn('origin_chat_id', $chatIds)
            ->pluck('id');

        if ($cronIds->isNotEmpty()) {
            DB::table('chat_crons')
                ->where('project_id', $projectId)
                ->where('workspace_id', $workspaceId)
                ->whereIn('id', $cronIds->all())
                ->update(['prompt' => '']);
        }

        DB::table('chat_cron_occurrences')
            ->where('project_id', $projectId)
            ->where(function ($query) use ($cronIds, $chatIds): void {
                $query->whereIn('cron_id', $cronIds->all())
                    ->orWhereIn('destination_chat_id', $chatIds);
            })
            ->update(['prompt' => null]);
    }

    private function purgeChatDatabase(array $chatIds): void
    {
        if ($chatIds === []) {
            return;
        }

        DB::table('chat_contexts')->whereIn('chat_id', $chatIds)->delete();
        DB::table('chat_message_inputs')->whereIn('chat_id', $chatIds)->orderBy('id')->pluck('id')->each(function ($inputId): void {
            if (! app(AcceptedInputStore::class)->purgeForParent((string) $inputId)) {
                throw new CleanupException('cleanup_purge_unconfirmed');
            }
        });
        DB::transaction(function () use ($chatIds): void {
            DB::table('pii_dictionary_turns')->whereIn('chat_id', $chatIds)->delete();
            DB::table('pii_dictionary_scopes')->whereIn('chat_id', $chatIds)->delete();
        });
        $this->scrubChatEvents($chatIds);
        $this->scrubTurnJournal($chatIds);

        if (DB::table('execution_turn_journal')->whereIn('chat_id', $chatIds)->where('status', 'running')->exists()) {
            throw new CleanupException('cleanup_paid_work_pending');
        }
    }

    private function scrubChatEvents(array $chatIds): void
    {
        DB::table('chat_events')
            ->select(['id', 'agent', 'data'])
            ->whereIn('chat_id', $chatIds)
            ->orderBy('id')
            ->chunkById(500, function ($events): void {
                foreach ($events as $event) {
                    DB::table('chat_events')->where('id', $event->id)->update([
                        'agent' => $event->agent === null
                            ? null
                            : json_encode($this->trace->sanitizeAgent($this->trace->decode($event->agent)), JSON_THROW_ON_ERROR),
                        'data' => json_encode($this->trace->sanitizeData($this->trace->decode($event->data)), JSON_THROW_ON_ERROR),
                    ]);
                }
            });
    }

    private function scrubTurnJournal(array $chatIds): void
    {
        DB::table('execution_turn_journal')
            ->select(['turn_id', 'terminal_payload'])
            ->whereIn('chat_id', $chatIds)
            ->whereNotNull('terminal_payload')
            ->chunkById(500, function ($turns): void {
                foreach ($turns as $turn) {
                    DB::table('execution_turn_journal')->where('turn_id', $turn->turn_id)->update([
                        'terminal_payload' => json_encode($this->trace->sanitizeTerminalPayload($turn->terminal_payload), JSON_THROW_ON_ERROR),
                    ]);
                }
            }, 'turn_id');
    }

    private function purgeWikiStorage(ContentCleanupIntent $intent, string $workspaceId): void
    {
        foreach (WikiSource::query()->where('workspace_id', $workspaceId)->orderBy('id')->get() as $source) {
            $this->deleteRawSourceObjects($source);
        }
    }

    private function deleteRawSourceObjects(WikiSource $source): void
    {
        $storage = Storage::disk($source->storage_disk);
        $objects = [$source->storage_key => $source->storage_version_id];

        foreach ($source->metadata['prepared_objects'] ?? [] as $key => $version) {
            $objects[$key] = $version;
        }

        foreach (app(RawObjectStore::class)->objects($source->storage_disk, 'conversion-prepared/'.$source->workspace_id.'/'.$source->id) as $object) {
            $objects[$object['key']] = $object['version_id'];
        }

        foreach (app(RawObjectStore::class)->objects($source->storage_disk, 'wiki-conversion-spool/'.$source->workspace_id.'/'.$source->id) as $object) {
            $objects[$object['key']] = $object['version_id'];
        }

        foreach (FileConversionAttempt::query()->whereIn('conversion_job_id', FileConversionJob::query()->where('file_id', $source->getKey())->select('id'))->get() as $attempt) {
            if ($attempt->callback_storage_key !== null) {
                $objects[$attempt->callback_storage_key] = null;
            }
        }

        foreach ($objects as $key => $version) {
            $this->deleteRawObject($source->storage_disk, $storage, (string) $key, $version);
        }
    }

    private function deleteRawObject(string $disk, $storage, string $key, ?string $version): void
    {
        if (! $this->rawObjectPresent($storage, $key, $version)) {
            return;
        }

        try {
            app(RawObjectStore::class)->delete($disk, $key, $version);
        } catch (Throwable $exception) {
            if (! $this->rawObjectPresent($storage, $key, $version)) {
                return;
            }

            throw new CleanupException($this->mapFailure($exception));
        }
    }

    private function rawObjectPresent($storage, string $key, ?string $version): bool
    {
        if (method_exists($storage, 'getClient')) {
            try {
                $args = ['Bucket' => $storage->getConfig()['bucket'], 'Key' => $key];

                if ($version !== null) {
                    $args['VersionId'] = $version;
                }

                $storage->getClient()->headObject($args);

                return true;
            } catch (AwsException $exception) {
                if ($exception->getStatusCode() === 404) {
                    return false;
                }

                throw new CleanupException('cleanup_storage_unknown');
            } catch (Throwable) {
                throw new CleanupException('cleanup_storage_unknown');
            }
        }

        return $storage->exists($key);
    }

    private function purgeRawWorkspace(string $workspaceId): bool
    {
        $client = FakeFilesystemClient::fromConfig();

        if (! $client->configured()) {
            throw new CleanupException('cleanup_storage_unavailable');
        }

        try {
            $client->delete($workspaceId, '/', true);

            return false;
        } catch (FakeFilesystemException $exception) {
            if ($exception->failure() === FakeFilesystemFailure::NotFound) {
                return false;
            }

            if ($exception->failure() !== FakeFilesystemFailure::ManagedNamespace) {
                throw new CleanupException('cleanup_storage_unknown');
            }
        }

        if (! $this->managedConfigured()) {
            throw new CleanupException('cleanup_storage_unavailable');
        }

        foreach ($this->rawWorkspaceEntries($client, $workspaceId) as $name) {
            try {
                $client->delete($workspaceId, '/'.$name, true);
            } catch (FakeFilesystemException $exception) {
                if ($exception->failure() !== FakeFilesystemFailure::NotFound) {
                    throw new CleanupException('cleanup_storage_unknown');
                }
            }
        }

        return true;
    }

    private function rawWorkspaceEntries(FakeFilesystemClient $client, string $workspaceId): array
    {
        try {
            return $client->listWorkspaceRootForCleanup($workspaceId);
        } catch (FakeFilesystemException $exception) {
            if ($exception->failure() === FakeFilesystemFailure::NotFound) {
                return [];
            }

            throw new CleanupException('cleanup_storage_unknown');
        }
    }

    private function purgeManagedWorkspace(ContentCleanupIntent $intent, string $workspaceId, bool $managedShell): void
    {
        $baseUrl = (string) config('wiki.ffs.base_url');
        $token = (string) config('wiki.ffs.service_token');

        if ($baseUrl === '' || $token === '') {
            if ($this->managedRowsExist($workspaceId)) {
                throw new CleanupException('cleanup_storage_unavailable');
            }

            return;
        }

        for ($round = 0; $round < 6; $round++) {
            $entries = $this->managedEntries($workspaceId, $managedShell);

            if ($entries === []) {
                return;
            }

            foreach ($entries as $entry) {
                $handle = (string) ($entry['handle'] ?? '');
                $kind = (string) ($entry['kind'] ?? 'raw');

                if ($handle === '') {
                    throw new CleanupException('cleanup_storage_unknown');
                }

                $mutationId = 'wmut_'.substr(hash('sha256', $workspaceId.'|'.$handle), 0, 36);

                try {
                    $receipt = app(ManagedFilesystem::class)->mutate(
                        $workspaceId,
                        [
                            'mutation_id' => $mutationId,
                            'operation' => 'delete',
                            'kind' => $kind,
                            'handle' => $handle,
                            'expected_revision' => (int) ($entry['revision'] ?? 0),
                        ],
                        'cleanup:'.$intent->getKey(),
                        'cleanup:'.$intent->getKey(),
                        'lifecycle',
                    );
                } catch (WikiException $exception) {
                    if ($exception->errorCode === 'not_found') {
                        continue;
                    }

                    throw new CleanupException('cleanup_storage_unconfirmed');
                }

                if (($receipt['deleted'] ?? null) !== true || ($receipt['handle'] ?? null) !== $handle) {
                    throw new CleanupException('cleanup_storage_unconfirmed');
                }
            }
        }

        if ($this->managedEntries($workspaceId, $managedShell) !== []) {
            throw new CleanupException('cleanup_storage_unconfirmed');
        }
    }

    private function managedConfigured(): bool
    {
        return (string) config('wiki.ffs.base_url') !== '' && (string) config('wiki.ffs.service_token') !== '';
    }

    private function managedEntries(string $workspaceId, bool $requireRegisteredScope): array
    {
        $cursor = null;
        $revision = null;
        $total = null;
        $entries = [];
        $seen = [];

        do {
            $filters = ['kind' => '', 'query' => '', 'limit' => 1000];

            if ($cursor !== null) {
                $filters['cursor'] = $cursor;
            }

            try {
                $page = app(ManagedFilesystem::class)->inventory($workspaceId, $filters);
            } catch (WikiException $exception) {
                if ($exception->errorCode === 'not_found' && ! $requireRegisteredScope) {
                    return [];
                }

                if ($exception->errorCode === 'revision_conflict') {
                    throw new CleanupException('cleanup_storage_unconfirmed');
                }

                throw new CleanupException('cleanup_storage_unknown');
            }

            if ($requireRegisteredScope) {
                $pageEntries = $page['entries'] ?? null;
                $pageRevision = $page['inventory_revision'] ?? null;
                $pageTotal = $page['total_count'] ?? null;

                if (
                    ! is_array($pageEntries)
                    || ! array_is_list($pageEntries)
                    || ! is_int($pageRevision)
                    || $pageRevision < 1
                    || ! is_int($pageTotal)
                    || $pageTotal < 0
                    || ! is_bool($page['is_complete'] ?? null)
                    || ($total !== null && $pageTotal !== $total)
                ) {
                    throw new CleanupException('cleanup_storage_unknown');
                }

                $total = $pageTotal;
            }

            if ($revision === null) {
                $revision = $page['inventory_revision'] ?? null;
            } elseif (($page['inventory_revision'] ?? null) !== $revision) {
                throw new CleanupException('cleanup_storage_unconfirmed');
            }

            foreach ($page['entries'] ?? [] as $entry) {
                if (is_array($entry)) {
                    $entries[] = $entry;
                } elseif ($requireRegisteredScope) {
                    throw new CleanupException('cleanup_storage_unknown');
                }
            }

            $next = $page['next_cursor'] ?? null;
            $complete = (bool) ($page['is_complete'] ?? false);

            if (! $complete) {
                if (! is_string($next) || $next === '' || isset($seen[$next])) {
                    throw new CleanupException('cleanup_storage_unknown');
                }

                $seen[$next] = true;
                $cursor = $next;
            }
        } while (! $complete);

        if ($requireRegisteredScope && ($next !== null || count($entries) !== $total)) {
            throw new CleanupException('cleanup_storage_unconfirmed');
        }

        return $entries;
    }

    private function purgeWikiDatabase(string $workspaceId): void
    {
        $sourceIds = WikiSource::query()->where('workspace_id', $workspaceId)->pluck('id');
        $operationIds = WikiOperation::query()->where('workspace_id', $workspaceId)->pluck('id');
        $eventIds = WikiWebhookEvent::query()->where('workspace_id', $workspaceId)->pluck('id');
        $jobIds = FileConversionJob::query()->whereIn('file_id', $sourceIds)->pluck('id');

        FileConversionAttempt::query()->whereIn('conversion_job_id', $jobIds)->delete();
        FileConversionJob::query()->whereIn('id', $jobIds)->delete();
        WikiWebhookDeliveryAttempt::query()->whereIn('event_id', $eventIds)->delete();
        WikiWebhookEvent::query()->where('workspace_id', $workspaceId)->delete();
        WikiClassification::query()->whereIn('operation_id', $operationIds)->delete();
        WikiOperationFile::query()->where('workspace_id', $workspaceId)->delete();
        DB::table('wiki_file_attempts')->whereIn('operation_id', $operationIds)->delete();
        WikiOperation::query()->where('workspace_id', $workspaceId)->delete();
        WikiCategoryEntry::query()->where('workspace_id', $workspaceId)->delete();
        WikiCategory::query()->where('workspace_id', $workspaceId)->delete();
        WikiArtifact::query()->where('workspace_id', $workspaceId)->delete();
        WikiMutationIntent::query()->where('workspace_id', $workspaceId)->delete();
        WikiUploadIntent::query()->where('workspace_id', $workspaceId)->delete();
        WikiWorkspaceState::query()->whereKey($workspaceId)->delete();
        WikiSource::query()->where('workspace_id', $workspaceId)->delete();
    }

    private function managedRowsExist(string $workspaceId): bool
    {
        return WikiArtifact::query()->where('workspace_id', $workspaceId)->exists()
            || WikiSource::query()->where('workspace_id', $workspaceId)->whereNotNull('ffs_handle')->exists()
            || WikiMutationIntent::query()->where('workspace_id', $workspaceId)->exists();
    }

    private function assertWorkspaceClean(string $workspaceId, bool $managedShell): void
    {
        $chatIds = Chat::withTrashed()->where('workspace_id', $workspaceId)->pluck('id');
        $projectId = (string) DB::table('workspaces')->where('id', $workspaceId)->value('project_id');
        $cronIds = DB::table('chat_crons')
            ->where('project_id', $projectId)
            ->where('workspace_id', $workspaceId)
            ->pluck('id');

        $dirty = DB::table('chat_contexts')->whereIn('chat_id', $chatIds)->exists()
            || DB::table('chat_message_inputs')->whereIn('chat_id', $chatIds)->exists()
            || DB::table('pii_dictionary_turns')->where('workspace_id', $workspaceId)->exists()
            || DB::table('pii_dictionary_scopes')->where('workspace_id', $workspaceId)->exists()
            || ChatAttachment::query()->where('workspace_id', $workspaceId)->exists()
            || WikiSource::query()->where('workspace_id', $workspaceId)->exists()
            || WikiOperation::query()->where('workspace_id', $workspaceId)->exists()
            || WikiCategory::query()->where('workspace_id', $workspaceId)->exists()
            || WikiArtifact::query()->where('workspace_id', $workspaceId)->exists()
            || DB::table('chat_crons')->where('project_id', $projectId)->where('workspace_id', $workspaceId)->where('prompt', '!=', '')->exists()
            || DB::table('chat_cron_occurrences')->where('project_id', $projectId)->where(function ($query) use ($cronIds, $chatIds): void {
                $query->whereIn('cron_id', $cronIds->all())->orWhereIn('destination_chat_id', $chatIds->all());
            })->whereNotNull('prompt')->exists();

        if ($dirty) {
            throw new CleanupException('cleanup_residual_content');
        }

        if (DB::table('execution_turn_journal')->whereIn('chat_id', $chatIds)->where('status', 'running')->exists()) {
            throw new CleanupException('cleanup_paid_work_pending');
        }

        $this->assertRawWorkspaceClean($workspaceId, $managedShell);

        if (! $this->managedConfigured()) {
            if ($this->managedRowsExist($workspaceId)) {
                throw new CleanupException('cleanup_storage_unavailable');
            }
        } elseif ($this->managedEntries($workspaceId, $managedShell) !== []) {
            throw new CleanupException('cleanup_storage_unconfirmed');
        }
    }

    private function assertChatClean(string $projectId, string $workspaceId, string $chatId): void
    {
        $cronIds = DB::table('chat_crons')
            ->where('project_id', $projectId)
            ->where('workspace_id', $workspaceId)
            ->where('origin_chat_id', $chatId)
            ->pluck('id');
        $dirty = DB::table('chat_contexts')->where('chat_id', $chatId)->exists()
            || DB::table('chat_message_inputs')->where('chat_id', $chatId)->exists()
            || DB::table('pii_dictionary_turns')->where('chat_id', $chatId)->exists()
            || DB::table('pii_dictionary_scopes')->where('chat_id', $chatId)->exists()
            || ChatAttachment::query()->where('chat_id', $chatId)->exists()
            || DB::table('chat_crons')->where('project_id', $projectId)->where('workspace_id', $workspaceId)->where('origin_chat_id', $chatId)->where('prompt', '!=', '')->exists()
            || DB::table('chat_cron_occurrences')->where('project_id', $projectId)->where(function ($query) use ($cronIds, $chatId): void {
                $query->whereIn('cron_id', $cronIds->all())->orWhere('destination_chat_id', $chatId);
            })->whereNotNull('prompt')->exists();

        if ($dirty) {
            throw new CleanupException('cleanup_residual_content');
        }

        if (DB::table('execution_turn_journal')->where('chat_id', $chatId)->where('status', 'running')->exists()) {
            throw new CleanupException('cleanup_paid_work_pending');
        }
    }

    private function assertRawWorkspaceClean(string $workspaceId, bool $managedShell): void
    {
        $client = FakeFilesystemClient::fromConfig();

        if (! $client->configured()) {
            throw new CleanupException('cleanup_storage_unavailable');
        }

        if ($managedShell) {
            if ($this->rawWorkspaceEntries($client, $workspaceId) !== []) {
                throw new CleanupException('cleanup_residual_content');
            }

            return;
        }

        try {
            $client->metadata($workspaceId, '/');
        } catch (FakeFilesystemException $exception) {
            if ($exception->failure() === FakeFilesystemFailure::NotFound) {
                return;
            }

            throw new CleanupException('cleanup_storage_unknown');
        }

        throw new CleanupException('cleanup_residual_content');
    }

    private function mapFailure(Throwable $exception): string
    {
        if ($exception instanceof CleanupException) {
            return $exception->errorCode;
        }

        if ($exception instanceof WikiException) {
            return 'cleanup_purge_unconfirmed';
        }

        if ($exception instanceof FakeFilesystemException) {
            return 'cleanup_storage_unknown';
        }

        return 'cleanup_internal_error';
    }
}
