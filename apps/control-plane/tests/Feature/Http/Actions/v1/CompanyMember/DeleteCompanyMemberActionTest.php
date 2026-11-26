<?php

declare(strict_types=1);

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Http\Requests\v1\CompanyMember\DeleteCompanyMemberRequest;
use App\Models\ApiKey;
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

describe('Delete CompanyMember endpoint', function (): void {
    it('denies request authorization without a user', function (): void {
        expect((new DeleteCompanyMemberRequest)->authorize())->toBeFalse();
    });

    it('removes the membership, assignments, and pending invitations without deleting the account or keys', function (): void {
        $company = $this->createCompany('Removal');
        $actor = $this->companyAdmin($company);
        $target = $this->companyUser($company);
        $membership = CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $target->getKey())
            ->sole();
        $project = $this->createProject($company);
        $assignment = $this->assignProject($project, $target);
        $apiKey = ApiKey::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $target->getKey(),
        ]);
        $sentInvitation = CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => 'recipient@example.com',
            'status' => CompanyInvitationStatus::Pending,
            'invited_by_user_id' => $target->getKey(),
        ]);
        $receivedInvitation = CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => $target->email,
            'status' => CompanyInvitationStatus::Pending,
            'invited_by_user_id' => $actor->getKey(),
        ]);
        $acceptedInvitation = CompanyInvitation::factory()->accepted()->create([
            'company_id' => $company->getKey(),
            'email' => 'accepted@example.com',
        ]);

        $this->actingAs($actor)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey())
            ->assertNoContent();

        expect(CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $target->getKey())
            ->exists())->toBeFalse()
            ->and(ProjectMembership::query()->whereKey($assignment->getKey())->exists())->toBeFalse()
            ->and($sentInvitation->fresh()->status)->toBe(CompanyInvitationStatus::Revoked)
            ->and($receivedInvitation->fresh()->status)->toBe(CompanyInvitationStatus::Revoked)
            ->and($acceptedInvitation->fresh()->status)->toBe(CompanyInvitationStatus::Accepted)
            ->and(User::query()->whereKey($target->getKey())->exists())->toBeTrue()
            ->and(ApiKey::query()->whereKey($apiKey->getKey())->exists())->toBeTrue();

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_COMPANY_MEMBER_REMOVED)->sole();

        expect($event->target_id)->toBe($membership->getKey())
            ->and($event->metadata['removed_assignments'])->toBe(1)
            ->and($event->metadata['revoked_invitations'])->toBe(2);
    });

    it('rejects removing the last admin', function (): void {
        $company = $this->createCompany('Last Admin');
        $admin = $this->companyAdmin($company);
        $membership = CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $admin->getKey())
            ->sole();

        $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/members/'.$admin->getKey())
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect(CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $admin->getKey())
            ->exists())->toBeTrue();

        $event = AuditEvent::query()
            ->where('action', AuditLogger::ACTION_COMPANY_MEMBER_REMOVED)
            ->where('result', AuditLogger::RESULT_FAILURE)
            ->sole();

        expect($event->actor_type)->toBe('user')
            ->and($event->actor_id)->toBe($admin->getKey())
            ->and($event->company_id)->toBe($company->getKey())
            ->and($event->target_type)->toBe('company_membership')
            ->and($event->target_id)->toBe($membership->getKey())
            ->and($event->metadata)->toBe(['reason' => 'last_admin']);
    });

    it('forbids a company user and hides outsiders and unknown targets', function (): void {
        $company = $this->createCompany('Scoped');
        $admin = $this->companyAdmin($company);
        $member = $this->companyUser($company);
        $target = $this->companyUser($company);
        $outsider = User::factory()->create();

        $this->actingAs($member)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey())
            ->assertForbidden();

        $this->actingAs($outsider)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey())
            ->assertNotFound();

        $this->actingAs($admin)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/members/usr_01ARZ3NDEKTSV4RRFFQ69G5FAV')
            ->assertNotFound();
    });

    it('lets a global super admin remove a company member', function (): void {
        $company = $this->createCompany('Global');
        $target = $this->companyUser($company);

        $this->actingAs(User::factory()->superAdmin()->create())
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey())
            ->assertNoContent();

        expect(CompanyMembership::query()->where('user_id', $target->getKey())->exists())->toBeFalse();
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $company = $this->createCompany('Protected');
        $unverified = User::factory()->unverified()->create();
        $this->addCompanyMember($company, $unverified, CompanyRole::Admin);
        $target = $this->companyUser($company);

        $this->deleteJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey())
            ->assertUnauthorized();
        $this->actingAs($unverified)
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey())
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->deleteJson('/api/v1/companies/'.$company->getKey().'/members/'.$target->getKey())
            ->assertUnauthorized();
    });

    it('serializes concurrent self-removals so one admin always remains', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany('Concurrent Removal');
        $first = $this->companyAdmin($company);
        $second = $this->companyAdmin($company);
        $workerIds = [$first->getKey(), $second->getKey()];
        $companyId = $company->getKey();
        $workers = [];

        try {
            $connection->beginTransaction();
            $company->newQuery()->whereKey($companyId)->lockForUpdate()->firstOrFail();

            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'company-member-delete',
                'company_id' => $companyId,
                'actor_id' => $first->getKey(),
                'user_id' => $first->getKey(),
            ]);
            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'company-member-delete',
                'company_id' => $companyId,
                'actor_id' => $second->getKey(),
                'user_id' => $second->getKey(),
            ]);
            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $connection->commit();

            foreach ($workers as $worker) {
                $worker->wait();
            }

            $results = array_map(static fn (ConcurrentDatabaseWorker $worker): ?string => $worker->result(), $workers);

            expect(array_map(static fn (ConcurrentDatabaseWorker $worker): ?int => $worker->exitCode(), $workers))
                ->toBe([0, 0])
                ->and($results)->toContain('success')
                ->and(array_filter($results, static fn (?string $result): bool => $result !== null && str_contains($result, '"status":409')))
                ->toHaveCount(1)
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
