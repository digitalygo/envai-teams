<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

describe('Workspace', function (): void {
    it('uses wsp_ prefix for its key', function (): void {
        $workspace = Workspace::factory()->create();

        expect($workspace->getKey())->toStartWith('wsp_');
    });

    it('does not mass assign user_id', function (): void {
        $user = User::factory()->create();

        $workspace = new Workspace([
            'name' => 'Test workspace',
            'metadata' => [],
            'user_id' => $user->getKey(),
        ]);

        expect($workspace->user_id)->toBeNull();
    });

    it('defaults metadata to an empty array on new models', function (): void {
        $workspace = new Workspace(['name' => 'Test workspace']);

        expect($workspace->metadata)->toBe([]);
    });

    it('defaults metadata to an empty object at the database level', function (): void {
        $user = User::factory()->create();
        $id = Workspace::prefix().'_'.(string) Str::ulid();

        DB::table('workspaces')->insert([
            'id' => $id,
            'user_id' => $user->getKey(),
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

    it('returns the owner user', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);

        expect($workspace->owner->getKey())->toBe($user->getKey());
        expect($workspace->owner)->toBeInstanceOf(User::class);
    });

    it('returns its chats', function (): void {
        $workspace = Workspace::factory()->create();
        Chat::factory()->count(2)->create(['workspace_id' => $workspace->getKey()]);

        expect($workspace->chats)->toHaveCount(2);
        expect($workspace->chats->first())->toBeInstanceOf(Chat::class);
    });
});
