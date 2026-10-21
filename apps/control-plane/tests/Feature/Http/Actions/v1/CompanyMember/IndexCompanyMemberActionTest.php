<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\User;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Index CompanyMember endpoint', function (): void {
    it('lists sanitized company members for an admin', function (): void {
        $company = $this->createCompany('Members');
        $admin = $this->companyAdmin($company);
        $user = $this->companyUser($company);
        $otherCompany = $this->createCompany('Other');
        $this->companyUser($otherCompany);

        $response = $this->actingAs($admin)->getJson('/api/v1/companies/'.$company->getKey().'/members?per_page=10');

        $response->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('meta.total', 2);

        $members = collect($response->json('data'))->keyBy('user_id');

        expect($members[$admin->getKey()]['role'])->toBe('admin')
            ->and($members[$user->getKey()]['role'])->toBe('user')
            ->and($members[$user->getKey()]['email'])->toBe($user->email)
            ->and($response->getContent())->not->toContain('password')
            ->and($response->getContent())->not->toContain('token');
    });

    it('lets a global super admin list any company members', function (): void {
        $company = $this->createCompany('Global');
        $this->companyUser($company);

        $this->actingAs(User::factory()->superAdmin()->create())
            ->getJson('/api/v1/companies/'.$company->getKey().'/members')
            ->assertOk()
            ->assertJsonCount(1, 'data');
    });

    it('forbids a company user, hides outsiders, and validates pagination', function (): void {
        $company = $this->createCompany('Scoped');
        $member = $this->companyUser($company);
        $outsider = User::factory()->create();

        $this->actingAs($member)
            ->getJson('/api/v1/companies/'.$company->getKey().'/members')
            ->assertForbidden();

        $this->actingAs($outsider)
            ->getJson('/api/v1/companies/'.$company->getKey().'/members')
            ->assertNotFound();

        $this->actingAs($this->companyAdmin($company))
            ->getJson('/api/v1/companies/'.$company->getKey().'/members?per_page=101')
            ->assertStatus(422);
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = User::factory()->unverified()->create();
        $this->addCompanyMember($company, $unverified, CompanyRole::Admin);

        $this->getJson('/api/v1/companies/'.$company->getKey().'/members')->assertUnauthorized();
        $this->actingAs($unverified)
            ->getJson('/api/v1/companies/'.$company->getKey().'/members')
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->getJson('/api/v1/companies/'.$company->getKey().'/members')
            ->assertUnauthorized();
    });
});
