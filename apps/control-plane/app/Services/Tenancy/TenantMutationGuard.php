<?php

declare(strict_types=1);

namespace App\Services\Tenancy;

use Illuminate\Database\Eloquent\ModelNotFoundException;

final class TenantMutationGuard
{
    public function __construct(private readonly TenantLocks $locks) {}

    public function lockProject(string $projectId): void
    {
        if (! $this->locks->lockLiveProjectForContent($projectId)) {
            throw new ModelNotFoundException;
        }
    }

    public function lockWorkspace(string $projectId, string $workspaceId, bool $lock = true): void
    {
        if (! $this->locks->lockLiveWorkspaceForContent($projectId, $workspaceId, $lock)) {
            throw new ModelNotFoundException;
        }
    }

    public function lockChat(string $projectId, string $workspaceId, string $chatId, bool $lock = true): void
    {
        if (! $this->locks->lockLiveChatForContent($projectId, $workspaceId, $chatId, $lock)) {
            throw new ModelNotFoundException;
        }
    }

    public function lockAgent(string $projectId, string $agentId, bool $lock = true): void
    {
        if (! $this->locks->lockLiveAgentForContent($projectId, $agentId, $lock)) {
            throw new ModelNotFoundException;
        }
    }

    public function lockTeam(string $projectId, string $teamId, bool $lock = true): void
    {
        if (! $this->locks->lockLiveTeamForContent($projectId, $teamId, $lock)) {
            throw new ModelNotFoundException;
        }
    }

    public function lockProjectTool(string $projectId, string $name, bool $lock = true): void
    {
        if (! $this->locks->lockLiveProjectToolForContent($projectId, $name, $lock)) {
            throw new ModelNotFoundException;
        }
    }

    public function lockApiKey(string $projectId, string $apiKeyId, bool $lock = true): void
    {
        if (! $this->locks->lockLiveApiKeyForContent($projectId, $apiKeyId, $lock)) {
            throw new ModelNotFoundException;
        }
    }

    public function projectIsLive(string $projectId): bool
    {
        return $this->locks->lockLiveProjectForContent($projectId);
    }
}
