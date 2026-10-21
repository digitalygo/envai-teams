<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\User;
use App\Services\Tenancy\TenancyAccess;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Get Company endpoint', function (): void {
    it('maps a missing locked company to 404', function (): void {
        expect(fn () => app(TenancyAccess::class)->lockedCompany('cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV'))
            ->toThrow(NotFoundHttpException::class);
    });

    it('returns a company to a member with the viewer role and no secrets', function (CompanyRole $role): void {
        $company = $this->createCompany('Visible');
        $user = User::factory()->create();
        $this->addCompanyMember($company, $user, $role);

        $response = $this->actingAs($user)->getJson('/api/v1/companies/'.$company->getKey());

        $response->assertOk()
            ->assertJsonPath('data.id', $company->getKey())
            ->assertJsonPath('data.name', 'Visible')
            ->assertJsonPath('data.role', $role->value)
            ->assertJsonMissingPath('data.password')
            ->assertJsonMissingPath('data.members');
    })->with([
        'user' => [CompanyRole::User],
        'admin' => [CompanyRole::Admin],
    ]);

    it('returns every company to a global super admin', function (): void {
        $company = $this->createCompany('Global');

        $this->actingAs(User::factory()->superAdmin()->create())
            ->getJson('/api/v1/companies/'.$company->getKey())
            ->assertOk()
            ->assertJsonPath('data.id', $company->getKey());
    });

    it('returns 404 for an outsider or a deleted company', function (): void {
        $company = $this->createCompany('Private');
        $outsider = User::factory()->create();
        $connected = User::factory()->create();
        $this->addCompanyMember($company, $connected, CompanyRole::Admin);

        $this->actingAs($outsider)
            ->getJson('/api/v1/companies/'.$company->getKey())
            ->assertNotFound();

        $company->delete();

        $this->actingAs($connected)
            ->getJson('/api/v1/companies/'.$company->getKey())
            ->assertNotFound();
    });

    it('requires authentication and a verified email and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = User::factory()->unverified()->create();
        $this->addCompanyMember($company, $unverified, CompanyRole::User);

        $this->getJson('/api/v1/companies/'.$company->getKey())->assertUnauthorized();
        $this->actingAs($unverified)
            ->getJson('/api/v1/companies/'.$company->getKey())
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->getJson('/api/v1/companies/'.$company->getKey())
            ->assertUnauthorized();
    });
});
