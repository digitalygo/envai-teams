<?php

declare(strict_types=1);

use App\Enums\PrincipalKind;
use App\Models\Project;
use App\Models\ProjectTool;
use App\Models\User;
use App\Policies\ProjectToolPolicy;
use App\Services\Tenancy\ProjectContext;

function projectToolPolicyFor(Project $project): ProjectToolPolicy
{
    $context = new ProjectContext;
    $context->initialize(PrincipalKind::User, $project->getKey(), null, 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV');

    return new ProjectToolPolicy($context);
}

describe('ProjectToolPolicy', function (): void {
    it('allows a human with project context to list and create tools', function (): void {
        $project = Project::factory()->create();
        $policy = projectToolPolicyFor($project);
        $user = User::factory()->create();

        expect($policy->viewAny($user))->toBeTrue();
        expect($policy->create($user))->toBeTrue();
    });

    it('allows access to a tool of the same project', function (): void {
        $project = Project::factory()->create();
        $tool = ProjectTool::factory()->create(['project_id' => $project->getKey()]);
        $policy = projectToolPolicyFor($project);
        $user = User::factory()->create();

        expect($policy->view($user, $tool))->toBeTrue();
        expect($policy->update($user, $tool))->toBeTrue();
        expect($policy->delete($user, $tool))->toBeTrue();
    });

    it('denies access to a tool of another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $tool = ProjectTool::factory()->create(['project_id' => $otherProject->getKey()]);
        $policy = projectToolPolicyFor($project);
        $user = User::factory()->create();

        expect($policy->view($user, $tool))->toBeFalse();
        expect($policy->update($user, $tool))->toBeFalse();
        expect($policy->delete($user, $tool))->toBeFalse();
    });

    it('denies when no project context is resolved', function (): void {
        $policy = new ProjectToolPolicy(new ProjectContext);
        $user = User::factory()->create();
        $tool = ProjectTool::factory()->create();

        expect($policy->viewAny($user))->toBeFalse();
        expect($policy->view($user, $tool))->toBeFalse();
    });
});
