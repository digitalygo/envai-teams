<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\AuditEvent;
use App\Models\Company;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Update Company endpoint', function (): void {
    it('updates the name without changing the audit creator', function (): void {
        $creator = User::factory()->create();
        $company = Company::factory()->create([
            'name' => 'Old Name',
            'created_by_user_id' => $creator->getKey(),
        ]);
        $admin = $this->companyAdmin($company);

        $this->actingAs($admin)
            ->putJson('/api/v1/companies/'.$company->getKey(), ['name' => 'New Name'])
            ->assertOk()
            ->assertJsonPath('data.name', 'New Name')
            ->assertJsonPath('data.created_by_user_id', $creator->getKey());

        expect($company->fresh()->name)->toBe('New Name')
            ->and($company->fresh()->created_by_user_id)->toBe($creator->getKey());

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_COMPANY_UPDATED)->sole();

        expect($event->actor_id)->toBe($admin->getKey())
            ->and($event->target_id)->toBe($company->getKey())
            ->and($event->metadata)->toBeNull();
    });

    it('lets a global super admin update any live company', function (): void {
        $company = $this->createCompany('Before');

        $this->actingAs(User::factory()->superAdmin()->create())
            ->putJson('/api/v1/companies/'.$company->getKey(), ['name' => 'After'])
            ->assertOk()
            ->assertJsonPath('data.name', 'After');
    });

    it('forbids a company member with the user role and hides unknown companies', function (): void {
        $company = $this->createCompany('Scoped');
        $member = $this->companyUser($company);
        $outsider = User::factory()->create();

        $this->actingAs($member)
            ->putJson('/api/v1/companies/'.$company->getKey(), ['name' => 'Denied'])
            ->assertForbidden();

        $this->actingAs($outsider)
            ->putJson('/api/v1/companies/'.$company->getKey(), ['name' => 'Hidden'])
            ->assertNotFound();

        expect($company->fresh()->name)->toBe('Scoped');
    });

    it('validates the name and rejects parent and audit fields', function (array $payload): void {
        $company = $this->createCompany('Immutable');
        $admin = $this->companyAdmin($company);

        $this->actingAs($admin)
            ->putJson('/api/v1/companies/'.$company->getKey(), $payload)
            ->assertStatus(422);
    })->with([
        'missing name' => [['name' => '']],
        'client creator' => [['name' => 'Valid', 'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'client id' => [['name' => 'Valid', 'id' => 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'client super admin' => [['name' => 'Valid', 'is_super_admin' => true]],
    ]);

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $admin = User::factory()->unverified()->create();
        $this->addCompanyMember($company, $admin, CompanyRole::Admin);

        $this->putJson('/api/v1/companies/'.$company->getKey(), ['name' => 'Anon'])->assertUnauthorized();
        $this->actingAs($admin)
            ->putJson('/api/v1/companies/'.$company->getKey(), ['name' => 'Unverified'])
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($admin)
            ->withToken('envai_sk_invalid')
            ->putJson('/api/v1/companies/'.$company->getKey(), ['name' => 'Bearer'])
            ->assertUnauthorized();

        expect($company->fresh()->name)->toBe('Protected');
    });
});
