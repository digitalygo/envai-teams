<?php

declare(strict_types=1);

namespace App\Services\Cleanup;

use App\Models\AgentDefinition;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\ContentCleanupIntent;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\ProjectSkill;
use App\Models\ProjectTool;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use App\Services\ChatCron\ChatCronGuardService;
use App\Services\Tenancy\TenancyAccess;
use App\Services\Tenancy\TenantLocks;
use Illuminate\Database\Eloquent\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final class ContentCutService
{
    public function __construct(
        private readonly TenantLocks $locks,
        private readonly TenancyAccess $access,
        private readonly ChatCronGuardService $cronGuards,
    ) {}

    public function deleteCompany(User $actor, string $companyId): array
    {
        return DB::transaction(function () use ($actor, $companyId): array {
            $company = $this->locks->lockCompanyForCut($companyId);
            $this->access->assertCompanyAdmin($actor, $company);

            $projects = $this->locks->lockCompanyProjectsForCut($companyId);
            $workspaces = $this->lockProjectWorkspaces($projects->modelKeys());
            $chats = $this->lockWorkspaceChats($workspaces->modelKeys());
            $this->lockWorkspaceContent($workspaces->modelKeys());
            $this->purgeCronContentForChats($chats);

            foreach ($chats as $chat) {
                $this->stampChat($chat);
            }

            foreach ($workspaces as $workspace) {
                $this->stampWorkspace($workspace);
            }

            foreach ($projects as $project) {
                $this->stampProject($project);
                $this->stampProjectResources((string) $project->getKey());
            }

            $this->stampCompany($company);

            $this->revokeProjectKeys($projects->modelKeys());

            ProjectMembership::query()->whereIn('project_id', $projects->modelKeys())->delete();
            CompanyMembership::query()->where('company_id', $companyId)->delete();
            CompanyInvitation::query()->where('company_id', $companyId)->delete();

            $intents = $this->enqueueWorkspaces($companyId, $workspaces);
            $intents = [...$intents, ...$this->enqueueProjects($companyId, $projects)];
            $intents[] = $this->enqueue(ContentCleanupIntent::KIND_COMPANY, $companyId, null, null, null);

            return $intents;
        });
    }

    public function deleteProject(User $actor, string $projectId): array
    {
        return DB::transaction(function () use ($actor, $projectId): array {
            $companyId = (string) Project::query()->whereKey($projectId)->value('company_id');
            $company = $this->locks->lockCompanyForCut($companyId);
            $this->access->assertCompanyAdmin($actor, $company);

            $project = $this->locks->lockProjectForCut($projectId);

            if ((string) $project->company_id !== (string) $company->getKey()) {
                throw new NotFoundHttpException;
            }

            $workspaces = $this->locks->lockWorkspacesForCut($projectId);
            $chats = $this->lockWorkspaceChats($workspaces->modelKeys());
            $this->lockWorkspaceContent($workspaces->modelKeys());
            $this->purgeCronContentForChats($chats);

            foreach ($chats as $chat) {
                $this->stampChat($chat);
            }

            foreach ($workspaces as $workspace) {
                $this->stampWorkspace($workspace);
            }

            $this->stampProject($project);
            $this->stampProjectResources($projectId);

            $this->revokeProjectKeys([$projectId]);

            ProjectMembership::query()->where('project_id', $projectId)->delete();

            $intents = $this->enqueueWorkspaces($companyId, $workspaces);
            $intents[] = $this->enqueue(ContentCleanupIntent::KIND_PROJECT, $companyId, $projectId, null, null);

            return $intents;
        });
    }

    public function deleteWorkspace(string $projectId, string $workspaceId): array
    {
        return DB::transaction(function () use ($projectId, $workspaceId): array {
            $companyId = (string) Project::query()->whereKey($projectId)->value('company_id');
            $company = $this->locks->lockCompanyForCut($companyId);
            $project = $this->locks->lockProjectForCut($projectId);

            if ((string) $project->company_id !== (string) $company->getKey()) {
                throw new NotFoundHttpException;
            }

            $workspace = $this->locks->lockWorkspaceForCut($projectId, $workspaceId);
            $chats = $this->locks->lockChatsForCut($workspaceId);
            $this->locks->lockWorkspaceContentExclusive($workspaceId);
            $this->purgeCronContentForChats($chats);

            foreach ($chats as $chat) {
                $this->stampChat($chat);
            }

            $this->stampWorkspace($workspace);
            $intent = $this->enqueue(ContentCleanupIntent::KIND_WORKSPACE, $companyId, $projectId, $workspaceId, null);

            return [$intent];
        });
    }

    public function deleteChat(string $projectId, string $workspaceId, string $chatId): array
    {
        return DB::transaction(function () use ($projectId, $workspaceId, $chatId): array {
            $companyId = (string) Project::query()->whereKey($projectId)->value('company_id');
            $company = $this->locks->lockCompanyForCut($companyId);
            $project = $this->locks->lockProjectForCut($projectId);

            if ((string) $project->company_id !== (string) $company->getKey()) {
                throw new NotFoundHttpException;
            }

            $workspace = $this->locks->lockWorkspaceForCut($projectId, $workspaceId);
            $chat = $this->locks->lockChatForCut($workspaceId, $chatId);
            $this->locks->lockWorkspaceContentExclusive($workspaceId);
            $this->purgeCronContentForChats(new Collection([$chat]));

            $this->stampChat($chat);

            return [$this->enqueue(ContentCleanupIntent::KIND_CHAT, $companyId, $projectId, (string) $workspace->getKey(), $chatId)];
        });
    }

    private function purgeCronContentForChats(Collection $chats): void
    {
        $chatIds = $chats->modelKeys();
        $this->cronGuards->assertDeletableChats($chatIds);

        foreach ($chats->groupBy('project_id') as $projectId => $projectChats) {
            $projectChatIds = $projectChats->modelKeys();
            $cronIds = DB::table('chat_crons')
                ->where('project_id', $projectId)
                ->whereIn('origin_chat_id', $projectChatIds)
                ->pluck('id');

            if ($cronIds->isNotEmpty()) {
                DB::table('chat_crons')
                    ->where('project_id', $projectId)
                    ->whereIn('id', $cronIds->all())
                    ->update(['prompt' => '']);
            }

            DB::table('chat_cron_occurrences')
                ->where('project_id', $projectId)
                ->where(function ($query) use ($cronIds, $projectChatIds): void {
                    $query->whereIn('cron_id', $cronIds->all())
                        ->orWhereIn('destination_chat_id', $projectChatIds);
                })
                ->update(['prompt' => null]);
        }
    }

    private function lockProjectWorkspaces(array $projectIds): Collection
    {
        if ($projectIds === []) {
            return new Collection;
        }

        return Workspace::withTrashed()
            ->whereIn('project_id', $projectIds)
            ->orderBy('id')
            ->lockForUpdate()
            ->get();
    }

    private function lockWorkspaceChats(array $workspaceIds): Collection
    {
        if ($workspaceIds === []) {
            return new Collection;
        }

        return Chat::withTrashed()
            ->whereIn('workspace_id', $workspaceIds)
            ->orderBy('id')
            ->lockForUpdate()
            ->get();
    }

    private function lockWorkspaceContent(array $workspaceIds): void
    {
        $ids = array_map(static fn ($id): string => (string) $id, $workspaceIds);
        sort($ids, SORT_STRING);

        foreach ($ids as $workspaceId) {
            $this->locks->lockWorkspaceContentExclusive($workspaceId);
        }
    }

    private function revokeProjectKeys(array $projectIds): void
    {
        foreach (ApiKey::query()->whereIn('project_id', $projectIds)->orderBy('id')->lockForUpdate()->get() as $key) {
            $key->forceFill([
                'name' => $this->tombstoneName($key->getKey()),
                'revoked_at' => $key->revoked_at ?? now(),
            ])->save();
        }
    }

    private function stampCompany(Company $company): void
    {
        $company->forceFill(['name' => $this->tombstoneName($company->getKey())])->save();
        $company->delete();
    }

    private function stampProject(Project $project): void
    {
        $project->forceFill([
            'name' => $this->tombstoneName($project->getKey()),
            'description' => null,
        ])->save();
        $project->delete();
    }

    private function stampWorkspace(Workspace $workspace): void
    {
        $workspace->forceFill([
            'name' => $this->tombstoneName($workspace->getKey()),
            'metadata' => [],
        ])->save();
        $workspace->delete();
    }

    private function stampChat(Chat $chat): void
    {
        $chat->forceFill(['title' => null])->save();
        $chat->delete();
    }

    private function stampProjectResources(string $projectId): void
    {
        ProjectSkill::query()->where('project_id', $projectId)->delete();

        $agents = AgentDefinition::query()
            ->where('project_id', $projectId)
            ->orderBy('id')
            ->lockForUpdate()
            ->get();

        foreach ($agents as $agent) {
            $agent->forceFill([
                'name' => $this->tombstoneName($agent->getKey()),
                'description' => null,
                'system_prompt' => '',
                'model' => null,
                'mode' => 'subagent',
                'tools_enabled' => [],
                'external_tools_enabled' => [],
                'permissions' => [],
                'config' => [],
                'can_write_knowledge' => false,
                'can_write_skills' => false,
            ])->save();
            $agent->delete();
        }

        $teams = Team::query()
            ->where('project_id', $projectId)
            ->orderBy('id')
            ->lockForUpdate()
            ->get();

        foreach ($teams as $team) {
            $team->forceFill([
                'name' => $this->tombstoneName($team->getKey()),
                'description' => null,
            ])->save();
            $team->delete();
        }

        $tools = ProjectTool::query()
            ->where('project_id', $projectId)
            ->orderBy('id')
            ->lockForUpdate()
            ->get();

        foreach ($tools as $tool) {
            $tool->forceFill([
                'name' => $this->tombstoneName($tool->getKey()),
                'description' => null,
                'parameters' => [],
            ])->save();
            $tool->delete();
        }
    }

    private function enqueueWorkspaces(string $companyId, Collection $workspaces): array
    {
        $projectByWorkspace = [];

        foreach ($workspaces as $workspace) {
            $projectByWorkspace[(string) $workspace->getKey()] = (string) $workspace->project_id;
        }

        $intents = [];

        foreach ($workspaces->sortBy('id') as $workspace) {
            $intents[] = $this->enqueue(
                ContentCleanupIntent::KIND_WORKSPACE,
                $companyId,
                $projectByWorkspace[(string) $workspace->getKey()] ?? null,
                (string) $workspace->getKey(),
                null,
            );
        }

        return $intents;
    }

    private function enqueueProjects(string $companyId, Collection $projects): array
    {
        $intents = [];

        foreach ($projects->sortBy('id') as $project) {
            $intents[] = $this->enqueue(
                ContentCleanupIntent::KIND_PROJECT,
                $companyId,
                (string) $project->getKey(),
                null,
                null,
            );
        }

        return $intents;
    }

    private function enqueue(
        string $kind,
        ?string $companyId,
        ?string $projectId,
        ?string $workspaceId,
        ?string $chatId,
    ): ContentCleanupIntent {
        $query = ContentCleanupIntent::query()
            ->where('kind', $kind)
            ->where('company_id', $companyId)
            ->where('project_id', $projectId)
            ->where('workspace_id', $workspaceId)
            ->where('chat_id', $chatId)
            ->open()
            ->orderBy('created_at');

        $existing = $query->first();

        if ($existing !== null) {
            return $existing;
        }

        return ContentCleanupIntent::query()->create([
            'id' => 'cln_'.Str::ulid(),
            'kind' => $kind,
            'company_id' => $companyId,
            'project_id' => $projectId,
            'workspace_id' => $workspaceId,
            'chat_id' => $chatId,
            'status' => ContentCleanupIntent::STATUS_PENDING,
            'attempts' => 0,
            'deadline_at' => now()->addSeconds((int) config('envai.cleanup.deadline_seconds', 60)),
        ]);
    }

    private function tombstoneName(string $id): string
    {
        return 'deleted-'.$id;
    }
}
