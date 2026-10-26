<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\AiUsageScope;
use App\Models\Chat;
use App\Models\WikiOperation;
use App\Models\WikiOperationFile;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\TenantMutationGuard;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

final class WikiActor
{
    public function __construct(
        public readonly string $projectId,
        public readonly string $apiKeyId,
        public readonly ?string $actorUserId,
        public readonly string $workspaceId,
        public readonly array $proof,
    ) {}

    public function operation(bool $requireActiveOrigin = true): ?WikiOperation
    {
        if (! isset($this->proof['operation_id'])) {
            if ($requireActiveOrigin) {
                $this->assertActiveOrigin();
            }
            $chat = Chat::query()->whereKey($this->proof['chat_id'] ?? '')->where('project_id', $this->projectId)->where('workspace_id', $this->workspaceId)->exists();
            $journal = DB::table('execution_turn_journal')->where('turn_id', $this->proof['turn_id'] ?? '')->where('chat_id', $this->proof['chat_id'] ?? '')->where('project_id', $this->projectId)->where('api_key_id', $this->apiKeyId)->where('workspace_id', $this->workspaceId)->where('status', 'running')->where('claim_token', $this->proof['claim_token'] ?? '')->where('fence', $this->proof['fence'] ?? -1)->lockForUpdate()->first();
            $scope = AiUsageScope::query()->where('origin_type', 'turn')->where('origin_id', $this->proof['turn_id'] ?? '')->where('project_id', $this->projectId)->where('api_key_id', $this->apiKeyId)->where('workspace_id', $this->workspaceId)->where('status', 'open')->whereNull('close_requested_at')->where('chat_id', $this->proof['chat_id'] ?? '')->lockForUpdate()->first();
            $databaseNow = DB::getDriverName() === 'pgsql' ? CarbonImmutable::parse(DB::scalar('SELECT clock_timestamp()')) : now();
            if (! $chat || ! $scope || $journal === null || $journal->lease_expires_at === null || CarbonImmutable::parse($journal->lease_expires_at)->lte($databaseNow)) {
                throw new WikiException('invalid_retrieval_actor', 403);
            }

            return null;
        }
        $operation = WikiOperation::query()->whereKey($this->proof['operation_id'])->where('project_id', $this->projectId)->where('api_key_id', $this->apiKeyId)->where('workspace_id', $this->workspaceId)->where('status', 'running')->where('claim_token', $this->proof['claim_token'] ?? '')->where('fence', $this->proof['fence'] ?? -1)->where('phase', $this->proof['phase'] ?? '')->lockForUpdate()->first();
        if ($operation === null) {
            throw new WikiException('lease_lost');
        }
        $this->assertUnexpired($operation);
        if ($requireActiveOrigin) {
            $this->assertActiveOrigin();
        }
        if (isset($this->proof['attempt_id'])) {
            $valid = DB::table('wiki_file_attempts as a')->join('wiki_operation_files as f', function ($join): void {
                $join->on('f.operation_id', '=', 'a.operation_id')->on('f.file_id', '=', 'a.file_id')->on('f.phase', '=', 'a.phase');
            })->where('a.id', $this->proof['attempt_id'])->where('a.operation_id', $operation->id)->where('a.file_id', $this->proof['file_id'] ?? '')->where('a.phase', $operation->phase)->where('a.fence', $this->proof['attempt_fence'] ?? -1)->where('a.status', 'running')->where('a.lease_expires_at', '>', DB::raw(DB::getDriverName() === 'pgsql' ? 'clock_timestamp()' : 'CURRENT_TIMESTAMP'))->whereColumn('f.active_attempt_id', 'a.id')->whereColumn('f.attempt_fence', 'a.fence')->exists();
            if (! $valid) {
                throw new WikiException('file_attempt_superseded');
            }
        }

        return $operation;
    }

    public function completedOperation(): ?WikiOperation
    {
        if (! isset($this->proof['operation_id'])) {
            return null;
        }

        return WikiOperation::query()
            ->whereKey($this->proof['operation_id'])
            ->where('project_id', $this->projectId)
            ->where('api_key_id', $this->apiKeyId)
            ->where('workspace_id', $this->workspaceId)
            ->where('claim_token', $this->proof['claim_token'] ?? '')
            ->where('fence', $this->proof['fence'] ?? -1)
            ->whereIn('status', ['completed', 'failed'])
            ->first();
    }

    public function transaction(callable $callback): mixed
    {
        return DB::transaction(function () use ($callback): mixed {
            app(TenantMutationGuard::class)->lockProject($this->projectId);
            $result = $callback();
            $this->operation();

            return $result;
        });
    }

    public function assertUnexpired(WikiOperation $operation): void
    {
        $databaseNow = DB::getDriverName() === 'pgsql' ? CarbonImmutable::parse(DB::scalar('SELECT clock_timestamp()')) : now();
        if ($operation->lease_expires_at === null || $operation->lease_expires_at->lte($databaseNow)) {
            throw new WikiException('lease_lost');
        }
    }

    public function role(): string
    {
        return $this->operation()?->phase ?? 'retrieval';
    }

    public function requireRole(string ...$roles): void
    {
        if (! in_array($this->role(), $roles, true)) {
            throw new WikiException('forbidden_wiki_action', 403);
        }
    }

    public function assigned(string $fileId, string $phase): WikiOperationFile
    {
        $operation = $this->operation();
        if ($operation === null || $operation->phase !== $phase) {
            throw new WikiException('forbidden_wiki_action', 403);
        }
        if (isset($this->proof['file_id']) && $this->proof['file_id'] !== $fileId) {
            throw new WikiException('file_not_assigned', 403);
        }
        $assignment = WikiOperationFile::query()->where('operation_id', $operation->id)->where('phase', $phase)->where('file_id', $fileId)->first();
        if ($assignment === null) {
            throw new WikiException('file_not_assigned', 403);
        }

        return $assignment;
    }

    public function holder(): string
    {
        return (string) ($this->proof['attempt_id'] ?? $this->proof['claim_token'] ?? $this->proof['turn_id'] ?? '');
    }

    public function originId(): string
    {
        return (string) ($this->proof['operation_id'] ?? $this->proof['turn_id'] ?? '');
    }

    private function assertActiveOrigin(): void
    {
        try {
            app(ProjectAccess::class)->activeKey($this->projectId, $this->apiKeyId);
        } catch (\Throwable) {
            throw new WikiException('forbidden_scope', 403);
        }
        if (! Workspace::query()->whereKey($this->workspaceId)->where('project_id', $this->projectId)->exists()) {
            throw new WikiException('forbidden_scope', 403);
        }
    }
}
