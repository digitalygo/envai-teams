<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Team;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;
use Tests\Support\ConcurrentDatabaseWorker;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Team and chat serialization', function (): void {
    it('rejects a team deletion when a concurrent chat creation commits first', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $workers = [];

        try {
            $writer = ConcurrentDatabaseWorker::start([
                'operation' => 'team-chat-writer',
                'project_id' => $project->getKey(),
                'workspace_id' => $workspace->getKey(),
                'team_id' => $team->getKey(),
            ]);
            $workers[] = $writer;
            $writer->waitForSignal('locked');

            $delete = ConcurrentDatabaseWorker::start([
                'operation' => 'team-delete',
                'team_id' => $team->getKey(),
            ]);
            $workers[] = $delete;
            ConcurrentDatabaseWorker::waitForLockWaiters([$delete]);

            $writer->releaseSignal('release');
            $writer->wait();
            $delete->wait();

            expect($writer->exitCode())->toBe(0)
                ->and($writer->result())->toBe('success')
                ->and($delete->exitCode())->toBe(0)
                ->and($delete->result())->toContain('"status":409')
                ->and(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(1)
                ->and(Team::query()->whereKey($team->getKey())->exists())->toBeTrue();
        } finally {
            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            purgeTeamChatFixtures($company->getKey(), $project->getKey(), $workspace->getKey(), $team->getKey());
            $connection->beginTransaction();
        }
    });

    it('rejects a chat creation when a concurrent team deletion commits first', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany();
        $project = $this->createProject($company);
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $workers = [];

        try {
            $delete = ConcurrentDatabaseWorker::start([
                'operation' => 'team-delete',
                'team_id' => $team->getKey(),
            ]);
            $workers[] = $delete;
            $delete->waitForSignal('locked');

            $writer = ConcurrentDatabaseWorker::start([
                'operation' => 'team-chat-writer',
                'project_id' => $project->getKey(),
                'workspace_id' => $workspace->getKey(),
                'team_id' => $team->getKey(),
            ]);
            $workers[] = $writer;
            ConcurrentDatabaseWorker::waitForLockWaiters([$writer]);

            $delete->releaseSignal('release');
            $delete->wait();
            $writer->wait();

            expect($delete->exitCode())->toBe(0)
                ->and($delete->result())->toBe('success')
                ->and($writer->exitCode())->toBe(0)
                ->and($writer->result())->toBe('validation-error')
                ->and(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(0)
                ->and(Team::query()->whereKey($team->getKey())->exists())->toBeFalse()
                ->and(Team::withTrashed()->whereKey($team->getKey())->exists())->toBeTrue();
        } finally {
            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            purgeTeamChatFixtures($company->getKey(), $project->getKey(), $workspace->getKey(), $team->getKey());
            $connection->beginTransaction();
        }
    });
});

function purgeTeamChatFixtures(string $companyId, string $projectId, string $workspaceId, string $teamId): void
{
    DB::table('chats')->where('workspace_id', $workspaceId)->delete();
    DB::table('workspaces')->where('id', $workspaceId)->delete();
    DB::table('teams')->where('id', $teamId)->delete();
    DB::table('agent_definitions')->where('project_id', $projectId)->delete();
    DB::table('projects')->where('id', $projectId)->delete();
    DB::table('company_memberships')->where('company_id', $companyId)->delete();
    DB::table('companies')->where('id', $companyId)->delete();
}
