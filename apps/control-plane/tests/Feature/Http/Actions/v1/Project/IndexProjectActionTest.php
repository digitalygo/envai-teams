<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\User;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Index Project endpoint', function (): void {
    it('returns all company projects to an admin and only assigned projects to a user', function (): void {
        $company = $this->createCompany('Projects');
        $admin = $this->companyAdmin($company);
        $user = $this->companyUser($company);
        $shared = $this->createProject($company, 'Shared');
        $unassigned = $this->createProject($company, 'Unassigned');
        $deleted = $this->createProject($company, 'Deleted');
        $this->assignProject($shared, $user);
        $this->assignProject($deleted, $user);
        $deleted->delete();
        $foreignCompany = $this->createCompany('Foreign');
        $foreign = $this->createProject($foreignCompany, 'Foreign Project');

        $adminResponse = $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/projects?per_page=10');

        $adminResponse->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('meta.total', 2);

        $adminIds = collect($adminResponse->json('data'))->pluck('id')->all();
        expect($adminIds)->toBe([$shared->getKey(), $unassigned->getKey()]);

        $userResponse = $this->actingAs($user)
            ->getJson('/api/v1/companies/'.$company->getKey().'/projects?per_page=10');

        $userResponse->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $shared->getKey());

        expect($userResponse->json('data'))->not->toContain($foreign->getKey());
    });

    it('returns every company project to a global super admin', function (): void {
        $company = $this->createCompany('Global');
        $this->createProject($company, 'First');
        $this->createProject($company, 'Second');

        $this->actingAs(User::factory()->superAdmin()->create())
            ->getJson('/api/v1/companies/'.$company->getKey().'/projects')
            ->assertOk()
            ->assertJsonCount(2, 'data');
    });

    it('hides the company from outsiders and rejects users without membership', function (): void {
        $company = $this->createCompany('Private');
        $this->createProject($company, 'Project');

        $this->actingAs(User::factory()->create())
            ->getJson('/api/v1/companies/'.$company->getKey().'/projects')
            ->assertNotFound();
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = User::factory()->unverified()->create();
        $this->addCompanyMember($company, $unverified, CompanyRole::Admin);

        $this->getJson('/api/v1/companies/'.$company->getKey().'/projects')->assertUnauthorized();
        $this->actingAs($unverified)
            ->getJson('/api/v1/companies/'.$company->getKey().'/projects')
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->getJson('/api/v1/companies/'.$company->getKey().'/projects')
            ->assertUnauthorized();
    });
});
