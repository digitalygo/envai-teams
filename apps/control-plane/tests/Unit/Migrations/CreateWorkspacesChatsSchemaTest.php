<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;

describe('workspaces and chats schema', function (): void {
    it('rejects a chat whose user_id is not the workspace owner', function (): void {
        $owner = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $other = User::factory()->create();

        expect(function () use ($workspace, $other): void {
            DB::beginTransaction();
            Chat::factory()->create([
                'workspace_id' => $workspace->getKey(),
                'user_id' => $other->getKey(),
            ]);
            DB::commit();
        })->toThrow(QueryException::class);

        DB::rollBack();

        expect(Chat::query()->count())->toBe(0);
    });

    it('rejects a chat referencing a missing workspace', function (): void {
        $owner = User::factory()->create();

        expect(fn () => Chat::factory()->create([
            'workspace_id' => 'wsp_doesnotexist',
            'user_id' => $owner->getKey(),
        ]))->toThrow(QueryException::class);
    });

    it('rejects a chat referencing a missing team', function (): void {
        $owner = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        expect(fn () => Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $owner->getKey(),
            'team_id' => 'team_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ]))->toThrow(QueryException::class);
    });

    it('rejects a chat without a team', function (): void {
        $owner = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        expect(fn () => Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $owner->getKey(),
            'team_id' => null,
        ]))->toThrow(QueryException::class);
    });

    it('cascades chat deletion when the workspace is deleted', function (): void {
        $workspace = Workspace::factory()->create();
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey()]);

        $workspace->delete();

        expect(Chat::query()->find($chat->getKey()))->toBeNull();
    });

    it('cascades workspace and chat deletion when the owner is deleted', function (): void {
        $owner = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey()]);

        $owner->delete();

        expect(Workspace::query()->find($workspace->getKey()))->toBeNull();
        expect(Chat::query()->find($chat->getKey()))->toBeNull();
    });
});
