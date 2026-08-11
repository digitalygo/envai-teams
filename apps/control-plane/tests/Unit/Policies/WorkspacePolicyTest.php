<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Policies\WorkspacePolicy;

describe('WorkspacePolicy', function (): void {
    it('allows any authenticated user to list workspaces', function (): void {
        $policy = new WorkspacePolicy;
        $user = User::factory()->create();

        expect($policy->viewAny($user))->toBeTrue();
    });

    it('allows any authenticated user to create workspaces', function (): void {
        $policy = new WorkspacePolicy;
        $user = User::factory()->create();

        expect($policy->create($user))->toBeTrue();
    });

    it('allows the owner to view the workspace', function (): void {
        $policy = new WorkspacePolicy;
        $owner = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->view($owner, $workspace))->toBeTrue();
    });

    it('denies a non-owner user to view the workspace', function (): void {
        $policy = new WorkspacePolicy;
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->view($other, $workspace))->toBeFalse();
    });

    it('allows the owner to update the workspace', function (): void {
        $policy = new WorkspacePolicy;
        $owner = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->update($owner, $workspace))->toBeTrue();
    });

    it('denies a non-owner user to update the workspace', function (): void {
        $policy = new WorkspacePolicy;
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->update($other, $workspace))->toBeFalse();
    });

    it('allows the owner to delete the workspace', function (): void {
        $policy = new WorkspacePolicy;
        $owner = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->delete($owner, $workspace))->toBeTrue();
    });

    it('denies a non-owner user to delete the workspace', function (): void {
        $policy = new WorkspacePolicy;
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->delete($other, $workspace))->toBeFalse();
    });
});
