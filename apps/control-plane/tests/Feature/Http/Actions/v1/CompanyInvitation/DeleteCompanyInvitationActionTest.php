<?php

declare(strict_types=1);

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\AuditEvent;
use App\Models\CompanyInvitation;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Delete CompanyInvitation endpoint', function (): void {
    it('revokes a pending invitation without removing accepted members', function (): void {
        $company = $this->createCompany('Revoke');
        $admin = $this->companyAdmin($company);
        [$pending] = $this->pendingInvitation($company, 'pending@example.com', CompanyRole::User, $admin);
        $accepted = CompanyInvitation::factory()->accepted()->create([
            'company_id' => $company->getKey(),
            'email' => 'accepted@example.com',
            'invited_by_user_id' => $admin->getKey(),
        ]);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$pending->getKey())
            ->assertNoContent();

        expect($pending->fresh()->status)->toBe(CompanyInvitationStatus::Revoked)
            ->and($accepted->fresh()->status)->toBe(CompanyInvitationStatus::Accepted)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_COMPANY_INVITATION_REVOKED)->sole()->target_id)
            ->toBe($pending->getKey());
    });

    it('does not change an accepted, revoked, or expired invitation', function (Closure $state, CompanyInvitationStatus $expected): void {
        $company = $this->createCompany('Inactive');
        $admin = $this->companyAdmin($company);
        [$invitation] = $this->pendingInvitation($company, 'invitee@example.com', CompanyRole::User, $admin);
        $state($invitation);

        $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey())
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect($invitation->fresh()->status)->toBe($expected)
            ->and(AuditEvent::query()
                ->where('action', AuditLogger::ACTION_COMPANY_INVITATION_REVOKED)
                ->where('result', AuditLogger::RESULT_FAILURE)
                ->count())->toBe(1);
    })->with([
        'accepted' => [
            fn (CompanyInvitation $invitation) => $invitation->update(['status' => CompanyInvitationStatus::Accepted, 'accepted_at' => now()]),
            CompanyInvitationStatus::Accepted,
        ],
        'revoked' => [
            fn (CompanyInvitation $invitation) => $invitation->update(['status' => CompanyInvitationStatus::Revoked]),
            CompanyInvitationStatus::Revoked,
        ],
        'expired' => [
            fn (CompanyInvitation $invitation) => $invitation->update([
                'status' => CompanyInvitationStatus::Expired,
                'expires_at' => now()->subMinute(),
            ]),
            CompanyInvitationStatus::Expired,
        ],
    ]);

    it('forbids a company user and hides outsiders and unknown invitations', function (): void {
        $company = $this->createCompany('Scoped');
        $admin = $this->companyAdmin($company);
        $member = $this->companyUser($company);
        $outsider = User::factory()->create();
        [$invitation] = $this->pendingInvitation($company, 'invitee@example.com', CompanyRole::User, $admin);

        $this->actingAs($member)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey())
            ->assertForbidden();

        $this->actingAs($outsider)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey())
            ->assertNotFound();

        $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/invitations/inv_01ARZ3NDEKTSV4RRFFQ69G5FAV')
            ->assertNotFound();
    });

    it('lets a global super admin revoke an invitation', function (): void {
        $company = $this->createCompany('Global');
        $admin = $this->companyAdmin($company);
        [$invitation] = $this->pendingInvitation($company, 'invitee@example.com', CompanyRole::User, $admin);

        $this->actingAs(User::factory()->superAdmin()->create())
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey())
            ->assertNoContent();

        expect($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Revoked);
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = User::factory()->unverified()->create();
        $this->addCompanyMember($company, $unverified, CompanyRole::Admin);
        [$invitation] = $this->pendingInvitation($company, 'invitee@example.com', CompanyRole::User, $unverified);

        $this->deleteJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey())
            ->assertUnauthorized();
        $this->actingAs($unverified)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey())
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey())
            ->assertUnauthorized();
    });
});
