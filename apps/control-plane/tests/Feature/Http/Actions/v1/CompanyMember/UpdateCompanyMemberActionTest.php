<?php

declare(strict_types=1);

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\AuditEvent;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Facades\DB;
use Tests\Support\ConcurrentDatabaseWorker;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Update CompanyMember endpoint', function (): void {
    it('changes a member role with an audit record', function (CompanyRole $newRole): void {
        $company = $this->createCompany('Roles');
        $admin = $this->companyAdmin($company);
        $target = $this->companyUser($company);

        $this->actingAs($admin)
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey(), ['role' => $newRole->value])
            ->assertOk()
            ->assertJsonPath('data.user_id', $target->getKey())
            ->assertJsonPath('data.role', $newRole->value);

        expect($target->fresh()->companyMemberships->first()->role)->toBe($newRole);

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_COMPANY_MEMBER_UPDATED)->sole();

        expect($event->target_id)->toBe($target->fresh()->companyMemberships->first()->getKey())
            ->and($event->metadata['role'])->toBe($newRole->value)
            ->and($event->metadata['previous_role'])->toBe('user')
            ->and($event->metadata['revoked_invitations'])->toBe(0);
    })->with([
        'promote' => [CompanyRole::Admin],
        'keep user' => [CompanyRole::User],
    ]);

    it('keeps explicit project assignments and revokes pending invitations when an admin is demoted', function (): void {
        $company = $this->createCompany('Demotion');
        $actor = $this->companyAdmin($company);
        $target = $this->companyAdmin($company);
        $project = $this->createProject($company);
        $assignment = $this->assignProject($project, $target);
        $invitation = CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => 'invitee@example.com',
            'role' => CompanyRole::User,
            'status' => CompanyInvitationStatus::Pending,
            'invited_by_user_id' => $target->getKey(),
        ]);

        $this->actingAs($actor)
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey(), ['role' => 'user'])
            ->assertOk();

        expect($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Revoked)
            ->and(ProjectMembership::query()->whereKey($assignment->getKey())->exists())->toBeTrue()
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_COMPANY_MEMBER_UPDATED)->sole()->metadata['revoked_invitations'])->toBe(1);
    });

    it('rejects demoting or removing the last admin', function (): void {
        $company = $this->createCompany('Last Admin');
        $admin = $this->companyAdmin($company);
        $membership = CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $admin->getKey())
            ->sole();

        $this->actingAs($admin)
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$admin->getKey(), ['role' => 'user'])
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect($admin->fresh()->companyMemberships->first()->role)->toBe(CompanyRole::Admin);

        $event = AuditEvent::query()
            ->where('action', AuditLogger::ACTION_COMPANY_MEMBER_UPDATED)
            ->where('result', AuditLogger::RESULT_FAILURE)
            ->sole();

        expect($event->actor_type)->toBe('user')
            ->and($event->actor_id)->toBe($admin->getKey())
            ->and($event->company_id)->toBe($company->getKey())
            ->and($event->target_type)->toBe('company_membership')
            ->and($event->target_id)->toBe($membership->getKey())
            ->and($event->metadata)->toBe(['reason' => 'last_admin']);
    });

    it('forbids a company user, hides outsiders and unknown targets, and rejects protected fields', function (): void {
        $company = $this->createCompany('Scoped');
        $admin = $this->companyAdmin($company);
        $member = $this->companyUser($company);
        $target = $this->companyUser($company);
        $outsider = User::factory()->create();

        $this->actingAs($member)
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey(), ['role' => 'admin'])
            ->assertForbidden();

        $this->actingAs($outsider)
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey(), ['role' => 'admin'])
            ->assertNotFound();

        $this->actingAs($admin)
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/usr_01ARZ3NDEKTSV4RRFFQ69G5FAV', ['role' => 'admin'])
            ->assertNotFound();

        $this->actingAs($admin)
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey(), [
                'role' => 'admin',
                'is_super_admin' => true,
            ])
            ->assertStatus(422);

        $this->actingAs($admin)
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey(), ['role' => 'owner'])
            ->assertStatus(422);
    });

    it('lets a global super admin change a company role', function (): void {
        $company = $this->createCompany('Global');
        $target = $this->companyUser($company);

        $this->actingAs(User::factory()->superAdmin()->create())
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey(), ['role' => 'admin'])
            ->assertOk();

        expect($target->fresh()->companyMemberships->first()->role)->toBe(CompanyRole::Admin);
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = User::factory()->unverified()->create();
        $this->addCompanyMember($company, $unverified, CompanyRole::Admin);
        $target = $this->companyUser($company);

        $this->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey(), ['role' => 'admin'])
            ->assertUnauthorized();
        $this->actingAs($unverified)
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey(), ['role' => 'admin'])
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->putJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey(), ['role' => 'admin'])
            ->assertUnauthorized();
    });

    it('serializes concurrent self-demotions so one admin always remains', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany('Concurrent Demotion');
        $first = $this->companyAdmin($company);
        $second = $this->companyAdmin($company);
        $workerIds = [$first->getKey(), $second->getKey()];
        $companyId = $company->getKey();
        $workers = [];

        try {
            $connection->beginTransaction();
            $company->newQuery()->whereKey($companyId)->lockForUpdate()->firstOrFail();

            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'company-member-update',
                'company_id' => $companyId,
                'actor_id' => $first->getKey(),
                'user_id' => $first->getKey(),
                'role' => 'user',
            ]);
            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'company-member-update',
                'company_id' => $companyId,
                'actor_id' => $second->getKey(),
                'user_id' => $second->getKey(),
                'role' => 'user',
            ]);
            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $connection->commit();

            foreach ($workers as $worker) {
                $worker->wait();
            }

            $results = array_map(static fn (ConcurrentDatabaseWorker $worker): ?string => $worker->result(), $workers);
            $conflicts = array_filter($results, static fn (?string $result): bool => $result !== null && str_contains($result, '"status":409'));

            expect(array_map(static fn (ConcurrentDatabaseWorker $worker): ?int => $worker->exitCode(), $workers))
                ->toBe([0, 0])
                ->and($conflicts)->toHaveCount(1)
                ->and($results)->toContain('success')
                ->and(CompanyMembership::query()
                    ->where('company_id', $companyId)
                    ->where('role', CompanyRole::Admin->value)
                    ->count())->toBe(1);
        } finally {
            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            DB::table('audit_events')->where('company_id', $companyId)->delete();
            DB::table('company_memberships')->where('company_id', $companyId)->delete();
            DB::table('companies')->where('id', $companyId)->delete();
            DB::table('users')->whereIn('id', $workerIds)->delete();
            $connection->beginTransaction();
        }
    });
});
