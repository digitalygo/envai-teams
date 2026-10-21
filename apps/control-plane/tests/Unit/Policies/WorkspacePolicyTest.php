<?php

declare(strict_types=1);

use App\Auth\ProjectKeyPrincipal;
use App\Enums\PrincipalKind;
use App\Models\Project;
use App\Models\User;
use App\Models\Workspace;
use App\Policies\WorkspacePolicy;
use App\Services\Tenancy\ProjectContext;

function workspacePolicyFor(Project $project, bool $human = true): WorkspacePolicy
{
    $context = new ProjectContext;
    $context->initialize(
        $human ? PrincipalKind::User : PrincipalKind::ProjectKey,
        $project->getKey(),
        $human ? null : 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        $human ? 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV' : null,
    );

    return new WorkspacePolicy($context);
}

describe('WorkspacePolicy', function (): void {
    it('allows a human with project context to list and create workspaces', function (): void {
        $project = Project::factory()->create();
        $policy = workspacePolicyFor($project);
        $user = User::factory()->create();

        expect($policy->viewAny($user))->toBeTrue();
        expect($policy->create($user))->toBeTrue();
    });

    it('allows a project key to list and create within its project', function (): void {
        $project = Project::factory()->create();
        $context = new ProjectContext;
        $context->initialize(PrincipalKind::ProjectKey, $project->getKey(), 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV', null);
        $policy = new WorkspacePolicy($context);

        expect($policy->viewAny(new ProjectKeyPrincipal($project->getKey(), 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV')))->toBeTrue();
        expect($policy->create(new ProjectKeyPrincipal($project->getKey(), 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV')))->toBeTrue();
    });

    it('allows access to a workspace of the same project', function (): void {
        $project = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $project->getKey()]);
        $policy = workspacePolicyFor($project);
        $user = User::factory()->create();

        expect($policy->view($user, $workspace))->toBeTrue();
        expect($policy->update($user, $workspace))->toBeTrue();
        expect($policy->delete($user, $workspace))->toBeTrue();
    });

    it('denies access to a workspace of another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $workspace = Workspace::factory()->create(['project_id' => $otherProject->getKey()]);
        $policy = workspacePolicyFor($project);
        $user = User::factory()->create();

        expect($policy->view($user, $workspace))->toBeFalse();
        expect($policy->update($user, $workspace))->toBeFalse();
        expect($policy->delete($user, $workspace))->toBeFalse();
    });

    it('denies when no project context is resolved', function (): void {
        $policy = new WorkspacePolicy(new ProjectContext);
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create();

        expect($policy->viewAny($user))->toBeFalse();
        expect($policy->create($user))->toBeFalse();
        expect($policy->view($user, $workspace))->toBeFalse();
    });
});
