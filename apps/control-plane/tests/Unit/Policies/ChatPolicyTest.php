<?php

declare(strict_types=1);

use App\Enums\PrincipalKind;
use App\Models\Chat;
use App\Models\Project;
use App\Models\User;
use App\Models\Workspace;
use App\Policies\ChatPolicy;
use App\Services\Tenancy\ProjectContext;

function chatPolicyFor(Project $project): ChatPolicy
{
    $context = new ProjectContext;
    $context->initialize(PrincipalKind::User, $project->getKey(), null, 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV');

    return new ChatPolicy($context);
}

describe('ChatPolicy', function (): void {
    it('allows a human with project context to list and create chats', function (): void {
        $project = Project::factory()->create();
        $policy = chatPolicyFor($project);
        $user = User::factory()->create();

        expect($policy->viewAny($user))->toBeTrue();
        expect($policy->create($user))->toBeTrue();
    });

    it('allows access to a chat of the same project', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $project->getKey(),
        ]);
        $policy = chatPolicyFor($project);
        $user = User::factory()->create();

        expect($policy->view($user, $chat))->toBeTrue();
        expect($policy->update($user, $chat))->toBeTrue();
        expect($policy->delete($user, $chat))->toBeTrue();
    });

    it('denies access to a chat of another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $otherProject->getKey()]);
        $chat = Chat::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'project_id' => $otherProject->getKey(),
        ]);
        $policy = chatPolicyFor($project);
        $user = User::factory()->create();

        expect($policy->view($user, $chat))->toBeFalse();
        expect($policy->update($user, $chat))->toBeFalse();
        expect($policy->delete($user, $chat))->toBeFalse();
    });

    it('denies when no project context is resolved', function (): void {
        $policy = new ChatPolicy(new ProjectContext);
        $user = User::factory()->create();
        $chat = Chat::factory()->create();

        expect($policy->viewAny($user))->toBeFalse();
        expect($policy->view($user, $chat))->toBeFalse();
    });
});
