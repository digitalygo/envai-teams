<?php

declare(strict_types=1);

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\AuditEvent;
use App\Models\CompanyInvitation;
use App\Models\ProjectMembership;
use App\Models\User;
use App\Notifications\CompanyInvitationNotification;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Facades\Notification;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Store CompanyInvitation endpoint', function (): void {
    it('creates a pending invitation with a hashed token and emails the raw token only', function (): void {
        Notification::fake();
        $company = $this->createCompany('Invites');
        $admin = $this->companyAdmin($company);
        $mailUrl = null;

        $response = $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', [
                'email' => 'Invitee@Example.COM',
                'role' => 'admin',
            ]);

        $response->assertCreated()
            ->assertJsonPath('data.email', 'invitee@example.com')
            ->assertJsonPath('data.role', 'admin')
            ->assertJsonPath('data.status', 'pending')
            ->assertJsonMissingPath('data.token')
            ->assertJsonMissingPath('data.token_hash');

        $invitation = CompanyInvitation::query()->sole();

        expect($invitation->email)->toBe('invitee@example.com')
            ->and($invitation->role)->toBe(CompanyRole::Admin)
            ->and($invitation->status)->toBe(CompanyInvitationStatus::Pending)
            ->and($invitation->token_hash)->toHaveLength(64)
            ->and($invitation->expires_at->between(now()->addDays(6), now()->addDays(8)))->toBeTrue()
            ->and(ProjectMembership::query()->count())->toBe(0);

        Notification::assertSentOnDemand(
            CompanyInvitationNotification::class,
            function ($notification, $channels, $notifiable) use (&$mailUrl): bool {
                $mailUrl = $notification->toMail($notifiable)->actionUrl;

                return $notifiable->routes['mail'] === 'invitee@example.com';
            },
        );

        parse_str((string) parse_url((string) $mailUrl, PHP_URL_FRAGMENT), $fragment);
        $token = $fragment['token'] ?? null;

        expect($token)->toBeString()
            ->and(hash('sha256', (string) $token))->toBe($invitation->token_hash)
            ->and((string) $mailUrl)->not->toContain($invitation->email)
            ->and($response->getContent())->not->toContain((string) $token);

        expect(AuditEvent::query()->where('action', AuditLogger::ACTION_COMPANY_INVITATION_CREATED)->sole()->metadata)
            ->toBe(['role' => 'admin']);
    });

    it('uses the configured expiry window', function (): void {
        Notification::fake();
        config(['envai.invitations.expiry_days' => 3]);
        $company = $this->createCompany('Expiry');
        $admin = $this->companyAdmin($company);

        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', [
                'email' => 'expiry@example.com',
                'role' => 'user',
            ])
            ->assertCreated();

        expect(CompanyInvitation::query()->sole()->expires_at->between(now()->addDays(2), now()->addDays(4)))->toBeTrue();
    });

    it('returns 409 for a live duplicate pending invitation', function (): void {
        Notification::fake();
        $company = $this->createCompany('Duplicates');
        $admin = $this->companyAdmin($company);
        $payload = ['email' => 'duplicate@example.com', 'role' => 'user'];

        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', $payload)
            ->assertCreated();
        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', $payload)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect(CompanyInvitation::query()->count())->toBe(1);
        Notification::assertSentOnDemandTimes(CompanyInvitationNotification::class, 1);
    });

    it('transitions an expired pending invitation before creating a replacement', function (): void {
        Notification::fake();
        $company = $this->createCompany('Expired');
        $admin = $this->companyAdmin($company);
        $expired = CompanyInvitation::factory()->create([
            'company_id' => $company->getKey(),
            'email' => 'expired@example.com',
            'status' => CompanyInvitationStatus::Pending,
            'expires_at' => now()->subMinute(),
            'invited_by_user_id' => $admin->getKey(),
        ]);

        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', [
                'email' => 'expired@example.com',
                'role' => 'user',
            ])
            ->assertCreated();

        expect($expired->fresh()->status)->toBe(CompanyInvitationStatus::Expired)
            ->and(CompanyInvitation::query()->where('status', CompanyInvitationStatus::Pending->value)->count())->toBe(1);
    });

    it('validates the payload and rejects parent, token, status, and privilege fields', function (array $payload): void {
        Notification::fake();
        $company = $this->createCompany('Validation');
        $admin = $this->companyAdmin($company);

        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', $payload)
            ->assertStatus(422);

        expect(CompanyInvitation::query()->count())->toBe(0);
    })->with([
        'missing email' => [['email' => '', 'role' => 'user']],
        'invalid role' => [['email' => 'valid@example.com', 'role' => 'owner']],
        'client company' => [['email' => 'valid@example.com', 'role' => 'user', 'company_id' => 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'client token' => [['email' => 'valid@example.com', 'role' => 'user', 'token' => 'token']],
        'client status' => [['email' => 'valid@example.com', 'role' => 'user', 'status' => 'accepted']],
        'client super admin' => [['email' => 'valid@example.com', 'role' => 'user', 'is_super_admin' => true]],
    ]);

    it('forbids a company user and hides outsiders', function (): void {
        Notification::fake();
        $company = $this->createCompany('Scoped');
        $member = $this->companyUser($company);
        $outsider = User::factory()->create();
        $payload = ['email' => 'invitee@example.com', 'role' => 'user'];

        $this->actingAs($member)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', $payload)
            ->assertForbidden();

        $this->actingAs($outsider)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', $payload)
            ->assertNotFound();

        expect(CompanyInvitation::query()->count())->toBe(0);
    });

    it('rate limits invitations per actor and recipient', function (): void {
        Notification::fake();
        $company = $this->createCompany('Rate');
        $admin = $this->companyAdmin($company);
        $payload = ['email' => 'rate@example.com', 'role' => 'user'];

        for ($attempt = 0; $attempt < 5; $attempt++) {
            $this->actingAs($admin)
                ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', $payload)
                ->assertStatus($attempt === 0 ? 201 : 409);
        }

        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', $payload)
            ->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');

        $event = AuditEvent::query()
            ->where('action', AuditLogger::ACTION_COMPANY_INVITATION_CREATED)
            ->where('result', AuditLogger::RESULT_FAILURE)
            ->whereRaw("metadata->>'reason' = ?", ['throttled'])
            ->sole();

        expect($event->actor_type)->toBe('user')
            ->and($event->actor_id)->toBe($admin->getKey())
            ->and($event->company_id)->toBe($company->getKey())
            ->and($event->target_type)->toBe('company')
            ->and($event->target_id)->toBe($company->getKey())
            ->and($event->metadata)->toBe(['reason' => 'throttled']);
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        Notification::fake();
        $company = $this->createCompany('Protected');
        $unverified = User::factory()->unverified()->create();
        $this->addCompanyMember($company, $unverified, CompanyRole::Admin);
        $payload = ['email' => 'invitee@example.com', 'role' => 'user'];

        $this->postJson('/api/v1/companies/'.$company->getKey().'/invitations', $payload)->assertUnauthorized();
        $this->actingAs($unverified)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', $payload)
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations', $payload)
            ->assertUnauthorized();
    });
});

it('does not create or send invitations to disposable addresses', function (): void {
    Notification::fake();
    $company = $this->createCompany('Disposable Test');
    $admin = $this->companyAdmin($company);
    $this->actingAs($admin)->postJson('/api/v1/companies/'.$company->getKey().'/invitations', [
        'email' => 'test@mailinator.com', 'role' => 'user',
    ])->assertUnprocessable()->assertJsonPath('error.details.email.0', 'Disposable email addresses are not allowed. Please use a permanent email address.');
    expect(CompanyInvitation::query()->count())->toBe(0);
    Notification::assertNothingSent();
});
