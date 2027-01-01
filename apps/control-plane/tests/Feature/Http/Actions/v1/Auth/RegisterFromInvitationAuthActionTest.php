<?php

declare(strict_types=1);

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\ApiKey;
use App\Models\AuditEvent;
use App\Models\Company;
use App\Models\CompanyInvitation;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Hash;
use Illuminate\Support\Facades\Notification;
use Illuminate\Support\Str;
use Tests\Support\ConcurrentDatabaseWorker;
use Tests\Support\InteractsWithHumanSession;

uses(InteractsWithHumanSession::class);

function pendingCompanyInvitation(
    string $email = 'invitee@example.com',
    CompanyRole $role = CompanyRole::User,
    ?User $inviter = null,
    ?Company $company = null,
): array {
    $company ??= Company::factory()->create(['created_by_user_id' => null]);
    $inviter ??= User::factory()->create();

    if (! $inviter->is_super_admin) {
        CompanyMembership::factory()->create([
            'company_id' => $company->getKey(),
            'user_id' => $inviter->getKey(),
            'role' => CompanyRole::Admin,
        ]);
    }
    $token = Str::random(64);
    $invitation = CompanyInvitation::factory()->create([
        'company_id' => $company->getKey(),
        'email' => $email,
        'role' => $role,
        'token_hash' => hash('sha256', $token),
        'expires_at' => now()->addDays(7),
        'invited_by_user_id' => $inviter->getKey(),
    ]);

    return [$invitation, $token, $company, $inviter];
}

describe('RegisterFromInvitation Auth endpoint', function (): void {
    it('creates only the invited profile and membership with the invitation role', function (CompanyRole $role): void {
        Notification::fake();
        [$invitation, $token, $company] = pendingCompanyInvitation(role: $role);
        $companyCount = Company::query()->count();

        $response = $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'Invitee@Example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ]);

        $response->assertCreated()
            ->assertJsonPath('data.email', 'invitee@example.com')
            ->assertJsonPath('data.email_verified', true)
            ->assertJsonPath('data.is_super_admin', false);

        $user = User::query()->where('email', 'invitee@example.com')->sole();
        $membership = CompanyMembership::query()->where('user_id', $user->getKey())->sole();
        $invitation->refresh();

        expect(Hash::check('correct-password', (string) $user->password))->toBeTrue()
            ->and($user->email_verified_at)->not->toBeNull()
            ->and($user->is_super_admin)->toBeFalse()
            ->and($membership->company_id)->toBe($company->getKey())
            ->and($membership->role)->toBe($role)
            ->and(Company::query()->count())->toBe($companyCount)
            ->and(Project::query()->count())->toBe(0)
            ->and(ApiKey::query()->count())->toBe(0)
            ->and($invitation->status)->toBe(CompanyInvitationStatus::Accepted)
            ->and($invitation->accepted_user_id)->toBe($user->getKey())
            ->and($invitation->accepted_at)->not->toBeNull()
            ->and($invitation->token_hash)->toBe(hash('sha256', $token))
            ->and($response->getContent())->not->toContain($token);

        Notification::assertNothingSent();
        $this->assertGuest('web');

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_REGISTER_FROM_INVITATION)->sole();

        expect($event->result)->toBe('success')
            ->and($event->actor_id)->toBe($user->getKey())
            ->and($event->target_id)->toBe($invitation->getKey())
            ->and($event->company_id)->toBe($company->getKey())
            ->and($event->metadata)->toBe(['role' => $role->value]);
    })->with([
        'user role' => [CompanyRole::User],
        'admin role' => [CompanyRole::Admin],
    ]);

    it('does not send a duplicate verification notification for a proven invitation email', function (): void {
        Notification::fake();
        [, $token] = pendingCompanyInvitation();

        $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ])->assertCreated();

        Notification::assertNothingSent();
        expect(User::query()->where('email', 'invitee@example.com')->sole()->email_verified_at)->not->toBeNull();
    });

    it('rejects a mismatched email without creating a user', function (): void {
        Notification::fake();
        [$invitation, $token] = pendingCompanyInvitation();

        $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Wrong Person',
            'email' => 'wrong@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ])->assertStatus(422)
            ->assertJsonPath('error.details.email.0', 'The email address does not match the invitation.');

        expect(User::query()->count())->toBe(1)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()->sole()->metadata)->toBe(['reason' => 'email_mismatch']);
        Notification::assertNothingSent();
    });

    it('refuses to relink or change the password of an existing account', function (): void {
        Notification::fake();
        [$invitation, $token] = pendingCompanyInvitation();
        $existing = User::factory()->create(['email' => 'invitee@example.com']);
        $passwordHash = $existing->password;
        $membershipCount = CompanyMembership::query()->count();

        $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Existing Person',
            'email' => 'invitee@example.com',
            'password' => 'new-password',
            'password_confirmation' => 'new-password',
        ])->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect(User::query()->count())->toBe(2)
            ->and($existing->fresh()->password)->toBe($passwordHash)
            ->and(CompanyMembership::query()->count())->toBe($membershipCount)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()->sole()->metadata)->toBe(['reason' => 'account_exists']);
        Notification::assertNothingSent();
    });

    it('rejects a new-profile invitation at its frozen expiry boundary', function (): void {
        Notification::fake();
        $deadline = now()->startOfSecond();
        $this->travelTo($deadline);
        [$invitation, $token] = pendingCompanyInvitation();
        $invitation->update(['expires_at' => $deadline]);

        $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ])->assertStatus(422)
            ->assertJsonPath('error.details.token.0', 'The invitation is invalid or has expired.');

        expect(User::query()->where('email', 'invitee@example.com')->exists())->toBeFalse()
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending);
    });

    it('rejects a rotated token after registration waits for the company lock and accepts the current token', function (): void {
        Notification::fake();
        $connection = DB::connection();
        $connection->commit();
        [$invitation, $oldToken, $company, $inviter] = pendingCompanyInvitation(email: 'rotated-registration@example.com');
        $newToken = bin2hex(random_bytes(32));
        $companyId = $company->getKey();
        $userIds = [$inviter->getKey()];
        $invitationId = $invitation->getKey();
        $startedAt = now()->subSeconds(3);
        $workers = [];

        try {
            $connection->beginTransaction();
            Company::query()->whereKey($companyId)->lockForUpdate()->firstOrFail();
            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'invitation',
                'data' => [
                    'token' => $oldToken,
                    'name' => 'Invited Person',
                    'email' => 'rotated-registration@example.com',
                    'password' => 'correct-password',
                    'password_confirmation' => 'correct-password',
                ],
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
                ->and(User::query()->where('email', 'rotated-registration@example.com')->exists())->toBeFalse()
                ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending);

            $this->postJson('/api/v1/auth/register-from-invitation', [
                'token' => $newToken,
                'name' => 'Invited Person',
                'email' => 'rotated-registration@example.com',
                'password' => 'correct-password',
                'password_confirmation' => 'correct-password',
            ])->assertCreated();

            expect(User::query()->where('email', 'rotated-registration@example.com')->exists())->toBeTrue()
                ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Accepted);
        } finally {
            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            $createdUserId = DB::table('users')->where('email', 'rotated-registration@example.com')->value('id');
            DB::table('audit_events')
                ->where('action', AuditLogger::ACTION_REGISTER_FROM_INVITATION)
                ->where('created_at', '>=', $startedAt)
                ->delete();
            DB::table('company_memberships')->where('company_id', $companyId)->delete();
            DB::table('company_invitations')->where('id', $invitationId)->delete();
            DB::table('companies')->where('id', $companyId)->delete();
            DB::table('users')->whereIn('id', array_filter([...$userIds, $createdUserId]))->delete();
            $connection->beginTransaction();
        }
    });

    it('rejects expired, revoked, and already accepted invitations', function (Closure $state): void {
        Notification::fake();
        [$invitation, $token] = pendingCompanyInvitation();
        $state($invitation);

        $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ])->assertStatus(422)
            ->assertJsonPath('error.details.token.0', 'The invitation is invalid or has expired.');

        expect(User::query()->count())->toBe(1)
            ->and(CompanyMembership::query()->count())->toBe(1);
    })->with([
        'expired' => [fn (CompanyInvitation $invitation) => $invitation->update(['expires_at' => now()->subMinute()])],
        'revoked' => [fn (CompanyInvitation $invitation) => $invitation->update(['status' => CompanyInvitationStatus::Revoked])],
        'accepted' => [fn (CompanyInvitation $invitation) => $invitation->update(['status' => CompanyInvitationStatus::Accepted, 'accepted_at' => now()])],
    ]);

    it('rejects an invitation when the inviter lost admin power', function (): void {
        Notification::fake();
        [$invitation, $token, $company, $inviter] = pendingCompanyInvitation();

        CompanyMembership::query()
            ->where('company_id', $company->getKey())
            ->where('user_id', $inviter->getKey())
            ->update(['role' => CompanyRole::User->value]);

        $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ])->assertStatus(422)
            ->assertJsonPath('error.details.token.0', 'The invitation is invalid or has expired.');

        expect(User::query()->count())->toBe(1)
            ->and(AuditEvent::query()->sole()->metadata)->toBe(['reason' => 'inviter_unauthorized']);
    });

    it('rejects an invitation for a soft-deleted company', function (): void {
        Notification::fake();
        [$invitation, $token, $company] = pendingCompanyInvitation();
        $company->delete();

        $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ])->assertStatus(422);

        expect(User::query()->count())->toBe(1)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending);
    });

    it('rejects an invitation with no recorded inviter', function (): void {
        Notification::fake();
        $company = Company::factory()->create(['created_by_user_id' => null]);
        $token = Str::random(64);
        CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => 'invitee@example.com',
            'token_hash' => hash('sha256', $token),
            'expires_at' => now()->addDays(7),
            'invited_by_user_id' => null,
        ]);

        $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ])->assertStatus(422);

        expect(User::query()->count())->toBe(0)
            ->and(AuditEvent::query()->sole()->metadata)->toBe(['reason' => 'inviter_unauthorized']);
    });

    it('rate limits invitation attempts by token and ip', function (): void {
        Notification::fake();
        [, $token] = pendingCompanyInvitation();

        $payload = [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ];

        for ($attempt = 0; $attempt < 5; $attempt++) {
            $this->postJson('/api/v1/auth/register-from-invitation', $payload)
                ->assertStatus($attempt === 0 ? 201 : 422);
        }

        $this->postJson('/api/v1/auth/register-from-invitation', $payload)
            ->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');
    });

    it('accepts an invitation from a global super admin without a company membership', function (): void {
        Notification::fake();
        $superAdmin = User::factory()->superAdmin()->create();
        [$invitation, $token] = pendingCompanyInvitation(inviter: $superAdmin);

        $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ])->assertCreated();

        expect($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Accepted);
    });

    it('consumes the invitation only once and creates one membership', function (): void {
        Notification::fake();
        [, $token] = pendingCompanyInvitation();

        $payload = [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ];

        $this->postJson('/api/v1/auth/register-from-invitation', $payload)->assertCreated();
        $this->postJson('/api/v1/auth/register-from-invitation', $payload)->assertStatus(422);

        expect(User::query()->count())->toBe(2)
            ->and(CompanyMembership::query()->count())->toBe(2)
            ->and(CompanyInvitation::query()->sole()->status)->toBe(CompanyInvitationStatus::Accepted);
    });

    it('allows only one concurrent acceptance of the same invitation', function (): void {
        Notification::fake();
        $connection = DB::connection();
        $connection->commit();
        [$invitation, $token, $company, $inviter] = pendingCompanyInvitation();
        $companyCount = Company::query()->count();
        $userCount = User::query()->count();
        $membershipCount = CompanyMembership::query()->count();
        $startedAt = now()->subSeconds(3);
        $workers = [];

        try {
            $connection->beginTransaction();
            CompanyInvitation::query()->whereKey($invitation->getKey())->lockForUpdate()->firstOrFail();

            $payload = [
                'token' => $token,
                'name' => 'Invited Person',
                'email' => 'invitee@example.com',
                'password' => 'correct-password',
                'password_confirmation' => 'correct-password',
            ];

            $workers[] = ConcurrentDatabaseWorker::start(['operation' => 'invitation', 'data' => $payload]);
            $workers[] = ConcurrentDatabaseWorker::start(['operation' => 'invitation', 'data' => $payload]);
            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $connection->commit();

            foreach ($workers as $worker) {
                $worker->wait();
            }

            $workerResults = array_map(
                static fn (ConcurrentDatabaseWorker $worker): ?string => $worker->result(),
                $workers,
            );
            $resultCounts = array_count_values($workerResults);
            ksort($resultCounts);
            $user = User::query()->where('email', 'invitee@example.com')->sole();

            expect(array_map(static fn (ConcurrentDatabaseWorker $worker): ?int => $worker->exitCode(), $workers))
                ->toBe([0, 0])
                ->and($resultCounts)
                ->toBe(['invalid-invitation' => 1, 'success' => 1])
                ->and(User::query()->count())->toBe($userCount + 1)
                ->and(Company::query()->count())->toBe($companyCount)
                ->and(CompanyMembership::query()->count())->toBe($membershipCount + 1)
                ->and(CompanyMembership::query()->where('user_id', $user->getKey())->count())->toBe(1)
                ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Accepted)
                ->and($invitation->fresh()->accepted_user_id)->toBe($user->getKey());

            Notification::assertNothingSent();
        } finally {
            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            $createdUserId = DB::table('users')->where('email', 'invitee@example.com')->value('id');
            DB::table('audit_events')
                ->where('action', AuditLogger::ACTION_REGISTER_FROM_INVITATION)
                ->where(function ($query) use ($invitation, $startedAt): void {
                    $query->where('target_id', $invitation->getKey())
                        ->orWhere(function ($failure) use ($startedAt): void {
                            $failure->where('result', AuditLogger::RESULT_FAILURE)
                                ->whereRaw("metadata->>'reason' = ?", ['invalid_or_expired'])
                                ->where('created_at', '>=', $startedAt);
                        });
                })
                ->delete();
            DB::table('company_memberships')->where('company_id', $company->getKey())->delete();
            DB::table('company_invitations')->where('id', $invitation->getKey())->delete();
            DB::table('companies')->where('id', $company->getKey())->delete();
            DB::table('users')->whereIn('id', array_filter([$inviter->getKey(), $createdUserId]))->delete();
            $connection->beginTransaction();
        }
    });

    it('rejects concurrent invitation registrations for one normalized email across companies', function (): void {
        Notification::fake();
        $connection = DB::connection();
        $connection->commit();
        [$firstInvitation, $firstToken, $firstCompany, $firstInviter] = pendingCompanyInvitation(email: 'same@example.com');
        [$secondInvitation, $secondToken, $secondCompany, $secondInviter] = pendingCompanyInvitation(email: 'same@example.com');
        $companyCount = Company::query()->count();
        $userCount = User::query()->count();
        $membershipCount = CompanyMembership::query()->count();
        $invitationIds = [$firstInvitation->getKey(), $secondInvitation->getKey()];
        $companyIds = [$firstCompany->getKey(), $secondCompany->getKey()];
        $inviterIds = [$firstInviter->getKey(), $secondInviter->getKey()];
        $payloads = [
            [
                'token' => $firstToken,
                'name' => 'First Recipient',
                'email' => 'same@example.com',
                'password' => 'first-collision-password',
                'password_confirmation' => 'first-collision-password',
            ],
            [
                'token' => $secondToken,
                'name' => 'Second Recipient',
                'email' => 'SAME@example.com',
                'password' => 'second-collision-password',
                'password_confirmation' => 'second-collision-password',
            ],
        ];
        $advisoryLockKey = [20261019, random_int(1, 2_000_000_000)];
        $startedAt = now()->subSeconds(3);
        $worker = null;
        $advisoryLockHeld = false;

        try {
            DB::selectOne('SELECT pg_advisory_lock(?, ?)', $advisoryLockKey);
            $advisoryLockHeld = true;

            User::creating(static function (User $user) use (&$worker, &$advisoryLockHeld, $advisoryLockKey, $payloads): void {
                if ($user->email !== 'same@example.com') {
                    return;
                }

                $worker = ConcurrentDatabaseWorker::start([
                    'operation' => 'invitation',
                    'data' => $payloads[1],
                    'wait_for_user_creation' => true,
                    'advisory_lock_key' => $advisoryLockKey,
                ]);
                ConcurrentDatabaseWorker::waitForLockWaiters([$worker]);
                DB::selectOne('SELECT pg_advisory_unlock(?, ?)', $advisoryLockKey);
                $advisoryLockHeld = false;
                $worker->wait();

                if ($worker->exitCode() !== 0 || $worker->result() !== 'success') {
                    throw new RuntimeException('The concurrent invitation registration did not complete.');
                }
            });

            $response = $this->postJson('/api/v1/auth/register-from-invitation', $payloads[0])
                ->assertStatus(409)
                ->assertJsonPath('error.type', 'conflict')
                ->assertJsonPath('error.message', 'The request conflicts with the current state.');

            $user = User::query()->where('email', 'same@example.com')->sole();
            $acceptedInvitation = CompanyInvitation::query()
                ->whereIn('id', $invitationIds)
                ->where('status', CompanyInvitationStatus::Accepted->value)
                ->sole();
            $membership = CompanyMembership::query()->where('user_id', $user->getKey())->sole();
            $failureAudit = AuditEvent::query()
                ->where('action', AuditLogger::ACTION_REGISTER_FROM_INVITATION)
                ->where('result', AuditLogger::RESULT_FAILURE)
                ->whereRaw("metadata->>'reason' = ?", ['account_exists'])
                ->where('created_at', '>=', $startedAt)
                ->sole();

            expect($worker?->exitCode())
                ->toBe(0)
                ->and($worker?->result())
                ->toBe('success')
                ->and(User::query()->count())->toBe($userCount + 1)
                ->and(Company::query()->count())->toBe($companyCount)
                ->and(CompanyMembership::query()->count())->toBe($membershipCount + 1)
                ->and(CompanyMembership::query()->where('user_id', $user->getKey())->count())->toBe(1)
                ->and($membership->company_id)->toBe($acceptedInvitation->company_id)
                ->and($acceptedInvitation->getKey())->toBe($secondInvitation->getKey())
                ->and(CompanyInvitation::query()->whereIn('id', $invitationIds)
                    ->where('status', CompanyInvitationStatus::Accepted->value)->count())->toBe(1)
                ->and(CompanyInvitation::query()->whereIn('id', $invitationIds)
                    ->where('status', CompanyInvitationStatus::Pending->value)->count())->toBe(1)
                ->and(Hash::check($payloads[1]['password'], (string) $user->password))->toBeTrue()
                ->and(Hash::check($payloads[0]['password'], (string) $user->password))->toBeFalse()
                ->and($failureAudit->actor_type)->toBe('anonymous')
                ->and($failureAudit->actor_id)->toBeNull()
                ->and($failureAudit->company_id)->toBe($firstCompany->getKey())
                ->and($failureAudit->target_type)->toBe('company_invitation')
                ->and($failureAudit->target_id)->toBe($firstInvitation->getKey())
                ->and($failureAudit->metadata)->toBe(['reason' => 'account_exists'])
                ->and($response->getContent())->not->toContain('SQLSTATE')
                ->and($response->getContent())->not->toContain('same@example.com')
                ->and($response->getContent())->not->toContain($firstToken)
                ->and($response->getContent())->not->toContain($secondToken)
                ->and($response->getContent())->not->toContain($firstInvitation->token_hash)
                ->and($response->getContent())->not->toContain($secondInvitation->token_hash)
                ->and($response->getContent())->not->toContain($payloads[0]['password'])
                ->and($response->getContent())->not->toContain($payloads[1]['password']);

            Notification::assertNothingSent();
        } finally {
            $worker?->stop();

            if ($advisoryLockHeld) {
                DB::selectOne('SELECT pg_advisory_unlock(?, ?)', $advisoryLockKey);
            }

            $worker?->cleanup();

            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            $createdUserId = DB::table('users')->where('email', 'same@example.com')->value('id');
            DB::table('audit_events')
                ->where('action', AuditLogger::ACTION_REGISTER_FROM_INVITATION)
                ->where(function ($query) use ($invitationIds, $startedAt): void {
                    $query->whereIn('target_id', $invitationIds)
                        ->orWhere(function ($failure) use ($startedAt): void {
                            $failure->where('result', AuditLogger::RESULT_FAILURE)
                                ->whereRaw("metadata->>'reason' = ?", ['account_exists'])
                                ->where('created_at', '>=', $startedAt);
                        });
                })
                ->delete();
            DB::table('company_memberships')->whereIn('company_id', $companyIds)->delete();
            DB::table('company_invitations')->whereIn('id', $invitationIds)->delete();
            DB::table('companies')->whereIn('id', $companyIds)->delete();
            DB::table('users')->whereIn('id', array_filter([...$inviterIds, $createdUserId]))->delete();
            $connection->beginTransaction();
        }
    });

    it('rejects protected role and audit fields from the invitation payload', function (string $field, mixed $value): void {
        Notification::fake();
        [, $token] = pendingCompanyInvitation();

        $this->postJson('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
            $field => $value,
        ])->assertStatus(422);

        expect(User::query()->count())->toBe(1);
    })->with([
        'role' => ['role', 'admin'],
        'super admin' => ['is_super_admin', true],
        'user id' => ['user_id', 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'company id' => ['company_id', 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'project id' => ['project_id', 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'verified timestamp' => ['email_verified_at', '2026-10-19T00:00:00Z'],
        'audit actor' => ['actor_id', 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'audit result' => ['result', 'success'],
    ]);

    it('keeps the invited registration signed out and allows explicit login with the verified email', function (): void {
        Notification::fake();
        $this->useDatabaseSessionsWithCsrf();
        [, $token] = pendingCompanyInvitation();
        $this->bootstrapHumanSession();

        $this->postWithHumanCsrf('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ])->assertCreated();

        $user = User::query()->where('email', 'invitee@example.com')->sole();

        $this->assertGuest('web');
        $this->assertDatabaseMissing('sessions', ['user_id' => $user->getKey()]);
        $this->getWithHumanSession('/api/v1/auth/me')->assertUnauthorized();

        expect($user->hasVerifiedEmail())->toBeTrue();

        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => 'INVITEE@example.com',
            'password' => 'correct-password',
        ])->assertOk()
            ->assertJsonPath('data.id', $user->getKey());

        $this->assertAuthenticatedAs($user);
        $this->getWithHumanSession('/api/v1/auth/me')
            ->assertOk()
            ->assertJsonPath('data.id', $user->getKey())
            ->assertJsonPath('data.email_verified', true);

        Notification::assertNothingSent();
    });

    it('preserves an unrelated authenticated session when registering an invited account', function (): void {
        Notification::fake();
        $this->useDatabaseSessionsWithCsrf();
        $other = User::factory()->create([
            'email' => 'other@example.com',
            'password' => Hash::make('other-password'),
        ]);
        [$invitation, $token] = pendingCompanyInvitation();
        $this->bootstrapHumanSession();

        $this->postWithHumanCsrf('/api/v1/auth/login', [
            'email' => 'other@example.com',
            'password' => 'other-password',
        ])->assertOk();

        $this->assertAuthenticatedAs($other);

        $this->postWithHumanCsrf('/api/v1/auth/register-from-invitation', [
            'token' => $token,
            'name' => 'Invited Person',
            'email' => 'invitee@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ])->assertCreated();

        $this->assertAuthenticatedAs($other);
        $this->getWithHumanSession('/api/v1/auth/me')
            ->assertOk()
            ->assertJsonPath('data.id', $other->getKey());

        $invited = User::query()->where('email', 'invitee@example.com')->sole();

        $this->assertDatabaseHas('sessions', ['user_id' => $other->getKey()]);
        $this->assertDatabaseMissing('sessions', ['user_id' => $invited->getKey()]);

        expect($invited->hasVerifiedEmail())->toBeTrue()
            ->and(CompanyMembership::query()->where('user_id', $invited->getKey())->count())->toBe(1)
            ->and(CompanyMembership::query()->where('user_id', $other->getKey())->count())->toBe(0)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Accepted);

        Notification::assertNothingSent();
    });
});

it('does not register disposable users from a historical invitation', function (): void {
    Notification::fake();
    [$invitation, $token] = pendingCompanyInvitation('test@mailinator.com');
    $users = User::query()->count();
    $memberships = CompanyMembership::query()->count();
    $this->postJson('/api/v1/auth/register-from-invitation', [
        'token' => $token, 'name' => 'Disposable Person', 'email' => $invitation->email,
        'password' => 'correct-password', 'password_confirmation' => 'correct-password',
    ])->assertUnprocessable()->assertJsonPath('error.details.email.0', 'Disposable email addresses are not allowed. Please use a permanent email address.');
    expect(User::query()->count())->toBe($users)
        ->and(CompanyMembership::query()->count())->toBe($memberships)
        ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending);
    Notification::assertNothingSent();
});
