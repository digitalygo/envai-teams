<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\UserTool;
use App\Policies\UserToolPolicy;

describe('UserToolPolicy', function (): void {
    it('allows any authenticated user to list user tools', function (): void {
        $policy = new UserToolPolicy;
        $user = User::factory()->create();

        expect($policy->viewAny($user))->toBeTrue();
    });

    it('allows any authenticated user to create user tools', function (): void {
        $policy = new UserToolPolicy;
        $user = User::factory()->create();

        expect($policy->create($user))->toBeTrue();
    });

    it('allows the owner to view the tool', function (): void {
        $policy = new UserToolPolicy;
        $owner = User::factory()->create();
        $tool = UserTool::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->view($owner, $tool))->toBeTrue();
    });

    it('denies a non-owner user to view the tool', function (): void {
        $policy = new UserToolPolicy;
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $tool = UserTool::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->view($other, $tool))->toBeFalse();
    });

    it('allows the owner to update the tool', function (): void {
        $policy = new UserToolPolicy;
        $owner = User::factory()->create();
        $tool = UserTool::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->update($owner, $tool))->toBeTrue();
    });

    it('denies a non-owner user to update the tool', function (): void {
        $policy = new UserToolPolicy;
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $tool = UserTool::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->update($other, $tool))->toBeFalse();
    });

    it('allows the owner to delete the tool', function (): void {
        $policy = new UserToolPolicy;
        $owner = User::factory()->create();
        $tool = UserTool::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->delete($owner, $tool))->toBeTrue();
    });

    it('denies a non-owner user to delete the tool', function (): void {
        $policy = new UserToolPolicy;
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $tool = UserTool::factory()->create(['user_id' => $owner->getKey()]);

        expect($policy->delete($other, $tool))->toBeFalse();
    });
});
