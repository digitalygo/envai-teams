<?php

declare(strict_types=1);

use App\Models\User;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Index ProjectMember endpoint', function (): void {
    it('lists explicit project assignments for a company admin', function (): void {
        $company = $this->createCompany('Members');
        $admin = $this->companyAdmin($company);
        $first = $this->companyUser($company);
        $second = $this->companyUser($company);
        $project = $this->createProject($company, 'Shared');
        $this->assignProject($project, $first);
        $this->assignProject($project, $second);
        $otherProject = $this->createProject($company, 'Other');
        $this->assignProject($otherProject, $first);

        $response = $this->actingAs($admin)
            ->getJson('/api/v1/projects/'.$project->getKey().'/members?per_page=10');

        $response->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('meta.total', 2);

        $members = collect($response->json('data'))->keyBy('user_id');

        expect($members[$first->getKey()]['email'])->toBe($first->email)
            ->and($members[$second->getKey()]['project_id'])->toBe($project->getKey())
            ->and($response->getContent())->not->toContain('password');
    });

    it('lets a global super admin list project members', function (): void {
        $company = $this->createCompany('Global');
        $user = $this->companyUser($company);
        $project = $this->createProject($company);
        $this->assignProject($project, $user);

        $this->actingAs(User::factory()->superAdmin()->create())
            ->getJson('/api/v1/projects/'.$project->getKey().'/members')
            ->assertOk()
            ->assertJsonCount(1, 'data');
    });

    it('forbids a company user in an assigned project and hides unassigned or foreign projects', function (): void {
        $company = $this->createCompany('Scoped');
        $user = $this->companyUser($company);
        $assigned = $this->createProject($company, 'Assigned');
        $unassigned = $this->createProject($company, 'Unassigned');
        $this->assignProject($assigned, $user);
        $foreign = $this->createProject($this->createCompany('Foreign'));

        $this->actingAs($user)
            ->getJson('/api/v1/projects/'.$assigned->getKey().'/members')
            ->assertForbidden();

        $this->actingAs($user)
            ->getJson('/api/v1/projects/'.$unassigned->getKey().'/members')
            ->assertNotFound();

        $this->actingAs($user)
            ->getJson('/api/v1/projects/'.$foreign->getKey().'/members')
            ->assertNotFound();
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = $this->companyAdmin($company);
        $unverified->forceFill(['email_verified_at' => null])->save();
        $project = $this->createProject($company);

        $this->getJson('/api/v1/projects/'.$project->getKey().'/members')->assertUnauthorized();
        $this->actingAs($unverified)
            ->getJson('/api/v1/projects/'.$project->getKey().'/members')
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->getJson('/api/v1/projects/'.$project->getKey().'/members')
            ->assertUnauthorized();
    });
});
