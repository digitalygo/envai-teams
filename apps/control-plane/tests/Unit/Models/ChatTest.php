<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Project;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;

describe('Chat', function (): void {
    it('uses cht_ prefix for its key', function (): void {
        $chat = Chat::factory()->create();

        expect($chat->getKey())->toStartWith('cht_');
    });

    it('does not mass assign workspace_id, project_id, created_by_user_id or user_id', function (): void {
        $workspace = Workspace::factory()->create();
        $user = User::factory()->create();

        $chat = new Chat([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $workspace->project_id,
            'created_by_user_id' => $user->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect($chat->workspace_id)->toBeNull();
        expect($chat->project_id)->toBeNull();
        expect($chat->created_by_user_id)->toBeNull();
        expect($chat->getAttributes())->not->toHaveKey('user_id');
    });

    it('does not mass assign title', function (): void {
        $chat = new Chat(['title' => 'Ignored title']);

        expect($chat->title)->toBeNull();
    });

    it('assigns a team of the same project by default', function (): void {
        $chat = Chat::factory()->create();

        expect($chat->team_id)->not->toBeNull();
        expect($chat->team_id)->toStartWith('team_');
        expect(Team::query()->findOrFail($chat->team_id)->project_id)->toBe($chat->project_id);
    });

    it('returns the workspace and team it belongs to', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $team = Team::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'team_id' => $team->getKey(),
        ]);

        expect($chat->workspace->getKey())->toBe($workspace->getKey());
        expect($chat->team->getKey())->toBe($team->getKey());
        expect($chat->workspace)->toBeInstanceOf(Workspace::class);
        expect($chat->team)->toBeInstanceOf(Team::class);
    });

    it('returns the creator audit without making it the owner of the project', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);

        expect($chat->creator->getKey())->toBe($user->getKey());
        expect($chat->creator)->toBeInstanceOf(User::class);
        expect($chat->project->getKey())->toBe($project->getKey());
    });

    it('soft deletes the chat', function (): void {
        $chat = Chat::factory()->create();

        $chat->delete();

        expect(Chat::query()->find($chat->getKey()))->toBeNull();
        expect(Chat::withTrashed()->find($chat->getKey()))->not->toBeNull();
    });
});
