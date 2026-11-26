<?php

declare(strict_types=1);

use App\Auth\ProjectKeyPrincipal;
use App\Enums\PrincipalKind;
use App\Models\Project;
use App\Models\User;
use App\Services\Tenancy\ProjectContext;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;

it('exposes the documented project context api for a project key', function (): void {
    $project = Project::factory()->create();
    $principal = new ProjectKeyPrincipal($project->getKey(), 'key_01ARZ3NDEKTSV4RRFFQ69G5FAV');
    $context = new ProjectContext;
    $context->initializeForProjectKey($principal);

    expect($context->projectId())->toBe($project->getKey())
        ->and($context->apiKeyId())->toBe('key_01ARZ3NDEKTSV4RRFFQ69G5FAV')
        ->and($context->actorUserId())->toBeNull()
        ->and($context->principalKind())->toBe(PrincipalKind::ProjectKey)
        ->and($context->isProjectKey())->toBeTrue()
        ->and($context->isHuman())->toBeFalse()
        ->and($context->requireApiKeyId())->toBe('key_01ARZ3NDEKTSV4RRFFQ69G5FAV');
});

it('exposes the documented project context api for a human', function (): void {
    $project = Project::factory()->create();
    $user = User::factory()->create();
    $context = new ProjectContext;
    $context->initializeForHuman($user, $project->getKey());

    expect($context->projectId())->toBe($project->getKey())
        ->and($context->apiKeyId())->toBeNull()
        ->and($context->actorUserId())->toBe($user->getKey())
        ->and($context->principalKind())->toBe(PrincipalKind::User)
        ->and($context->isHuman())->toBeTrue();
});

it('refuses paid work for a human context', function (): void {
    $project = Project::factory()->create();
    $context = new ProjectContext;
    $context->initializeForHuman(User::factory()->create(), $project->getKey());

    $context->requireApiKeyId();
})->throws(AccessDeniedHttpException::class);

it('allows the models catalog context without a project', function (): void {
    $context = new ProjectContext;
    $context->initializeForHuman(User::factory()->create(), null);

    expect($context->projectIdOrNull())->toBeNull();
    expect(fn () => $context->projectId())->toThrow(LogicException::class);
});

it('builds an immutable context for queued jobs', function (): void {
    $context = ProjectContext::forJob('prj_01M0SEED000000000000000001', null, 'usr_01M0SEED000000000000000001');

    expect($context->projectId())->toBe('prj_01M0SEED000000000000000001')
        ->and($context->apiKeyId())->toBeNull()
        ->and($context->actorUserId())->toBe('usr_01M0SEED000000000000000001')
        ->and($context->principalKind())->toBe(PrincipalKind::User);
});

it('never resolves a project key principal as a user', function (): void {
    $principal = new ProjectKeyPrincipal('prj_01M0SEED000000000000000001', 'key_01M0SEED000000000000000001');

    expect($principal)->not->toBeInstanceOf(User::class)
        ->and($principal->getAuthIdentifier())->toBe('key_01M0SEED000000000000000001')
        ->and($principal->getAuthIdentifierName())->toBe('api_key_id')
        ->and($principal->getAuthPassword())->toBe('')
        ->and($principal->getAuthPasswordName())->toBe('token_hash')
        ->and($principal->getRememberToken())->toBeNull()
        ->and($principal->getRememberTokenName())->toBeNull();

    $principal->setRememberToken('ignored');

    expect($principal->getRememberToken())->toBeNull();
});
