<?php

declare(strict_types=1);

use App\Enums\CompanyRole;
use App\Models\ApiKey;
use App\Models\AuditEvent;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Auth\Notifications\VerifyEmail;
use Illuminate\Database\Events\QueryExecuted;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Hash;
use Illuminate\Support\Facades\Log;
use Illuminate\Support\Facades\Notification;
use Illuminate\Support\Str;
use Tests\Support\InteractsWithHumanSession;

uses(InteractsWithHumanSession::class);

describe('Register Auth endpoint', function (): void {
    it('creates a user, company, and admin membership atomically without projects or keys', function (): void {
        Notification::fake();

        $response = $this->postJson('/api/v1/auth/register', [
            'name' => 'New Person',
            'email' => '  New.Person@Example.COM ',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
            'company_name' => 'New Company',
        ]);

        $response->assertCreated()
            ->assertJsonPath('data.name', 'New Person')
            ->assertJsonPath('data.email', 'new.person@example.com')
            ->assertJsonPath('data.email_verified', false)
            ->assertJsonPath('data.email_verified_at', null)
            ->assertJsonPath('data.is_super_admin', false)
            ->assertJsonMissingPath('data.password')
            ->assertJsonMissingPath('data.remember_token');

        $user = User::query()->where('email', 'new.person@example.com')->sole();
        $company = Company::query()->sole();
        $membership = CompanyMembership::query()->sole();

        expect(Hash::check('correct-password', (string) $user->password))->toBeTrue()
            ->and($user->email_verified_at)->toBeNull()
            ->and($user->is_super_admin)->toBeFalse()
            ->and($company->name)->toBe('New Company')
            ->and($company->created_by_user_id)->toBe($user->getKey())
            ->and($membership->company_id)->toBe($company->getKey())
            ->and($membership->user_id)->toBe($user->getKey())
            ->and($membership->role)->toBe(CompanyRole::Admin)
            ->and(Project::query()->count())->toBe(0)
            ->and(ApiKey::query()->count())->toBe(0);

        Notification::assertSentTo($user, VerifyEmail::class);

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_REGISTER)->sole();

        expect($event->result)->toBe('success')
            ->and($event->actor_id)->toBe($user->getKey())
            ->and($event->company_id)->toBe($company->getKey())
            ->and($event->metadata)->toBe(['role' => 'admin', 'company_created' => true]);
    });

    it('keeps the new account logged out with a real cookie and csrf session', function (): void {
        Notification::fake();
        $this->useDatabaseSessionsWithCsrf();
        $this->bootstrapHumanSession();

        $this->postWithHumanCsrf('/api/v1/auth/register', [
            'name' => 'Session Person',
            'email' => 'session.person@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
            'company_name' => 'Session Company',
        ])->assertCreated();

        $this->getWithHumanSession('/api/v1/auth/me')
            ->assertUnauthorized();

        $user = User::query()->where('email', 'session.person@example.com')->sole();

        $this->assertGuest('web');
        $this->assertDatabaseMissing('sessions', ['user_id' => $user->getKey()]);
        Notification::assertSentTo($user, VerifyEmail::class);
    });

    it('rejects a case-insensitive duplicate email and creates no extra company', function (): void {
        Notification::fake();
        User::factory()->create(['email' => 'Taken@Example.com']);

        $this->postJson('/api/v1/auth/register', [
            'name' => 'Duplicate Person',
            'email' => 'taken@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
            'company_name' => 'Duplicate Company',
        ])->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.email.0', 'The email has already been taken.');

        expect(User::query()->count())->toBe(1)
            ->and(Company::query()->count())->toBe(0);
        Notification::assertNothingSent();
    });

    it('returns a safe duplicate-email validation error when a unique conflict wins the insert race', function (): void {
        Notification::fake();
        Log::spy();

        $email = 'race-'.Str::lower(Str::random(16)).'@example.com';
        $competitorCreated = false;

        DB::listen(function (QueryExecuted $query) use (&$competitorCreated, $email): void {
            if ($competitorCreated || ! str_contains($query->sql, 'lower(btrim(email))')) {
                return;
            }

            $competitorCreated = true;
            DB::table('users')->insert([
                'id' => User::prefix().'_'.Str::ulid(),
                'name' => 'Race competitor',
                'email' => mb_strtoupper($email),
                'password' => Hash::make('competitor-password'),
                'email_verified_at' => now(),
                'remember_token' => Str::random(10),
                'is_super_admin' => false,
                'created_at' => now(),
                'updated_at' => now(),
            ]);
        });

        $response = $this->postJson('/api/v1/auth/register', [
            'name' => 'Concurrent Person',
            'email' => mb_strtoupper($email),
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
            'company_name' => 'Concurrent Company',
        ]);

        $response->assertUnprocessable()
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonPath('error.details.email.0', 'The email has already been taken.');

        $competitor = User::query()
            ->whereRaw('lower(btrim(email)) = ?', [$email])
            ->sole();

        expect($competitorCreated)->toBeTrue()
            ->and(User::query()->count())->toBe(1)
            ->and(Company::query()->count())->toBe(0)
            ->and(CompanyMembership::query()->count())->toBe(0)
            ->and($response->getContent())->not->toContain('SQLSTATE')
            ->and($response->getContent())->not->toContain($email)
            ->and($response->getContent())->not->toContain((string) $competitor->password);

        Notification::assertNothingSent();
        Log::shouldNotHaveReceived('error');
    });

    it('rejects protected identity and audit fields', function (string $field, mixed $value): void {
        Notification::fake();

        $this->postJson('/api/v1/auth/register', [
            'name' => 'Tampered Person',
            'email' => 'tampered@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
            'company_name' => 'Tampered Company',
            $field => $value,
        ])->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect(User::query()->count())->toBe(0)
            ->and(Company::query()->count())->toBe(0);
        Notification::assertNothingSent();
    })->with([
        'role' => ['role', 'admin'],
        'super admin' => ['is_super_admin', true],
        'user id' => ['user_id', 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'company id' => ['company_id', 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'project id' => ['project_id', 'prj_01ARZ3NDEKTSV4RRFFQ69G5FAV'],
        'verified timestamp' => ['email_verified_at', '2026-10-19T00:00:00Z'],
        'audit actor type' => ['actor_type', 'system'],
        'audit request id' => ['request_id', 'client-supplied'],
        'audit metadata' => ['metadata', ['role' => 'admin']],
    ]);

    it('validates the registration payload', function (array $payload): void {
        $this->postJson('/api/v1/auth/register', $payload)
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect(User::query()->count())->toBe(0);
    })->with([
        'missing name' => [[
            'email' => 'person@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
            'company_name' => 'Company',
        ]],
        'invalid email' => [[
            'name' => 'Person',
            'email' => 'not-an-email',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
            'company_name' => 'Company',
        ]],
        'short password' => [[
            'name' => 'Person',
            'email' => 'person@example.com',
            'password' => 'short',
            'password_confirmation' => 'short',
            'company_name' => 'Company',
        ]],
        'missing confirmation' => [[
            'name' => 'Person',
            'email' => 'person@example.com',
            'password' => 'correct-password',
            'company_name' => 'Company',
        ]],
        'missing company name' => [[
            'name' => 'Person',
            'email' => 'person@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
        ]],
    ]);

    it('rate limits registration attempts by ip', function (): void {
        Notification::fake();

        for ($attempt = 0; $attempt < 5; $attempt++) {
            $this->postJson('/api/v1/auth/register', [
                'name' => 'Person '.$attempt,
                'email' => 'person'.$attempt.'@example.com',
                'password' => 'correct-password',
                'password_confirmation' => 'correct-password',
                'company_name' => 'Company '.$attempt,
            ])->assertCreated();
        }

        $this->postJson('/api/v1/auth/register', [
            'name' => 'Person 6',
            'email' => 'person6@example.com',
            'password' => 'correct-password',
            'password_confirmation' => 'correct-password',
            'company_name' => 'Company 6',
        ])->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');

        expect(User::query()->count())->toBe(5);
    });
});

it('blocks disposable registration before creating an identity, company, membership or sending mail', function (string $email): void {
    Notification::fake();
    $this->postJson('/api/v1/auth/register', [
        'name' => 'Disposable Person', 'email' => $email,
        'password' => 'correct-password', 'password_confirmation' => 'correct-password', 'company_name' => 'Disposable Company',
    ])->assertUnprocessable()->assertJsonPath('error.type', 'validation_error')
        ->assertJsonPath('error.details.email.0', 'Disposable email addresses are not allowed. Please use a permanent email address.');
    expect(User::query()->count())->toBe(0)
        ->and(Company::query()->count())->toBe(0)
        ->and(CompanyMembership::query()->count())->toBe(0);
    Notification::assertNothingSent();
})->with(['test@guerrillamailblock.com', 'test@MAILINATOR.COM', 'test@sub.mailinator.com']);
