<?php

declare(strict_types=1);

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\AuditEvent;
use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Hash;
use Tests\Support\ConcurrentDatabaseWorker;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithHumanSession::class, InteractsWithTenancy::class);

describe('Accept Invitation endpoint', function (): void {
    it('accepts with an existing verified cookie session using the stored role and no extra company', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $company = $this->createCompany('Inviting');
        $inviter = $this->companyAdmin($company);
        $user = User::factory()->create(['password' => Hash::make('existing-password')]);
        $passwordHash = $user->password;
        [$invitation, $token] = $this->pendingInvitation($company, $user->email, CompanyRole::Admin, $inviter);
        $companyCount = Company::query()->count();

        $this->bootstrapHumanSession();
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'existing-password',
        ])->assertOk();

        $this->postWithHumanCsrf('/api/v1/invitations/accept', ['token' => $token])
            ->assertOk()
            ->assertJsonPath('data.id', $user->getKey());

        $membership = CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $user->getKey())
            ->sole();

        expect($membership->role)->toBe(CompanyRole::Admin)
            ->and($membership->company_id)->toBe($company->getKey())
            ->and(Company::query()->count())->toBe($companyCount)
            ->and($user->fresh()->password)->toBe($passwordHash)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Accepted)
            ->and($invitation->fresh()->accepted_user_id)->toBe($user->getKey())
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_ACCEPTED)->sole()->metadata)
            ->toBe(['role' => 'admin', 'email_verified' => true]);
    });

    it('verifies an unverified existing account when the emailed token matches its email', function (): void {
        $this->useDatabaseSessionsWithCsrf();
        $company = $this->createCompany('Verify');
        $inviter = $this->companyAdmin($company);
        $user = User::factory()->unverified()->create(['password' => Hash::make('unverified-password')]);
        [$invitation, $token] = $this->pendingInvitation($company, $user->email, CompanyRole::User, $inviter);

        $this->bootstrapHumanSession();
        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => $user->email,
            'password' => 'unverified-password',
        ])->assertOk();

        $this->postWithHumanCsrf('/api/v1/invitations/accept', ['token' => $token])
            ->assertOk();

        expect($user->fresh()->email_verified_at)->not->toBeNull()
            ->and(CompanyMembership::query()
                ->where('company_id', $company->getKey())
                ->where('user_id', $user->getKey())
                ->exists())->toBeTrue()
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Accepted);
    });

    it('rejects a token that belongs to another email without creating a membership', function (): void {
        $company = $this->createCompany('Mismatch');
        $inviter = $this->companyAdmin($company);
        $user = User::factory()->create();
        [$invitation, $token] = $this->pendingInvitation($company, 'someone-else@example.com', CompanyRole::User, $inviter);

        $this->actingAs($user)
            ->postJson('/api/v1/invitations/accept', ['token' => $token])
            ->assertStatus(422)
            ->assertJsonPath('error.details.token.0', 'The invitation is invalid or has expired.');

        expect(CompanyMembership::query()->where('user_id', $user->getKey())->exists())->toBeFalse()
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()
                ->where('action', AuditLogger::ACTION_INVITATION_ACCEPTED)
                ->where('result', AuditLogger::RESULT_FAILURE)
                ->sole()->metadata)->toBe(['reason' => 'email_mismatch']);
    });

    it('rejects expired, revoked, accepted, unauthorized inviter, and deleted company invitations', function (Closure $state): void {
        $company = $this->createCompany('Inactive');
        $inviter = $this->companyAdmin($company);
        $user = User::factory()->create(['email' => 'invitee@example.com']);
        [$invitation, $token] = $this->pendingInvitation($company, $user->email, CompanyRole::User, $inviter);
        $state($invitation, $company, $inviter);

        $this->actingAs($user)
            ->postJson('/api/v1/invitations/accept', ['token' => $token])
            ->assertStatus(422)
            ->assertJsonPath('error.details.token.0', 'The invitation is invalid or has expired.');

        expect(CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $user->getKey())
            ->exists())->toBeFalse();
    })->with([
        'expired' => [fn (CompanyInvitation $invitation) => $invitation->update(['expires_at' => now()->subMinute()])],
        'revoked' => [fn (CompanyInvitation $invitation) => $invitation->update(['status' => CompanyInvitationStatus::Revoked])],
        'accepted' => [fn (CompanyInvitation $invitation) => $invitation->update(['status' => CompanyInvitationStatus::Accepted, 'accepted_at' => now()])],
        'inviter demoted' => [function (CompanyInvitation $invitation, Company $company, User $inviter): void {
            CompanyMembership::query()
                ->where('company_id', $company->getKey())
                ->where('user_id', $inviter->getKey())
                ->update(['role' => CompanyRole::User->value]);
        }],
        'company deleted' => [fn (CompanyInvitation $invitation, Company $company) => $company->delete()],
    ]);

    it('rejects an invitation at its frozen expiry boundary', function (): void {
        $deadline = now()->startOfSecond();
        $this->travelTo($deadline);
        $company = $this->createCompany('Boundary');
        $inviter = $this->companyAdmin($company);
        $user = User::factory()->create();
        [$invitation, $token] = $this->pendingInvitation($company, $user->email, CompanyRole::User, $inviter);
        $invitation->update(['expires_at' => $deadline]);

        $this->actingAs($user)
            ->postJson('/api/v1/invitations/accept', ['token' => $token])
            ->assertStatus(422)
            ->assertJsonPath('error.details.token.0', 'The invitation is invalid or has expired.');

        expect(CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $user->getKey())
            ->exists())->toBeFalse()
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending);
    });

    it('rejects a rotated token after acceptance waits for the company lock and accepts the current token', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany('Rotated acceptance');
        $inviter = $this->companyAdmin($company);
        $invitee = User::factory()->create(['email' => 'rotated-acceptance@example.com']);
        [$invitation, $oldToken] = $this->pendingInvitation($company, $invitee->email, CompanyRole::User, $inviter);
        $newToken = bin2hex(random_bytes(32));
        $companyId = $company->getKey();
        $userIds = [$inviter->getKey(), $invitee->getKey()];
        $invitationId = $invitation->getKey();
        $workers = [];

        try {
            $connection->beginTransaction();
            Company::query()->whereKey($companyId)->lockForUpdate()->firstOrFail();
            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'accept-invitation',
                'user_id' => $invitee->getKey(),
                'token' => $oldToken,
            ]);
            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $invitation->forceFill([
                'token_hash' => hash('sha256', $newToken),
                'expires_at' => now()->addDays(7),
            ])->save();
            $connection->commit();
            $workers[0]->wait();

            expect($workers[0]->exitCode())->toBe(0)
                ->and($workers[0]->result())->toBe('invalid-invitation')
                ->and(CompanyMembership::query()
                    ->where('company_id', $companyId)
                    ->where('user_id', $invitee->getKey())
                    ->exists())->toBeFalse()
                ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending);

            $this->actingAs($invitee)
                ->postJson('/api/v1/invitations/accept', ['token' => $newToken])
                ->assertOk();

            expect(CompanyMembership::query()
                ->where('company_id', $companyId)
                ->where('user_id', $invitee->getKey())
                ->exists())->toBeTrue()
                ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Accepted);
        } finally {
            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            DB::table('audit_events')->where('company_id', $companyId)->delete();
            DB::table('company_invitations')->where('id', $invitationId)->delete();
            DB::table('company_memberships')->where('company_id', $companyId)->delete();
            DB::table('companies')->where('id', $companyId)->delete();
            DB::table('users')->whereIn('id', $userIds)->delete();
            $connection->beginTransaction();
        }
    });

    it('rejects an already-member acceptance without overwriting the role', function (): void {
        $company = $this->createCompany('Existing');
        $inviter = $this->companyAdmin($company);
        $user = $this->companyUser($company);
        [$invitation, $token] = $this->pendingInvitation($company, $user->email, CompanyRole::Admin, $inviter);

        $this->actingAs($user)
            ->postJson('/api/v1/invitations/accept', ['token' => $token])
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect($user->fresh()->companyMemberships()->first()->role)->toBe(CompanyRole::User)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending);
    });

    it('requires a human cookie session, rejects bearers, and rejects invalid payloads', function (): void {
        $company = $this->createCompany('Protected');
        $inviter = $this->companyAdmin($company);
        $user = User::factory()->create();
        [, $token] = $this->pendingInvitation($company, $user->email, CompanyRole::User, $inviter);

        $this->postJson('/api/v1/invitations/accept', ['token' => $token])->assertUnauthorized();
        $this->actingAs($user)
            ->withToken('envai_sk_invalid')
            ->postJson('/api/v1/invitations/accept', ['token' => $token])
            ->assertUnauthorized();
        $this->withoutHeader('Authorization');
        $this->actingAs($user)
            ->postJson('/api/v1/invitations/accept', ['token' => ''])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
        $this->actingAs($user)
            ->postJson('/api/v1/invitations/accept', ['token' => $token, 'role' => 'admin'])
            ->assertStatus(422);
    });

    it('rate limits acceptance attempts per person', function (): void {
        $company = $this->createCompany('Rate');
        $this->companyAdmin($company);
        $user = User::factory()->create();

        for ($attempt = 0; $attempt < 10; $attempt++) {
            $this->actingAs($user)
                ->postJson('/api/v1/invitations/accept', ['token' => 'invalid-token'])
                ->assertStatus(422);
        }

        $this->actingAs($user)
            ->postJson('/api/v1/invitations/accept', ['token' => 'invalid-token'])
            ->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');
    });

    it('consumes an invitation once under two concurrent acceptances', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany('Concurrent Accept');
        $inviter = $this->companyAdmin($company);
        $invitee = User::factory()->create(['email' => 'concurrent-accept@example.com']);
        [$invitation, $token] = $this->pendingInvitation($company, $invitee->email, CompanyRole::User, $inviter);
        $companyId = $company->getKey();
        $userIds = [$inviter->getKey(), $invitee->getKey()];
        $invitationId = $invitation->getKey();
        $workers = [];

        try {
            $connection->beginTransaction();
            Company::query()->whereKey($companyId)->lockForUpdate()->firstOrFail();

            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'accept-invitation',
                'user_id' => $invitee->getKey(),
                'token' => $token,
            ]);
            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'accept-invitation',
                'user_id' => $invitee->getKey(),
                'token' => $token,
            ]);
            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $connection->commit();

            foreach ($workers as $worker) {
                $worker->wait();
            }

            $results = array_map(static fn (ConcurrentDatabaseWorker $worker): ?string => $worker->result(), $workers);
            sort($results);

            expect(array_map(static fn (ConcurrentDatabaseWorker $worker): ?int => $worker->exitCode(), $workers))
                ->toBe([0, 0])
                ->and($results)->toBe(['invalid-invitation', 'success'])
                ->and(CompanyMembership::query()
                    ->where('company_id', $companyId)
                    ->where('user_id', $invitee->getKey())
                    ->count())->toBe(1)
                ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Accepted);
        } finally {
            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            DB::table('audit_events')->where('company_id', $companyId)->delete();
            DB::table('company_invitations')->where('id', $invitationId)->delete();
            DB::table('company_memberships')->where('company_id', $companyId)->delete();
            DB::table('companies')->where('id', $companyId)->delete();
            DB::table('users')->whereIn('id', $userIds)->delete();
            $connection->beginTransaction();
        }
    });

    it('has a deterministic safe outcome when acceptance races inviter demotion', function (): void {
        $connection = DB::connection();
        $connection->commit();
        $company = $this->createCompany('Race');
        $inviter = $this->companyAdmin($company);
        $otherAdmin = $this->companyAdmin($company);
        $invitee = User::factory()->create(['email' => 'race-invitee@example.com']);
        [$invitation, $token] = $this->pendingInvitation($company, $invitee->email, CompanyRole::User, $inviter);
        $companyId = $company->getKey();
        $userIds = [$inviter->getKey(), $otherAdmin->getKey(), $invitee->getKey()];
        $invitationId = $invitation->getKey();
        $workers = [];

        try {
            $connection->beginTransaction();
            Company::query()->whereKey($companyId)->lockForUpdate()->firstOrFail();

            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'accept-invitation',
                'user_id' => $invitee->getKey(),
                'token' => $token,
            ]);
            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'company-member-update',
                'company_id' => $companyId,
                'actor_id' => $otherAdmin->getKey(),
                'user_id' => $inviter->getKey(),
                'role' => 'user',
            ]);
            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $connection->commit();

            foreach ($workers as $worker) {
                $worker->wait();
            }

            $results = array_map(static fn (ConcurrentDatabaseWorker $worker): ?string => $worker->result(), $workers);
            $membershipExists = CompanyMembership::query()
                ->where('company_id', $companyId)
                ->where('user_id', $invitee->getKey())
                ->exists();
            $accepted = $invitation->fresh()->status === CompanyInvitationStatus::Accepted;

            expect(array_map(static fn (ConcurrentDatabaseWorker $worker): ?int => $worker->exitCode(), $workers))
                ->toBe([0, 0])
                ->and($results)->toContain('success')
                ->and($membershipExists)->toBe($accepted)
                ->and($membershipExists || in_array('invalid-invitation', $results, true))->toBeTrue()
                ->and(CompanyMembership::query()
                    ->where('company_id', $companyId)
                    ->where('role', CompanyRole::Admin->value)
                    ->count())->toBeGreaterThanOrEqual(1);
        } finally {
            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            DB::table('audit_events')->where('company_id', $companyId)->delete();
            DB::table('project_memberships')->where('company_id', $companyId)->delete();
            DB::table('company_invitations')->where('id', $invitationId)->delete();
            DB::table('company_memberships')->where('company_id', $companyId)->delete();
            DB::table('companies')->where('id', $companyId)->delete();
            DB::table('users')->whereIn('id', $userIds)->delete();
            $connection->beginTransaction();
        }
    });
});
