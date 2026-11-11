<?php

declare(strict_types=1);

use App\Auth\ProjectKeyPrincipal;
use App\Enums\PrincipalKind;
use App\Models\ApiKey;
use App\Models\Project;
use App\Models\User;
use App\Policies\ApiKeyPolicy;
use App\Services\Tenancy\ProjectContext;

function apiKeyPolicyFor(Project $project): ApiKeyPolicy
{
    $context = new ProjectContext;
    $context->initialize(PrincipalKind::User, $project->getKey(), null, 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV');

    return new ApiKeyPolicy($context);
}

describe('ApiKeyPolicy', function (): void {
    it('allows a human with project context to list and create keys', function (): void {
        $project = Project::factory()->create();
        $policy = apiKeyPolicyFor($project);
        $user = User::factory()->create();

        expect($policy->viewAny($user))->toBeTrue();
        expect($policy->create($user))->toBeTrue();
    });

    it('denies a project key any key management power', function (): void {
        $project = Project::factory()->create();
        $policy = apiKeyPolicyFor($project);
        $principal = new ProjectKeyPrincipal($project->getKey(), 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV');
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);

        expect($policy->viewAny($principal))->toBeFalse();
        expect($policy->view($principal, $apiKey))->toBeFalse();
        expect($policy->create($principal))->toBeFalse();
        expect($policy->delete($principal, $apiKey))->toBeFalse();
    });

    it('allows deleting a key of the same project', function (): void {
        $project = Project::factory()->create();
        $apiKey = ApiKey::factory()->create(['project_id' => $project->getKey()]);
        $policy = apiKeyPolicyFor($project);
        $user = User::factory()->create();

        expect($policy->view($user, $apiKey))->toBeTrue();
        expect($policy->delete($user, $apiKey))->toBeTrue();
    });

    it('denies deleting a key of another project', function (): void {
        $project = Project::factory()->create();
        $otherProject = Project::factory()->create();
        $apiKey = ApiKey::factory()->create(['project_id' => $otherProject->getKey()]);
        $policy = apiKeyPolicyFor($project);
        $user = User::factory()->create();

        expect($policy->view($user, $apiKey))->toBeFalse();
        expect($policy->delete($user, $apiKey))->toBeFalse();
    });

    it('denies when no project context is resolved', function (): void {
        $policy = new ApiKeyPolicy(new ProjectContext);
        $user = User::factory()->create();
        $apiKey = ApiKey::factory()->create();

        expect($policy->viewAny($user))->toBeFalse();
        expect($policy->create($user))->toBeFalse();
        expect($policy->delete($user, $apiKey))->toBeFalse();
    });
});
