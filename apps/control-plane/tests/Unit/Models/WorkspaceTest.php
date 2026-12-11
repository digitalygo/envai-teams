<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\Project;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

describe('Workspace', function (): void {
    it('uses wsp_ prefix for its key', function (): void {
        $workspace = Workspace::factory()->create();

        expect($workspace->getKey())->toStartWith('wsp_');
    });

    it('does not mass assign project_id, created_by_user_id or user_id', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();

        $workspace = new Workspace([
            'name' => 'Test workspace',
            'metadata' => [],
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect($workspace->project_id)->toBeNull();
        expect($workspace->created_by_user_id)->toBeNull();
        expect($workspace->getAttributes())->not->toHaveKey('user_id');
    });

    it('defaults metadata to an empty array on new models', function (): void {
        $workspace = new Workspace(['name' => 'Test workspace']);

        expect($workspace->metadata)->toBe([]);
    });

    it('defaults metadata to an empty object at the database level', function (): void {
        $project = Project::factory()->create();
        $id = Workspace::prefix().'_'.(string) Str::ulid();

        DB::table('workspaces')->insert([
            'id' => $id,
            'project_id' => $project->getKey(),
            'name' => 'Test workspace',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(Workspace::query()->find($id)->metadata)->toBe([]);
    });

    it('casts metadata to array', function (): void {
        $workspace = Workspace::factory()->create(['metadata' => ['region' => 'eu-west']]);

        $fresh = $workspace->fresh();

        expect($fresh->metadata)->toBe(['region' => 'eu-west']);
        expect($fresh->metadata)->toBeArray();
    });

    it('returns the project and the creator audit', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);

        expect($workspace->project->getKey())->toBe($project->getKey());
        expect($workspace->creator->getKey())->toBe($user->getKey());
        expect($workspace->creator)->toBeInstanceOf(User::class);
    });

    it('keeps the workspace when the creator is deleted', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);

        $user->delete();

        expect($workspace->fresh())->not->toBeNull();
        expect($workspace->fresh()->created_by_user_id)->toBeNull();
    });

    it('returns its chats', function (): void {
        $workspace = Workspace::factory()->create();
        Chat::factory()->count(2)->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $workspace->project_id,
        ]);

        expect($workspace->chats)->toHaveCount(2);
        expect($workspace->chats->first())->toBeInstanceOf(Chat::class);
    });

    it('soft deletes the workspace', function (): void {
        $workspace = Workspace::factory()->create();

        $workspace->delete();

        expect(Workspace::query()->find($workspace->getKey()))->toBeNull();
        expect(Workspace::withTrashed()->find($workspace->getKey()))->not->toBeNull();
    });
});
