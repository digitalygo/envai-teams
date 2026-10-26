<?php

declare(strict_types=1);

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\CompanyInvitation;
use App\Models\User;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Index CompanyInvitation endpoint', function (): void {
    it('lists sanitized invitations for an admin without token hashes', function (): void {
        $company = $this->createCompany('Invites');
        $admin = $this->companyAdmin($company);
        $pending = CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => 'pending@example.com',
            'role' => CompanyRole::Admin,
            'invited_by_user_id' => $admin->getKey(),
        ]);
        $revoked = CompanyInvitation::factory()->revoked()->create([
            'company_id' => $company->getKey(),
            'email' => 'revoked@example.com',
            'invited_by_user_id' => $admin->getKey(),
        ]);
        $foreign = CompanyInvitation::factory()->create([
            'company_id' => $this->createCompany('Foreign')->getKey(),
        ]);

        $response = $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations?per_page=10');

        $response->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('meta.total', 2)
            ->assertJsonMissingPath('data.0.token_hash');

        $ids = collect($response->json('data'))->pluck('id')->all();

        expect($ids)->toBe([$pending->getKey(), $revoked->getKey()])
            ->and($response->getContent())->not->toContain($pending->token_hash)
            ->and($response->getContent())->not->toContain($foreign->email);
    });

    it('lets a global super admin list any company invitations', function (): void {
        $company = $this->createCompany('Global');
        CompanyInvitation::factory()->create(['company_id' => $company->getKey()]);

        $this->actingAs(User::factory()->superAdmin()->create())
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations')
            ->assertOk()
            ->assertJsonCount(1, 'data');
    });

    it('forbids a company user and hides outsiders', function (): void {
        $company = $this->createCompany('Scoped');
        $member = $this->companyUser($company);
        $outsider = User::factory()->create();

        $this->actingAs($member)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations')
            ->assertForbidden();

        $this->actingAs($outsider)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations')
            ->assertNotFound();
    });

    it('paginates invitations', function (): void {
        $company = $this->createCompany('Filters');
        $admin = $this->companyAdmin($company);
        CompanyInvitation::factory()->create(['company_id' => $company->getKey()]);
        CompanyInvitation::factory()->create(['company_id' => $company->getKey()]);
        CompanyInvitation::factory()->revoked()->create(['company_id' => $company->getKey()]);

        $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations?per_page=2')
            ->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('meta.total', 3);

        expect(CompanyInvitation::query()
            ->where('company_id', $company->getKey())
            ->where('status', CompanyInvitationStatus::Pending->value)
            ->count())->toBe(2);
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = User::factory()->unverified()->create();
        $this->addCompanyMember($company, $unverified, CompanyRole::Admin);

        $this->getJson('/api/v1/companies/'.$company->getKey().'/invitations')->assertUnauthorized();
        $this->actingAs($unverified)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations')
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations')
            ->assertUnauthorized();
    });
});
