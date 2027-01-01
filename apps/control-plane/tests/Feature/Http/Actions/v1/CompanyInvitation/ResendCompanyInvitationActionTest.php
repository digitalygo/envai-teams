<?php

declare(strict_types=1);

use App\Enums\CompanyInvitationStatus;
use App\Enums\CompanyRole;
use App\Models\AuditEvent;
use App\Models\CompanyInvitation;
use App\Models\User;
use App\Notifications\CompanyInvitationNotification;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Facades\Notification;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Resend CompanyInvitation endpoint', function (): void {
    it('rotates the token, refreshes expiry, and emails only the new token', function (): void {
        Notification::fake();
        $company = $this->createCompany('Resend');
        $admin = $this->companyAdmin($company);
        [$invitation, $oldToken] = $this->pendingInvitation($company, 'invitee@example.com', CompanyRole::User, $admin);
        $oldHash = $invitation->token_hash;
        $oldExpiry = $invitation->expires_at;
        $oldExpiry->subDay();
        $invitation->forceFill(['expires_at' => $oldExpiry])->save();
        $mailUrl = null;

        $response = $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey().'/resend');

        $response->assertOk()
            ->assertJsonPath('data.status', 'pending')
            ->assertJsonMissingPath('data.token')
            ->assertJsonMissingPath('data.token_hash');

        $invitation->refresh();

        expect($invitation->token_hash)->not->toBe($oldHash)
            ->and($invitation->token_hash)->not->toBe(hash('sha256', $oldToken))
            ->and($invitation->expires_at->greaterThan($oldExpiry))->toBeTrue()
            ->and($response->getContent())->not->toContain($oldToken);

        $this->actingAs(User::factory()->create(['email' => 'invitee@example.com']))
            ->postJson('/api/v1/invitations/accept', ['token' => $oldToken])
            ->assertStatus(422);

        Notification::assertSentOnDemand(
            CompanyInvitationNotification::class,
            function ($notification, $channels, $notifiable) use (&$mailUrl): bool {
                $mailUrl = $notification->toMail($notifiable)->actionUrl;

                return $notifiable->routes['mail'] === 'invitee@example.com';
            },
        );

        parse_str((string) parse_url((string) $mailUrl, PHP_URL_FRAGMENT), $fragment);

        expect(hash('sha256', (string) ($fragment['token'] ?? '')))->toBe($invitation->token_hash)
            ->and(AuditEvent::query()->where('action', AuditLogger::ACTION_COMPANY_INVITATION_RESENT)->sole()->metadata)
            ->toBe(['role' => 'user']);
    });

    it('does not reactivate accepted, revoked, or expired invitations', function (Closure $state, CompanyInvitationStatus $expected): void {
        Notification::fake();
        $company = $this->createCompany('Inactive');
        $admin = $this->companyAdmin($company);
        [$invitation] = $this->pendingInvitation($company, 'invitee@example.com', CompanyRole::User, $admin);
        $state($invitation);

        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey().'/resend')
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect($invitation->fresh()->status)->toBe($expected);
        Notification::assertNothingSent();

        expect(AuditEvent::query()
            ->where('action', AuditLogger::ACTION_COMPANY_INVITATION_RESENT)
            ->where('result', AuditLogger::RESULT_FAILURE)
            ->count())->toBe(1);
    })->with([
        'accepted' => [
            fn (CompanyInvitation $invitation) => $invitation->update([
                'status' => CompanyInvitationStatus::Accepted,
                'accepted_at' => now(),
            ]),
            CompanyInvitationStatus::Accepted,
        ],
        'revoked' => [
            fn (CompanyInvitation $invitation) => $invitation->update(['status' => CompanyInvitationStatus::Revoked]),
            CompanyInvitationStatus::Revoked,
        ],
        'expired' => [
            fn (CompanyInvitation $invitation) => $invitation->update(['expires_at' => now()->subMinute()]),
            CompanyInvitationStatus::Expired,
        ],
    ]);

    it('forbids a company user and hides outsiders and unknown invitations', function (): void {
        Notification::fake();
        $company = $this->createCompany('Scoped');
        $admin = $this->companyAdmin($company);
        $member = $this->companyUser($company);
        $outsider = User::factory()->create();
        [$invitation] = $this->pendingInvitation($company, 'invitee@example.com', CompanyRole::User, $admin);

        $this->actingAs($member)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey().'/resend')
            ->assertForbidden();

        $this->actingAs($outsider)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey().'/resend')
            ->assertNotFound();

        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations/inv_01ARZ3NDEKTSV4RRFFQ69G5FAV/resend')
            ->assertNotFound();
    });

    it('rate limits resends per actor and recipient', function (): void {
        Notification::fake();
        $company = $this->createCompany('Rate');
        $admin = $this->companyAdmin($company);
        [$invitation] = $this->pendingInvitation($company, 'rate@example.com', CompanyRole::User, $admin);

        for ($attempt = 0; $attempt < 5; $attempt++) {
            $this->actingAs($admin)
                ->postJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey().'/resend')
                ->assertOk();
        }

        $this->actingAs($admin)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey().'/resend')
            ->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');

        $event = AuditEvent::query()
            ->where('action', AuditLogger::ACTION_COMPANY_INVITATION_RESENT)
            ->where('result', AuditLogger::RESULT_FAILURE)
            ->whereRaw("metadata->>'reason' = ?", ['throttled'])
            ->sole();

        expect($event->actor_type)->toBe('user')
            ->and($event->actor_id)->toBe($admin->getKey())
            ->and($event->company_id)->toBe($company->getKey())
            ->and($event->target_type)->toBe('company_invitation')
            ->and($event->target_id)->toBe($invitation->getKey())
            ->and($event->metadata)->toBe(['reason' => 'throttled']);
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        Notification::fake();
        $company = $this->createCompany('Protected');
        $unverified = User::factory()->unverified()->create();
        $this->addCompanyMember($company, $unverified, CompanyRole::Admin);
        [$invitation] = $this->pendingInvitation($company, 'invitee@example.com', CompanyRole::User, $unverified);

        $this->postJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey().'/resend')
            ->assertUnauthorized();
        $this->actingAs($unverified)
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey().'/resend')
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->postJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey().'/resend')
            ->assertUnauthorized();
    });
});

it('does not rotate or resend a disposable historical invitation', function (): void {
    Notification::fake();
    $company = $this->createCompany('Disposable Test');
    $admin = $this->companyAdmin($company);
    [$invitation] = $this->pendingInvitation($company, 'test@mailinator.com', CompanyRole::User, $admin);
    $digest = $invitation->token_hash;
    $this->actingAs($admin)->postJson('/api/v1/companies/'.$company->getKey().'/invitations/'.$invitation->getKey().'/resend')
        ->assertConflict()->assertJsonPath('error.type', 'conflict');
    expect($invitation->fresh()->token_hash)->toBe($digest);
    Notification::assertNothingSent();
});
