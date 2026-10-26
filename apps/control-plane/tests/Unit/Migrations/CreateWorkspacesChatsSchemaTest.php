<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Project;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;

describe('workspaces and chats schema', function (): void {
    it('rejects a chat whose workspace belongs to another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $otherProject->getKey()]);

        expect(function () use ($workspace, $project): void {
            DB::beginTransaction();
            Chat::factory()->create([
                'workspace_id' => $workspace->getKey(),
                'project_id' => $project->getKey(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();

        expect(Chat::query()->count())->toBe(0);
    });

    it('rejects a chat referencing a missing workspace', function (): void {
        $project = Project::factory()->create();

        expect(fn () => Chat::factory()->create([
            'workspace_id' => 'wsp_doesnotexist',
            'project_id' => $project->getKey(),
        ]))->toThrow(QueryException::class);
    });

    it('rejects a chat referencing a missing team', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        expect(fn () => Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => 'team_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ]))->toThrow(QueryException::class);
    });

    it('rejects a chat whose team belongs to another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $foreignTeam = Team::factory()->create(['project_id' => $otherProject->getKey()]);

        expect(function () use ($workspace, $project, $foreignTeam): void {
            DB::beginTransaction();
            Chat::factory()->create([
                'workspace_id' => $workspace->getKey(),
                'project_id' => $project->getKey(),
                'team_id' => $foreignTeam->getKey(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();
    });

    it('rejects a chat without a team', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);

        expect(fn () => Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => null,
        ]))->toThrow(QueryException::class);
    });

    it('keeps chats as soft-deleted tombstones when the workspace is soft deleted', function (): void {
        $workspace = Workspace::factory()->create();
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $workspace->project_id,
        ]);

        $workspace->delete();

        expect(Chat::query()->find($chat->getKey()))->not->toBeNull();
        expect(Workspace::query()->find($workspace->getKey()))->toBeNull();
        expect(Workspace::withTrashed()->find($workspace->getKey()))->not->toBeNull();
    });

    it('keeps workspaces and chats when the creator is deleted', function (): void {
        $creator = User::factory()->create();
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $creator->getKey(),
        ]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'created_by_user_id' => $creator->getKey(),
        ]);

        $creator->delete();

        expect(Workspace::query()->find($workspace->getKey()))->not->toBeNull();
        expect(Chat::query()->find($chat->getKey()))->not->toBeNull();
        expect($workspace->fresh()->created_by_user_id)->toBeNull();
        expect($chat->fresh()->created_by_user_id)->toBeNull();
    });

    it('restricts hard deletion of a workspace while a chat references it', function (): void {
        $workspace = Workspace::factory()->create();
        Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $workspace->project_id,
        ]);

        expect(fn () => $workspace->forceDelete())->toThrow(QueryException::class);
    });
});
