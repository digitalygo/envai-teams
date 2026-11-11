<?php

declare(strict_types=1);

namespace App\Services\ChatCron;

use App\Exceptions\CronApiException;
use App\Models\AgentDefinition;
use App\Models\AiUsageScope;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\Team;
use App\Models\Workspace;
use App\Services\ChatCron\Enums\ChatCronDispatchMode;
use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\TenantLocks;
use App\Services\Tenancy\TenantMutationGuard;
use Carbon\CarbonImmutable;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Database\Eloquent\ModelNotFoundException;
use Illuminate\Support\Facades\DB;

final class ChatCronOriginAccess
{
    public function __construct(
        private readonly ProjectAccess $projectAccess,
        private readonly TenantMutationGuard $mutationGuard,
        private readonly TenantLocks $tenantLocks,
    ) {}

    public function assertToolCall(array $data): array
    {
        $projectId = (string) $data['project_id'];
        $apiKeyId = (string) $data['api_key_id'];
        $workspaceId = (string) $data['workspace_id'];
        $chatId = (string) $data['origin_chat_id'];
        $agentId = (string) $data['agent_id'];

        $this->lockParents($projectId, $apiKeyId, $workspaceId, $chatId);
        $this->lockAgent($projectId, $agentId);
        $this->tenantLocks->lockWorkspaceContentShared($workspaceId);
        $this->assertActiveKey($projectId, $apiKeyId);

        $workspace = Workspace::query()
            ->whereKey($workspaceId)
            ->where('project_id', $projectId)
            ->first();
        $chat = Chat::query()
            ->whereKey($chatId)
            ->where('project_id', $projectId)
            ->where('workspace_id', $workspaceId)
            ->first();
        $agent = AgentDefinition::query()
            ->whereKey($agentId)
            ->where('project_id', $projectId)
            ->first();
        $team = $chat?->team_id === null
            ? null
            : Team::query()->whereKey($chat->team_id)->where('project_id', $projectId)->first();

        if ($workspace === null || $chat === null || $agent === null || $team === null) {
            throw CronApiException::scopeDenied();
        }

        $this->lockTeam($projectId, (string) $team->getKey());
        $this->assertRunningTurn(
            projectId: $projectId,
            apiKeyId: $apiKeyId,
            workspaceId: $workspaceId,
            chatId: $chatId,
            turnId: (string) $data['turn_id'],
            claimToken: (string) $data['claim_token'],
            fence: (int) $data['fence'],
        );

        return [$workspace, $chat, $agent, $team];
    }

    public function assertActiveCronOrigin(ChatCron $cron): void
    {
        $projectId = (string) $cron->project_id;
        $apiKeyId = (string) $cron->api_key_id;
        $workspaceId = (string) $cron->workspace_id;
        $chatId = (string) $cron->origin_chat_id;

        $this->lockParents($projectId, $apiKeyId, $workspaceId, $chatId);
        $this->lockTeam($projectId, (string) $cron->team_id);
        $this->tenantLocks->lockWorkspaceContentShared($workspaceId);
        $this->assertActiveKey($projectId, $apiKeyId);

        $parentsMatch = Workspace::query()
            ->whereKey($workspaceId)
            ->where('project_id', $projectId)
            ->exists()
            && Chat::query()
                ->whereKey($chatId)
                ->where('project_id', $projectId)
                ->where('workspace_id', $workspaceId)
                ->where('team_id', $cron->team_id)
                ->exists()
            && Team::query()
                ->whereKey($cron->team_id)
                ->where('project_id', $projectId)
                ->exists();

        if (! $parentsMatch) {
            throw CronApiException::scopeDenied();
        }
    }

    public function assertAdmittedTurn(
        ChatCron $cron,
        string $turnId,
        string $executionApiKeyId,
        ChatCronDispatchMode $dispatchMode,
        string $targetChatId,
    ): void {
        if ($turnId === '' || $executionApiKeyId === '') {
            throw CronApiException::conflict('occurrence_receipt_invalid');
        }

        if ($dispatchMode === ChatCronDispatchMode::TurnStarted && $executionApiKeyId !== $cron->api_key_id) {
            throw CronApiException::conflict('occurrence_execution_key_conflict');
        }

        $this->lockApiKey((string) $cron->project_id, $executionApiKeyId);
        $this->assertActiveKey((string) $cron->project_id, $executionApiKeyId);

        if ($dispatchMode === ChatCronDispatchMode::TurnStarted) {
            return;
        }

        $this->assertRunningTurn(
            projectId: (string) $cron->project_id,
            apiKeyId: $executionApiKeyId,
            workspaceId: (string) $cron->workspace_id,
            chatId: $targetChatId,
            turnId: $turnId,
        );
    }

    private function lockParents(string $projectId, string $apiKeyId, string $workspaceId, string $chatId): void
    {
        try {
            $this->mutationGuard->lockProject($projectId);
            $this->mutationGuard->lockApiKey($projectId, $apiKeyId);
            $this->mutationGuard->lockWorkspace($projectId, $workspaceId);
            $this->mutationGuard->lockChat($projectId, $workspaceId, $chatId);
        } catch (ModelNotFoundException) {
            throw CronApiException::scopeDenied();
        }
    }

    private function lockApiKey(string $projectId, string $apiKeyId): void
    {
        try {
            $this->mutationGuard->lockApiKey($projectId, $apiKeyId);
        } catch (ModelNotFoundException) {
            throw CronApiException::scopeDenied();
        }
    }

    private function lockAgent(string $projectId, string $agentId): void
    {
        try {
            $this->mutationGuard->lockAgent($projectId, $agentId);
        } catch (ModelNotFoundException) {
            throw CronApiException::scopeDenied();
        }
    }

    private function lockTeam(string $projectId, string $teamId): void
    {
        try {
            $this->mutationGuard->lockTeam($projectId, $teamId);
        } catch (ModelNotFoundException) {
            throw CronApiException::scopeDenied();
        }
    }

    private function assertActiveKey(string $projectId, string $apiKeyId): void
    {
        try {
            $this->projectAccess->activeKey($projectId, $apiKeyId);
        } catch (AuthenticationException) {
            throw CronApiException::scopeDenied();
        }
    }

    private function assertRunningTurn(
        string $projectId,
        string $apiKeyId,
        string $workspaceId,
        string $chatId,
        string $turnId,
        ?string $claimToken = null,
        ?int $fence = null,
    ): void {
        $journalQuery = DB::table('execution_turn_journal')
            ->where('turn_id', $turnId)
            ->where('project_id', $projectId)
            ->where('api_key_id', $apiKeyId)
            ->where('workspace_id', $workspaceId)
            ->where('chat_id', $chatId)
            ->where('status', 'running');

        if ($claimToken !== null) {
            $journalQuery->where('claim_token', $claimToken)->where('fence', $fence);
        }

        $journal = $journalQuery->lockForUpdate()->first();
        $scope = AiUsageScope::query()
            ->where('origin_type', 'turn')
            ->where('origin_id', $turnId)
            ->where('project_id', $projectId)
            ->where('api_key_id', $apiKeyId)
            ->where('workspace_id', $workspaceId)
            ->where('chat_id', $chatId)
            ->where('status', 'open')
            ->whereNull('close_requested_at')
            ->lockForUpdate()
            ->first();

        $databaseNow = DB::getDriverName() === 'pgsql'
            ? CarbonImmutable::parse(DB::scalar('SELECT clock_timestamp()'))
            : CarbonImmutable::now();

        if ($journal === null
            || $scope === null
            || $journal->lease_expires_at === null
            || CarbonImmutable::parse($journal->lease_expires_at)->lessThanOrEqualTo($databaseNow)) {
            throw CronApiException::scopeDenied();
        }
    }
}
