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
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Notification;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithHumanSession;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithHumanSession::class, InteractsWithTenancy::class);

describe('Resolve Invitation endpoint', function (): void {
    it('returns the normalized invited email and account existence for a pending token', function (bool $accountExists): void {
        Notification::fake();
        $company = $this->createCompany('Resolve company');
        $inviter = $this->companyAdmin($company);
        $invitedEmail = $accountExists ? '  Existing.Person@Example.COM ' : '  New.Person@Example.COM ';
        $expectedEmail = $accountExists ? 'existing.person@example.com' : 'new.person@example.com';

        if ($accountExists) {
            User::factory()->create(['email' => $invitedEmail]);
        }

        [$invitation, $token] = $this->pendingInvitation($company, $invitedEmail, CompanyRole::User, $inviter);
        $userCount = User::query()->count();
        $membershipCount = CompanyMembership::query()->count();

        $response = $this->postJson('/api/v1/invitations/resolve', ['token' => $token]);

        $response->assertOk()
            ->assertExactJson([
                'data' => [
                    'email' => $expectedEmail,
                    'account_exists' => $accountExists,
                ],
            ]);

        expect($response->headers->get('Cache-Control'))
            ->toContain('private')
            ->toContain('no-store');

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->sole();

        expect($event->result)->toBe(AuditLogger::RESULT_SUCCESS)
            ->and($event->actor_type)->toBe(AuditLogger::ACTOR_ANONYMOUS)
            ->and($event->actor_id)->toBeNull()
            ->and($event->target_type)->toBeNull()
            ->and($event->target_id)->toBeNull()
            ->and($event->company_id)->toBeNull()
            ->and($event->metadata)->toBe(['account_exists' => $accountExists])
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_ACCEPTED)->doesntExist())->toBeTrue()
            ->and(User::query()->count())->toBe($userCount)
            ->and(CompanyMembership::query()->count())->toBe($membershipCount)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and($invitation->fresh()->accepted_user_id)->toBeNull()
            ->and($invitation->fresh()->accepted_at)->toBeNull();

        Notification::assertNothingSent();
    })->with([
        'existing account' => [true],
        'missing account' => [false],
    ]);

    it('resolves repeatedly without consuming or mutating the invitation', function (): void {
        Notification::fake();
        $company = $this->createCompany('Repeat company');
        $inviter = $this->companyAdmin($company);
        [$invitation, $token] = $this->pendingInvitation($company, 'repeat@example.com', CompanyRole::User, $inviter);
        $tokenHash = $invitation->token_hash;
        $userCount = User::query()->count();
        $membershipCount = CompanyMembership::query()->count();
        $companyCount = Company::query()->count();

        $first = $this->postJson('/api/v1/invitations/resolve', ['token' => $token]);
        $second = $this->postJson('/api/v1/invitations/resolve', ['token' => $token]);

        $first->assertOk();
        $second->assertOk();

        expect($first->json())->toBe($second->json())
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and($invitation->fresh()->token_hash)->toBe($tokenHash)
            ->and($invitation->fresh()->accepted_user_id)->toBeNull()
            ->and($invitation->fresh()->accepted_at)->toBeNull()
            ->and(User::query()->count())->toBe($userCount)
            ->and(Company::query()->count())->toBe($companyCount)
            ->and(CompanyMembership::query()->count())->toBe($membershipCount)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->count())->toBe(2);

        Notification::assertNothingSent();
    });

    it('returns a generic validation failure for an unknown token', function (): void {
        Notification::fake();
        $response = $this->postJson('/api/v1/invitations/resolve', ['token' => Str::random(64)]);

        $response->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.token.0', 'The invitation is invalid or has expired.');

        expect($response->json('data'))->toBeNull()
            ->and(User::query()->count())->toBe(0);

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->sole();

        expect($event->result)->toBe(AuditLogger::RESULT_FAILURE)
            ->and($event->actor_type)->toBe(AuditLogger::ACTOR_ANONYMOUS)
            ->and($event->target_id)->toBeNull()
            ->and($event->metadata)->toBe(['reason' => 'invalid_or_expired']);

        Notification::assertNothingSent();
    });

    it('rejects invitations that are not actionable with the generic failure', function (Closure $state): void {
        Notification::fake();
        $company = $this->createCompany('Inactive company');
        $inviter = $this->companyAdmin($company);
        [$invitation, $token] = $this->pendingInvitation($company, 'inactive@example.com', CompanyRole::User, $inviter);
        $state($invitation, $company, $inviter);

        $response = $this->postJson('/api/v1/invitations/resolve', ['token' => $token]);

        $response->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.token.0', 'The invitation is invalid or has expired.');

        expect($response->json('data'))->toBeNull()
            ->and(User::query()->count())->toBe(1)
            ->and(CompanyMembership::query()->count())->toBe(1)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->sole()->metadata)
            ->toHaveKey('reason');

        Notification::assertNothingSent();
    })->with([
        'expired time' => [static fn (CompanyInvitation $invitation) => $invitation->update(['expires_at' => now()->subMinute()])],
        'expired status' => [static fn (CompanyInvitation $invitation) => $invitation->update(['status' => CompanyInvitationStatus::Expired])],
        'revoked' => [static fn (CompanyInvitation $invitation) => $invitation->update(['status' => CompanyInvitationStatus::Revoked])],
        'accepted' => [static fn (CompanyInvitation $invitation) => $invitation->update(['status' => CompanyInvitationStatus::Accepted, 'accepted_at' => now()])],
        'replaced token' => [static fn (CompanyInvitation $invitation) => $invitation->forceFill(['token_hash' => hash('sha256', Str::random(64))])->save()],
        'company archived' => [static function (CompanyInvitation $invitation, Company $company): void {
            $company->delete();
        }],
        'inviter demoted' => [static function (CompanyInvitation $invitation, Company $company, User $inviter): void {
            CompanyMembership::query()
                ->where('company_id', $company->getKey())
                ->where('user_id', $inviter->getKey())
                ->update(['role' => CompanyRole::User->value]);
        }],
        'inviter missing' => [static fn (CompanyInvitation $invitation) => $invitation->forceFill(['invited_by_user_id' => null])->save()],
    ]);

    it('rejects a token exactly at its expiry boundary and resolves it just before expiry', function (): void {
        Notification::fake();
        $deadline = now()->startOfSecond()->addMinute();
        $this->travelTo($deadline);
        $company = $this->createCompany('Boundary company');
        $inviter = $this->companyAdmin($company);
        [$invitation, $token] = $this->pendingInvitation($company, 'boundary@example.com', CompanyRole::User, $inviter);
        $invitation->update(['expires_at' => $deadline]);

        $this->postJson('/api/v1/invitations/resolve', ['token' => $token])
            ->assertStatus(422)
            ->assertJsonPath('error.details.token.0', 'The invitation is invalid or has expired.');

        $this->travelTo($deadline->copy()->subSecond());

        $this->postJson('/api/v1/invitations/resolve', ['token' => $token])
            ->assertOk()
            ->assertJsonPath('data.email', 'boundary@example.com');

        expect($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending);

        Notification::assertNothingSent();
    });

    it('rejects a replaced token and resolves the current token', function (): void {
        Notification::fake();
        $company = $this->createCompany('Rotation company');
        $inviter = $this->companyAdmin($company);
        [$invitation, $oldToken] = $this->pendingInvitation($company, 'rotated@example.com', CompanyRole::User, $inviter);
        $newToken = Str::random(64);
        $invitation->forceFill([
            'token_hash' => hash('sha256', $newToken),
            'expires_at' => now()->addDays(7),
        ])->save();

        $this->postJson('/api/v1/invitations/resolve', ['token' => $oldToken])
            ->assertStatus(422)
            ->assertJsonPath('error.details.token.0', 'The invitation is invalid or has expired.');

        $this->postJson('/api/v1/invitations/resolve', ['token' => $newToken])
            ->assertOk()
            ->assertJsonPath('data.email', 'rotated@example.com');

        expect($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending);

        Notification::assertNothingSent();
    });

    it('returns only the invited email and account existence without identifiers, roles, names, or secrets', function (): void {
        Notification::fake();
        Log::spy();
        $company = $this->createCompany('Confidential Company');
        $inviter = $this->companyAdmin($company);
        $existing = User::factory()->create(['email' => 'recipient@example.com']);
        [$invitation, $token] = $this->pendingInvitation($company, 'recipient@example.com', CompanyRole::Admin, $inviter);

        $response = $this->postJson('/api/v1/invitations/resolve', ['token' => $token]);

        $response->assertOk();

        $content = (string) $response->getContent();

        expect(array_keys($response->json()))->toBe(['data'])
            ->and(array_keys($response->json('data')))->toBe(['email', 'account_exists'])
            ->and($content)->not->toContain($token)
            ->not->toContain($invitation->token_hash)
            ->not->toContain((string) $invitation->getKey())
            ->not->toContain((string) $company->getKey())
            ->not->toContain((string) $existing->getKey())
            ->not->toContain('Confidential Company')
            ->not->toContain('is_super_admin')
            ->not->toContain('"role"')
            ->not->toContain('"name"');

        $audit = json_encode(
            AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->sole()->toArray(),
            JSON_THROW_ON_ERROR,
        );

        expect($audit)->not->toContain($token)
            ->not->toContain($invitation->token_hash)
            ->not->toContain('recipient@example.com')
            ->not->toContain((string) $company->getKey())
            ->not->toContain((string) $existing->getKey());

        Log::shouldNotHaveReceived('error');
        Notification::assertNothingSent();
    });

    it('rejects bearer credentials on the public resolver', function (): void {
        Notification::fake();
        $company = $this->createCompany('Bearer company');
        $inviter = $this->companyAdmin($company);
        [$invitation, $token] = $this->pendingInvitation($company, 'bearer@example.com', CompanyRole::User, $inviter);

        $this->withToken('envai_sk_invalid')
            ->postJson('/api/v1/invitations/resolve', ['token' => $token])
            ->assertUnauthorized()
            ->assertJsonPath('error.type', 'unauthenticated');

        expect($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->doesntExist())->toBeTrue();

        Notification::assertNothingSent();
    });

    it('rejects malformed resolver payloads', function (array $payload): void {
        Notification::fake();
        $company = $this->createCompany('Malformed company');
        $inviter = $this->companyAdmin($company);
        [$invitation] = $this->pendingInvitation($company, 'malformed@example.com', CompanyRole::User, $inviter);

        $response = $this->postJson('/api/v1/invitations/resolve', $payload);

        $response->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect($response->json('data'))->toBeNull()
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->doesntExist())->toBeTrue();

        Notification::assertNothingSent();
    })->with([
        'missing token' => [[]],
        'empty token' => [['token' => '']],
        'null token' => [['token' => null]],
        'integer token' => [['token' => 123]],
        'non-string token' => [['token' => ['not-a-string']]],
        'long token' => [['token' => str_repeat('a', 256)]],
    ]);

    it('rejects non-JSON or malformed resolver bodies', function (string $contentType, string $body): void {
        Notification::fake();
        $company = $this->createCompany('Invalid body company');
        $inviter = $this->companyAdmin($company);
        [$invitation] = $this->pendingInvitation($company, 'invalid-body@example.com', CompanyRole::User, $inviter);

        $response = $this->call(
            'POST',
            '/api/v1/invitations/resolve',
            [],
            [],
            [],
            [
                'HTTP_ACCEPT' => 'application/json',
                'CONTENT_TYPE' => $contentType,
            ],
            $body,
        );

        $response->assertUnprocessable()
            ->assertJsonPath('error.type', 'validation_error');

        expect($response->json('data'))->toBeNull()
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->doesntExist())->toBeTrue();

        Notification::assertNothingSent();
    })->with([
        'empty JSON body' => ['application/json', ''],
        'malformed JSON' => ['application/json', '{"token":'],
        'JSON array' => ['application/json', '[{"token":"not-an-object"}]'],
        'JSON scalar' => ['application/json', '"not-an-object"'],
        'plain text body' => ['text/plain', '{"token":"not-json-media-type"}'],
    ]);

    it('rejects a form-encoded token even when the token is valid', function (): void {
        Notification::fake();
        $company = $this->createCompany('Form body company');
        $inviter = $this->companyAdmin($company);
        [$invitation, $token] = $this->pendingInvitation($company, 'form-body@example.com', CompanyRole::User, $inviter);

        $response = $this->call(
            'POST',
            '/api/v1/invitations/resolve',
            ['token' => $token],
            [],
            [],
            [
                'HTTP_ACCEPT' => 'application/json',
                'CONTENT_TYPE' => 'application/x-www-form-urlencoded',
            ],
            http_build_query(['token' => $token]),
        );

        $response->assertUnprocessable()
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.body.0', 'The request body must be JSON.');

        expect((string) $response->getContent())->not->toContain($token)
            ->and($response->json('data'))->toBeNull()
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->doesntExist())->toBeTrue();

        Notification::assertNothingSent();
    });

    it('rejects arbitrary JSON fields without disclosing their names or values', function (string $unknownField, string $unknownValue): void {
        Notification::fake();
        $company = $this->createCompany('Unknown field company');
        $inviter = $this->companyAdmin($company);
        $lookupEmail = 'untrusted.lookup@example.com';
        User::factory()->create(['email' => $lookupEmail]);
        [$invitation, $token] = $this->pendingInvitation($company, 'unknown-field@example.com', CompanyRole::User, $inviter);

        $response = $this->postJson('/api/v1/invitations/resolve', [
            'token' => $token,
            $unknownField => $unknownValue,
        ]);

        $response->assertUnprocessable()
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.body.0', 'The request body contains unsupported fields.');

        expect((string) $response->getContent())->not->toContain($token)
            ->not->toContain($unknownField)
            ->not->toContain($unknownValue)
            ->and($response->json('data'))->toBeNull()
            ->and(User::query()->count())->toBe(2)
            ->and(CompanyMembership::query()->count())->toBe(1)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->doesntExist())->toBeTrue();

        Notification::assertNothingSent();
    })->with([
        'benign unexpected field' => ['unexpected', 'benign value'],
        'arbitrary account lookup field' => ['private_account_email_lookup', 'untrusted.lookup@example.com'],
    ]);

    it('rejects a query-supplied email without looking up that account', function (): void {
        Notification::fake();
        $company = $this->createCompany('Query email company');
        $inviter = $this->companyAdmin($company);
        $lookupEmail = 'query.lookup@example.com';
        User::factory()->create(['email' => $lookupEmail]);
        [$invitation, $token] = $this->pendingInvitation($company, 'invited-only@example.com', CompanyRole::User, $inviter);

        $response = $this->postJson(
            '/api/v1/invitations/resolve?email='.urlencode($lookupEmail),
            ['token' => $token],
        );

        $response->assertUnprocessable()
            ->assertJsonPath('error.type', 'validation_error');

        expect($response->json('error.details'))->toHaveKey('email')
            ->and((string) $response->getContent())->not->toContain($lookupEmail)
            ->and($response->json('data'))->toBeNull()
            ->and(User::query()->count())->toBe(2)
            ->and(CompanyMembership::query()->count())->toBe(1)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->doesntExist())->toBeTrue();

        Notification::assertNothingSent();
    });

    it('rejects email and privileged fields in the resolver body', function (string $field, mixed $value): void {
        Notification::fake();
        $company = $this->createCompany('Protected fields company');
        $inviter = $this->companyAdmin($company);
        [$invitation, $token] = $this->pendingInvitation($company, 'protected@example.com', CompanyRole::User, $inviter);

        $this->postJson('/api/v1/invitations/resolve', ['token' => $token, $field => $value])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect(User::query()->count())->toBe(1)
            ->and(CompanyMembership::query()->count())->toBe(1)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->doesntExist())->toBeTrue();

        Notification::assertNothingSent();
    })->with([
        'email' => ['email', 'lookup@example.com'],
        'empty email' => ['email', ''],
        'null email' => ['email', null],
        'id' => ['id', 'inv_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'company id' => ['company_id', 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'project id' => ['project_id', 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'user id' => ['user_id', 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'role' => ['role', 'admin'],
        'super admin' => ['is_super_admin', true],
        'status' => ['status', 'pending'],
        'token hash' => ['token_hash', hash('sha256', 'secret')],
        'expiry' => ['expires_at', '2026-11-06T00:00:00Z'],
        'accepted user' => ['accepted_user_id', 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'inviter' => ['invited_by_user_id', 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
    ]);

    it('rejects a token supplied in the query string even when the body token is valid', function (): void {
        Notification::fake();
        $company = $this->createCompany('Query company');
        $inviter = $this->companyAdmin($company);
        [$invitation, $token] = $this->pendingInvitation($company, 'query@example.com', CompanyRole::User, $inviter);
        $uri = '/api/v1/invitations/resolve?token='.urlencode($token);

        $bodyAndQueryResponse = $this->postJson($uri, ['token' => $token]);
        $bodyAndQueryResponse->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.token.0', 'The invitation token must be submitted in the request body.');

        $queryOnlyResponse = $this->postJson('/api/v1/invitations/resolve?token='.urlencode($token));
        $queryOnlyResponse->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect((string) $bodyAndQueryResponse->getContent())->not->toContain($token)
            ->and((string) $queryOnlyResponse->getContent())->not->toContain($token)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_INVITATION_RESOLVED)->doesntExist())->toBeTrue();

        Notification::assertNothingSent();
    });

    it('limits resolution attempts by ip independently of the token', function (): void {
        Notification::fake();
        $company = $this->createCompany('Rate company');
        $inviter = $this->companyAdmin($company);
        [$invitation, $token] = $this->pendingInvitation($company, 'rate@example.com', CompanyRole::User, $inviter);
        $this->withServerVariables(['REMOTE_ADDR' => '198.51.100.10']);

        for ($attempt = 0; $attempt < 30; $attempt++) {
            $this->postJson('/api/v1/invitations/resolve', ['token' => Str::random(64)])
                ->assertStatus(422);
        }

        $this->postJson('/api/v1/invitations/resolve', ['token' => $token])
            ->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');

        $this->withServerVariables(['REMOTE_ADDR' => '203.0.113.10']);

        $this->postJson('/api/v1/invitations/resolve', ['token' => $token])
            ->assertOk()
            ->assertJsonPath('data.email', 'rate@example.com');

        expect($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending);

        Notification::assertNothingSent();
    });

    it('requires a real cookie session and csrf token without changing account state', function (): void {
        Notification::fake();
        $this->useDatabaseSessionsWithCsrf();
        $company = $this->createCompany('Csrf company');
        $inviter = $this->companyAdmin($company);
        [$invitation, $token] = $this->pendingInvitation($company, 'csrf@example.com', CompanyRole::User, $inviter);
        $userCount = User::query()->count();
        $membershipCount = CompanyMembership::query()->count();
        $this->bootstrapHumanSession();
        $csrfToken = $this->humanCsrfToken();

        $this->postJson('/api/v1/invitations/resolve', ['token' => $token])
            ->assertStatus(419)
            ->assertJsonPath('error.type', 'csrf_token_mismatch');

        $this->postWithHumanCsrfToken('/api/v1/invitations/resolve', ['token' => $token], 'invalid-csrf-token')
            ->assertStatus(419)
            ->assertJsonPath('error.type', 'csrf_token_mismatch');

        $this->postWithHumanCsrfToken('/api/v1/invitations/resolve', ['token' => $token], $csrfToken)
            ->assertOk()
            ->assertJsonPath('data.email', 'csrf@example.com');

        $this->assertGuest('web');

        expect(User::query()->count())->toBe($userCount)
            ->and(CompanyMembership::query()->count())->toBe($membershipCount)
            ->and($invitation->fresh()->status)->toBe(CompanyInvitationStatus::Pending)
            ->and($invitation->fresh()->accepted_user_id)->toBeNull()
            ->and($invitation->fresh()->accepted_at)->toBeNull();

        Notification::assertNothingSent();
    });
});
