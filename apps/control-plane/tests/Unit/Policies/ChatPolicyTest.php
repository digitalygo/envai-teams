<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\User;
use App\Models\Workspace;
use App\Policies\ChatPolicy;

describe('ChatPolicy', function (): void {
    it('allows any authenticated user to list chats', function (): void {
        $policy = new ChatPolicy;
        $user = User::factory()->create();

        expect($policy->viewAny($user))->toBeTrue();
    });

    it('allows any authenticated user to create chats', function (): void {
        $policy = new ChatPolicy;
        $user = User::factory()->create();

        expect($policy->create($user))->toBeTrue();
    });

    it('allows the owner to view the chat', function (): void {
        $policy = new ChatPolicy;
        $owner = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $owner->getKey(),
        ]);

        expect($policy->view($owner, $chat))->toBeTrue();
    });

    it('denies a non-owner user to view the chat', function (): void {
        $policy = new ChatPolicy;
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $owner->getKey(),
        ]);

        expect($policy->view($other, $chat))->toBeFalse();
    });

    it('allows the owner to update the chat', function (): void {
        $policy = new ChatPolicy;
        $owner = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $owner->getKey(),
        ]);

        expect($policy->update($owner, $chat))->toBeTrue();
    });

    it('denies a non-owner user to update the chat', function (): void {
        $policy = new ChatPolicy;
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $owner->getKey(),
        ]);

        expect($policy->update($other, $chat))->toBeFalse();
    });

    it('allows the owner to delete the chat', function (): void {
        $policy = new ChatPolicy;
        $owner = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $owner->getKey(),
        ]);

        expect($policy->delete($owner, $chat))->toBeTrue();
    });

    it('denies a non-owner user to delete the chat', function (): void {
        $policy = new ChatPolicy;
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $owner->getKey(),
        ]);

        expect($policy->delete($other, $chat))->toBeFalse();
    });
});
