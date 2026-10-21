<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Tests\Support\ConcurrentDatabaseWorker;
use Tests\Support\FakeFilesystemHttpFake;
use Tests\Support\InteractsWithContentCleanup;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class, InteractsWithContentCleanup::class);

describe('Cut and writer serialization', function (): void {
    it('waits for a writer that committed after the cut started, then removes its content', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany();
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        $workers = [];

        try {
            $writer = ConcurrentDatabaseWorker::start([
                'operation' => 'workspace-writer',
                'project_id' => $project->getKey(),
                'workspace_id' => $workspace->getKey(),
                'chat_id' => $chat->getKey(),
                'sentinel' => 'late-writer-content',
            ]);
            $workers[] = $writer;
            $writer->waitForSignal('locked');

            $cut = ConcurrentDatabaseWorker::start([
                'operation' => 'workspace-cut',
                'project_id' => $project->getKey(),
                'workspace_id' => $workspace->getKey(),
            ]);
            $workers[] = $cut;
            ConcurrentDatabaseWorker::waitForLockWaiters([$cut]);

            $writer->releaseSignal('release');
            $writer->wait();
            $cut->releaseSignal('release');
            $cut->wait();

            expect($writer->exitCode())->toBe(0)
                ->and($cut->exitCode())->toBe(0)
                ->and($cut->result())->toBe('success')
                ->and(Workspace::query()->whereKey($workspace->getKey())->exists())->toBeFalse()
                ->and(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeTrue();

            new FakeFilesystemHttpFake(directories: ['/workspaces/'.$workspace->getKey()]);
            config(['envai.fake_filesystem.api_url' => 'http://vfs.test']);
            $this->processCleanup();

            expect(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeFalse();
        } finally {
            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            purgeCommittedFixtures($company->getKey(), $project->getKey(), $workspace->getKey(), $chat->getKey());
            $connection->beginTransaction();
        }
    });

    it('rejects a request that resolved before the cut and resumes after it', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany();
        $project = $this->createProject($company);
        [$workspace, $team, $chat] = $this->conversation($project);
        $probe = 'guard-probes/'.(string) Str::ulid().'.txt';
        $workers = [];

        try {
            $cut = ConcurrentDatabaseWorker::start([
                'operation' => 'workspace-cut',
                'project_id' => $project->getKey(),
                'workspace_id' => $workspace->getKey(),
            ]);
            $workers[] = $cut;
            $cut->waitForSignal('locked');

            $writer = ConcurrentDatabaseWorker::start([
                'operation' => 'guard-writer',
                'project_id' => $project->getKey(),
                'workspace_id' => $workspace->getKey(),
                'team_id' => $team->getKey(),
                'fs_probe' => $probe,
            ]);
            $workers[] = $writer;
            $writer->waitForSignal('resolved');
            $writer->releaseSignal('go');
            ConcurrentDatabaseWorker::waitForLockWaiters([$writer]);

            $cut->releaseSignal('release');
            $cut->wait();
            $writer->wait();

            $tombstone = Workspace::withTrashed()->findOrFail($workspace->getKey());

            expect($cut->exitCode())->toBe(0)
                ->and($cut->result())->toBe('success')
                ->and($writer->exitCode())->toBe(0)
                ->and($writer->result())->toContain('"status":404')
                ->and(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(0)
                ->and(Chat::withTrashed()->where('workspace_id', $workspace->getKey())->count())->toBe(1)
                ->and($tombstone->name)->toBe('deleted-'.$workspace->getKey())
                ->and($tombstone->metadata)->toBe([]);

            Storage::disk('local')->assertMissing($probe);
        } finally {
            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            if (Storage::disk('local')->exists($probe)) {
                Storage::disk('local')->delete($probe);
            }

            DB::table('chats')->where('workspace_id', $workspace->getKey())->delete();
            purgeCommittedFixtures($company->getKey(), $project->getKey(), $workspace->getKey(), (string) $chat->getKey());
            $connection->beginTransaction();
        }
    });

    it('rejects a writer that starts after the cut holds the parent locks', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany();
        $project = $this->createProject($company);
        [$workspace, , $chat] = $this->conversation($project);
        $workers = [];

        try {
            $cut = ConcurrentDatabaseWorker::start([
                'operation' => 'workspace-cut',
                'project_id' => $project->getKey(),
                'workspace_id' => $workspace->getKey(),
            ]);
            $workers[] = $cut;
            $cut->waitForSignal('locked');

            $writer = ConcurrentDatabaseWorker::start([
                'operation' => 'workspace-writer',
                'project_id' => $project->getKey(),
                'workspace_id' => $workspace->getKey(),
                'chat_id' => $chat->getKey(),
                'sentinel' => 'blocked-writer-content',
            ]);
            $workers[] = $writer;
            ConcurrentDatabaseWorker::waitForLockWaiters([$writer]);

            $cut->releaseSignal('release');
            $cut->wait();
            $writer->wait();

            expect($cut->exitCode())->toBe(0)
                ->and($writer->exitCode())->toBe(0)
                ->and($writer->result())->toContain('"status":404')
                ->and(DB::table('chat_contexts')->where('chat_id', $chat->getKey())->exists())->toBeFalse()
                ->and(Chat::query()->whereKey($chat->getKey())->exists())->toBeFalse();
        } finally {
            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            purgeCommittedFixtures($company->getKey(), $project->getKey(), $workspace->getKey(), $chat->getKey());
            $connection->beginTransaction();
        }
    });
});

function purgeCommittedFixtures(string $companyId, string $projectId, string $workspaceId, string $chatId): void
{
    DB::table('content_cleanup_intents')->where('project_id', $projectId)->delete();
    DB::table('chat_contexts')->where('chat_id', $chatId)->delete();
    DB::table('chat_events')->where('chat_id', $chatId)->delete();
    DB::table('chat_message_inputs')->where('chat_id', $chatId)->delete();
    DB::table('execution_turn_journal')->where('chat_id', $chatId)->delete();
    DB::table('chats')->where('id', $chatId)->delete();
    DB::table('workspaces')->where('id', $workspaceId)->delete();
    DB::table('teams')->where('project_id', $projectId)->delete();
    DB::table('agent_definitions')->where('project_id', $projectId)->delete();
    DB::table('projects')->where('id', $projectId)->delete();
    DB::table('company_memberships')->where('company_id', $companyId)->delete();
    DB::table('companies')->where('id', $companyId)->delete();
}
