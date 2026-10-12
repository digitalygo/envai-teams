<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\User;
use App\Models\Workspace;

describe('Chat', function (): void {
    it('uses cht_ prefix for its key', function (): void {
        $chat = Chat::factory()->create();

        expect($chat->getKey())->toStartWith('cht_');
    });

    it('does not mass assign workspace_id or user_id', function (): void {
        $workspace = Workspace::factory()->create();
        $user = User::factory()->create();

        $chat = new Chat([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect($chat->workspace_id)->toBeNull();
        expect($chat->user_id)->toBeNull();
    });

    it('does not mass assign title', function (): void {
        $chat = new Chat([
            'title' => 'Ignored title',
        ]);

        expect($chat->title)->toBeNull();
    });

    it('assigns a team by default', function (): void {
        $chat = Chat::factory()->create();

        expect($chat->team_id)->not->toBeNull();
        expect($chat->team_id)->toStartWith('team_');
    });

    it('returns the workspace it belongs to', function (): void {
        $workspace = Workspace::factory()->create();
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey()]);

        expect($chat->workspace->getKey())->toBe($workspace->getKey());
        expect($chat->workspace)->toBeInstanceOf(Workspace::class);
    });

    it('returns the owner user', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect($chat->owner->getKey())->toBe($user->getKey());
        expect($chat->owner)->toBeInstanceOf(User::class);
    });
});
