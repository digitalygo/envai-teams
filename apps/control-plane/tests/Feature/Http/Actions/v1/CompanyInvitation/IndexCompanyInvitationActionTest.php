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

    it('includes accepted invitations by default and when exclusion is disabled', function (string $query): void {
        $company = $this->createCompany('Include');
        $admin = $this->companyAdmin($company);
        $accepted = CompanyInvitation::factory()->accepted()->create([
            'company_id' => $company->getKey(),
            'email' => 'accepted@example.com',
            'invited_by_user_id' => $admin->getKey(),
            'created_at' => now()->subMinutes(4),
        ]);
        $pending = CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => 'pending@example.com',
            'invited_by_user_id' => $admin->getKey(),
            'created_at' => now()->subMinutes(3),
        ]);
        $revoked = CompanyInvitation::factory()->revoked()->create([
            'company_id' => $company->getKey(),
            'email' => 'revoked@example.com',
            'invited_by_user_id' => $admin->getKey(),
            'created_at' => now()->subMinutes(2),
        ]);
        $expired = CompanyInvitation::factory()->expired()->create([
            'company_id' => $company->getKey(),
            'email' => 'expired@example.com',
            'invited_by_user_id' => $admin->getKey(),
            'created_at' => now()->subMinute(),
        ]);
        $foreign = CompanyInvitation::factory()->accepted()->create([
            'company_id' => $this->createCompany('Foreign')->getKey(),
        ]);

        $response = $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations?per_page=10'.$query);

        $response->assertOk()
            ->assertJsonCount(4, 'data')
            ->assertJsonPath('meta.total', 4)
            ->assertJsonMissingPath('data.0.token_hash');

        expect(collect($response->json('data'))->pluck('id')->all())
            ->toBe([$accepted->getKey(), $pending->getKey(), $revoked->getKey(), $expired->getKey()])
            ->and($response->getContent())->not->toContain($accepted->token_hash)
            ->and($response->getContent())->not->toContain($foreign->email);
    })->with([
        'omitted' => [''],
        'zero' => ['&exclude_accepted=0'],
    ]);

    it('excludes accepted invitations across pages before pagination', function (): void {
        $company = $this->createCompany('Exclude');
        $admin = $this->companyAdmin($company);
        $acceptedEarly = CompanyInvitation::factory()->accepted()->create([
            'company_id' => $company->getKey(),
            'email' => 'accepted-early@example.com',
            'invited_by_user_id' => $admin->getKey(),
            'created_at' => now()->subMinutes(7),
        ]);
        $acceptedFirstPage = CompanyInvitation::factory()->accepted()->create([
            'company_id' => $company->getKey(),
            'email' => 'accepted-first-page@example.com',
            'invited_by_user_id' => $admin->getKey(),
            'created_at' => now()->subMinutes(5),
        ]);
        $first = CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => 'first@example.com',
            'invited_by_user_id' => $admin->getKey(),
            'created_at' => now()->subMinutes(4),
        ]);
        $acceptedSecondPage = CompanyInvitation::factory()->accepted()->create([
            'company_id' => $company->getKey(),
            'email' => 'accepted-second-page@example.com',
            'invited_by_user_id' => $admin->getKey(),
            'created_at' => now()->subMinutes(3),
        ]);
        $second = CompanyInvitation::factory()->revoked()->create([
            'company_id' => $company->getKey(),
            'email' => 'second@example.com',
            'invited_by_user_id' => $admin->getKey(),
            'created_at' => now()->subMinutes(2),
        ]);
        $third = CompanyInvitation::factory()->expired()->create([
            'company_id' => $company->getKey(),
            'email' => 'third@example.com',
            'invited_by_user_id' => $admin->getKey(),
            'created_at' => now()->subMinute(),
        ]);
        $foreign = CompanyInvitation::factory()->create([
            'company_id' => $this->createCompany('Other')->getKey(),
            'created_at' => now()->subMinutes(6),
        ]);

        $acceptedIds = [$acceptedEarly->getKey(), $acceptedFirstPage->getKey(), $acceptedSecondPage->getKey()];
        $base = '/api/v1/companies/'.$company->getKey().'/invitations?exclude_accepted=1&per_page=2';
        $firstPage = $this->actingAs($admin)->getJson($base);

        $firstPage->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('data.0.status', 'pending')
            ->assertJsonPath('data.1.status', 'revoked')
            ->assertJsonPath('meta.total', 3)
            ->assertJsonPath('meta.last_page', 2)
            ->assertJsonPath('meta.current_page', 1);

        expect(collect($firstPage->json('data'))->pluck('id')->all())
            ->toBe([$first->getKey(), $second->getKey()])
            ->and(array_intersect($acceptedIds, collect($firstPage->json('data'))->pluck('id')->all()))->toBeEmpty()
            ->and($firstPage->getContent())->not->toContain($foreign->getKey());

        $secondPage = $this->actingAs($admin)->getJson($base.'&page=2');

        $secondPage->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.status', 'expired')
            ->assertJsonPath('meta.total', 3)
            ->assertJsonPath('meta.current_page', 2);

        expect(collect($secondPage->json('data'))->pluck('id')->all())
            ->toBe([$third->getKey()])
            ->and(array_intersect($acceptedIds, collect($secondPage->json('data'))->pluck('id')->all()))->toBeEmpty();
    });

    it('returns no invitations when the company only has accepted invitations and exclusion is enabled', function (): void {
        $company = $this->createCompany('Only accepted');
        $admin = $this->companyAdmin($company);
        CompanyInvitation::factory()->accepted()->create([
            'company_id' => $company->getKey(),
            'email' => 'accepted@example.com',
            'invited_by_user_id' => $admin->getKey(),
        ]);

        $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations?exclude_accepted=1')
            ->assertOk()
            ->assertJsonCount(0, 'data')
            ->assertJsonPath('meta.total', 0);
    });

    it('rejects an invalid exclude_accepted value', function (string $value): void {
        $company = $this->createCompany('Invalid filter');
        $admin = $this->companyAdmin($company);

        $this->actingAs($admin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations?'.http_build_query(['exclude_accepted' => $value]))
            ->assertUnprocessable()
            ->assertJsonValidationErrors('exclude_accepted', 'error.details');
    })->with([
        'two' => ['2'],
        'word' => ['yes'],
        'boolean' => ['true'],
        'empty' => [''],
    ]);

    it('lets a global super admin list any company invitations', function (): void {
        $company = $this->createCompany('Global');
        CompanyInvitation::factory()->create(['company_id' => $company->getKey()]);

        $this->actingAs(User::factory()->superAdmin()->create())
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations')
            ->assertOk()
            ->assertJsonCount(1, 'data');
    });

    it('forbids a company user and hides outsiders and foreign admins', function (): void {
        $company = $this->createCompany('Scoped');
        $member = $this->companyUser($company);
        $outsider = User::factory()->create();
        $foreignAdmin = $this->companyAdmin($this->createCompany('Foreign'));

        $this->actingAs($member)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations?exclude_accepted=1')
            ->assertForbidden();

        $this->actingAs($outsider)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations?exclude_accepted=1')
            ->assertNotFound();

        $this->actingAs($foreignAdmin)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations?exclude_accepted=1')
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

        $this->getJson('/api/v1/companies/'.$company->getKey().'/invitations?exclude_accepted=1')->assertUnauthorized();
        $this->actingAs($unverified)
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations?exclude_accepted=1')
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->getJson('/api/v1/companies/'.$company->getKey().'/invitations?exclude_accepted=1')
            ->assertUnauthorized();
    });
});
