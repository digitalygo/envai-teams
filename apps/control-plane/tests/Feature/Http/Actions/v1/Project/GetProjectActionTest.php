<?php

declare(strict_types=1);

use App\Models\User;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Get Project endpoint', function (): void {
    it('returns an assigned project to a company user and any project to an admin', function (): void {
        $company = $this->createCompany('Visible');
        $admin = $this->companyAdmin($company);
        $user = $this->companyUser($company);
        $assigned = $this->createProject($company, 'Assigned', 'Description');
        $unassigned = $this->createProject($company, 'Unassigned');
        $this->assignProject($assigned, $user);

        $this->actingAs($user)
            ->getJson('/api/v1/projects/'.$assigned->getKey())
            ->assertOk()
            ->assertJsonPath('data.id', $assigned->getKey())
            ->assertJsonPath('data.name', 'Assigned')
            ->assertJsonPath('data.description', 'Description')
            ->assertJsonPath('data.company_id', $company->getKey())
            ->assertJsonMissingPath('data.api_keys');

        $this->actingAs($admin)
            ->getJson('/api/v1/projects/'.$unassigned->getKey())
            ->assertOk();
    });

    it('hides unassigned, foreign, and deleted projects behind 404', function (): void {
        $company = $this->createCompany('Scoped');
        $user = $this->companyUser($company);
        $unassigned = $this->createProject($company, 'Unassigned');
        $foreignCompany = $this->createCompany('Foreign');
        $foreign = $this->createProject($foreignCompany, 'Foreign');
        $deleted = $this->createProject($company, 'Deleted');
        $this->assignProject($deleted, $user);
        $deleted->delete();

        $this->actingAs($user)->getJson('/api/v1/projects/'.$unassigned->getKey())->assertNotFound();
        $this->actingAs($user)->getJson('/api/v1/projects/'.$foreign->getKey())->assertNotFound();
        $this->actingAs($user)->getJson('/api/v1/projects/'.$deleted->getKey())->assertNotFound();
    });

    it('returns any project to a global super admin', function (): void {
        $project = $this->createProject($this->createCompany('Global'));

        $this->actingAs(User::factory()->superAdmin()->create())
            ->getJson('/api/v1/projects/'.$project->getKey())
            ->assertOk();
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = $this->companyUser($company);
        $unverified->forceFill(['email_verified_at' => null])->save();
        $project = $this->createProject($company);
        $this->assignProject($project, $unverified);

        $this->getJson('/api/v1/projects/'.$project->getKey())->assertUnauthorized();
        $this->actingAs($unverified)
            ->getJson('/api/v1/projects/'.$project->getKey())
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->getJson('/api/v1/projects/'.$project->getKey())
            ->assertUnauthorized();
    });
});
