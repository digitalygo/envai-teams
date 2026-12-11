<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\User;
use Illuminate\Support\Facades\Hash;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithHumanSession::class, InteractsWithTenancy::class);

describe('Index Company endpoint', function (): void {
    it('returns only companies with accepted memberships and their viewer role', function (): void {
        $user = User::factory()->create();
        $adminCompany = $this->createCompany('Alpha');
        $memberCompany = $this->createCompany('Beta');
        $foreignCompany = $this->createCompany('Gamma');
        $this->addCompanyMember($adminCompany, $user, CompanyRole::Admin);
        $this->addCompanyMember($memberCompany, $user, CompanyRole::User);
        $this->addCompanyMember($foreignCompany, User::factory()->create(), CompanyRole::Admin);

        $response = $this->actingAs($user)->getJson('/api/v1/companies?per_page=10');

        $response->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('meta.total', 2);

        $companies = collect($response->json('data'))->keyBy('name');

        expect($companies->keys()->all())->toBe(['Alpha', 'Beta'])
            ->and($companies['Alpha']['role'])->toBe('admin')
            ->and($companies['Beta']['role'])->toBe('user')
            ->and($companies->has('Gamma'))->toBeFalse();
    });

    it('returns every live company to a global super admin without membership rows', function (): void {
        $superAdmin = User::factory()->superAdmin()->create();
        $first = $this->createCompany('First');
        $second = $this->createCompany('Second');
        $deleted = $this->createCompany('Deleted');
        $deleted->delete();

        $response = $this->actingAs($superAdmin)->getJson('/api/v1/companies');

        $response->assertOk()
            ->assertJsonCount(2, 'data');

        $ids = collect($response->json('data'))->pluck('id')->all();

        expect($ids)->toBe([$first->getKey(), $second->getKey()]);
    });

    it('paginates the visible companies', function (): void {
        $user = User::factory()->create();

        foreach (['One', 'Two', 'Three'] as $name) {
            $company = $this->createCompany($name);
            $this->addCompanyMember($company, $user, CompanyRole::Admin);
        }

        $this->actingAs($user)->getJson('/api/v1/companies?per_page=2')
            ->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('meta.per_page', 2)
            ->assertJsonPath('meta.total', 3);
    });

    it('requires a verified human cookie session and rejects bearers before the cookie fallback', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $company = $this->createCompany('Session');
        $verified = User::factory()->create(['password' => Hash::make('correct-password')]);
        $this->addCompanyMember($company, $verified, CompanyRole::Admin);

        $this->getJson('/api/v1/companies')->assertUnauthorized();

        $this->bootstrapHumanSession();
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $verified->email,
            'password' => 'correct-password',
        ])->assertOk();

        $this->getWithHumanSession('/api/v1/companies')->assertOk();
        $this->withToken('envai_sk_invalid')->getJson('/api/v1/companies')->assertUnauthorized();
        $this->withoutHeader('Authorization');

        $this->app['auth']->forgetGuards();
        $unverified = User::factory()->unverified()->create(['password' => Hash::make('another-password')]);
        $this->addCompanyMember($company, $unverified, CompanyRole::User);
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $unverified->email,
            'password' => 'another-password',
        ])->assertOk();

        $this->withoutHeader('Accept');
        $this->app['auth']->forgetGuards();
        $response = $this->get('/api/v1/companies', ['Accept' => 'text/html']);
        $response->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
    });

    it('does not expose soft-deleted companies', function (): void {
        $user = User::factory()->create();
        $company = $this->createCompany('Deleted');
        $this->addCompanyMember($company, $user, CompanyRole::Admin);
        $company->delete();

        $this->actingAs($user)->getJson('/api/v1/companies')
            ->assertOk()
            ->assertJsonCount(0, 'data');
    });
});
