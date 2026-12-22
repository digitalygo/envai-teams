<?php

declare(strict_types=1);

namespace App\Services\Tenancy;

use App\Models\Chat;
use App\Models\Company;
use App\Models\Project;
use App\Models\Workspace;
use Illuminate\Database\Eloquent\Collection;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class TenantLocks
{
    private const WORKSPACE_CONTENT_NAMESPACE = 'envai.workspace.content';

    public function lockLiveCompany(string $companyId): Company
    {
        $company = Company::query()->whereKey($companyId)->whereNull('deleted_at')->lockForUpdate()->first();

        if ($company === null) {
            throw new NotFoundHttpException;
        }

        return $company;
    }

    public function lockCompanyForCut(string $companyId): Company
    {
        try {
            return Company::query()->whereKey($companyId)->lockForUpdate()->firstOrFail();
        } catch (ModelNotFoundException) {
            throw new NotFoundHttpException;
        }
    }

    public function lockCompanyProjectsForCut(string $companyId): Collection
    {
        return Project::withTrashed()
            ->where('company_id', $companyId)
            ->orderBy('id')
            ->lockForUpdate()
            ->get();
    }

    public function lockProjectForCut(string $projectId): Project
    {
        try {
            return Project::query()->whereKey($projectId)->lockForUpdate()->firstOrFail();
        } catch (ModelNotFoundException) {
            throw new NotFoundHttpException;
        }
    }

    public function lockWorkspacesForCut(string $projectId): Collection
    {
        return Workspace::withTrashed()
            ->where('project_id', $projectId)
            ->orderBy('id')
            ->lockForUpdate()
            ->get();
    }

    public function lockWorkspaceForCut(string $projectId, string $workspaceId): Workspace
    {
        $workspace = Workspace::query()
            ->whereKey($workspaceId)
            ->where('project_id', $projectId)
            ->lockForUpdate()
            ->first();

        if ($workspace === null) {
            throw new NotFoundHttpException;
        }

        return $workspace;
    }

    public function lockChatsForCut(string $workspaceId): Collection
    {
        return Chat::query()
            ->where('workspace_id', $workspaceId)
            ->orderBy('id')
            ->lockForUpdate()
            ->get();
    }

    public function lockChatForCut(string $workspaceId, string $chatId): Chat
    {
        $chat = Chat::query()
            ->whereKey($chatId)
            ->where('workspace_id', $workspaceId)
            ->lockForUpdate()
            ->first();

        if ($chat === null) {
            throw new NotFoundHttpException;
        }

        return $chat;
    }

    public function lockWorkspaceContentExclusive(string $workspaceId): void
    {
        DB::selectOne(
            'SELECT pg_advisory_xact_lock(hashtext(?), hashtext(?))',
            [self::WORKSPACE_CONTENT_NAMESPACE, $workspaceId],
        );
    }

    public function lockWorkspaceContentShared(string $workspaceId): void
    {
        DB::selectOne(
            'SELECT pg_advisory_xact_lock_shared(hashtext(?), hashtext(?))',
            [self::WORKSPACE_CONTENT_NAMESPACE, $workspaceId],
        );
    }

    public function lockLiveProjectForContent(string $projectId): bool
    {
        return $this->lockLiveParent($projectId, null);
    }

    public function lockLiveMediaProject(string $projectId): bool
    {
        $companyId = DB::table('projects')->where('id', $projectId)->value('company_id');

        return $companyId !== null
            && DB::table('companies')->where('id', $companyId)->whereNull('deleted_at')->sharedLock()->first(['id']) !== null
            && DB::table('projects')->where('id', $projectId)->where('company_id', $companyId)->whereNull('deleted_at')->sharedLock()->first(['id']) !== null;
    }

    public function lockLiveWorkspaceForContent(string $projectId, string $workspaceId, bool $lock = true): bool
    {
        if (! $lock) {
            return $this->liveWorkspaceExists($projectId, $workspaceId);
        }

        return $this->lockLiveParent($projectId, $workspaceId);
    }

    public function lockLiveChatForContent(string $projectId, string $workspaceId, string $chatId, bool $lock = true): bool
    {
        $sql = 'SELECT c.id FROM chats c JOIN workspaces w ON w.id = c.workspace_id'
            .' WHERE c.id = ? AND c.workspace_id = ? AND w.project_id = ? AND c.deleted_at IS NULL AND w.deleted_at IS NULL';

        if ($lock) {
            $sql .= ' FOR SHARE OF c';
        }

        return DB::select($sql, [$chatId, $workspaceId, $projectId]) !== [];
    }

    public function lockLiveAgentForContent(string $projectId, string $agentId, bool $lock = true): bool
    {
        return $this->lockLiveProjectChild('agent_definitions', 'id', $agentId, $projectId, $lock);
    }

    public function lockLiveTeamForContent(string $projectId, string $teamId, bool $lock = true): bool
    {
        return $this->lockLiveProjectChild('teams', 'id', $teamId, $projectId, $lock);
    }

    public function lockLiveProjectToolForContent(string $projectId, string $name, bool $lock = true): bool
    {
        return $this->lockLiveProjectChild('project_tools', 'name', $name, $projectId, $lock);
    }

    public function lockLiveApiKeyForContent(string $projectId, string $apiKeyId, bool $lock = true): bool
    {
        $sql = 'SELECT id FROM api_keys WHERE id = ? AND project_id = ?';

        if ($lock) {
            $sql .= ' FOR SHARE';
        }

        return DB::select($sql, [$apiKeyId, $projectId]) !== [];
    }

    public function lockLiveApiKeyExclusiveForContent(string $projectId, string $apiKeyId): bool
    {
        return DB::select('SELECT id FROM api_keys WHERE id = ? AND project_id = ? FOR UPDATE', [$apiKeyId, $projectId]) !== [];
    }

    private function liveWorkspaceExists(string $projectId, string $workspaceId): bool
    {
        return DB::select(
            'SELECT w.id FROM workspaces w JOIN projects p ON p.id = w.project_id JOIN companies c ON c.id = p.company_id'
            .' WHERE w.id = ? AND p.id = ? AND w.deleted_at IS NULL AND p.deleted_at IS NULL AND c.deleted_at IS NULL',
            [$workspaceId, $projectId],
        ) !== [];
    }

    private function lockLiveProjectChild(string $table, string $column, string $value, string $projectId, bool $lock): bool
    {
        $sql = 'SELECT id FROM '.$table.' WHERE '.$column.' = ? AND project_id = ? AND deleted_at IS NULL';

        if ($lock) {
            $sql .= ' FOR SHARE';
        }

        return DB::select($sql, [$value, $projectId]) !== [];
    }

    private function lockLiveParent(string $projectId, ?string $workspaceId): bool
    {
        $sql = 'SELECT p.id FROM projects p JOIN companies c ON c.id = p.company_id';
        $bindings = [$projectId];

        if ($workspaceId === null) {
            $sql .= ' WHERE p.id = ? AND p.deleted_at IS NULL AND c.deleted_at IS NULL FOR SHARE OF p, c';
        } else {
            $sql = 'SELECT w.id FROM workspaces w JOIN projects p ON p.id = w.project_id JOIN companies c ON c.id = p.company_id'
                .' WHERE w.id = ? AND p.id = ? AND w.deleted_at IS NULL AND p.deleted_at IS NULL AND c.deleted_at IS NULL FOR SHARE OF w';
            $bindings = [$workspaceId, $projectId];
        }

        return DB::select($sql, $bindings) !== [];
    }
}
