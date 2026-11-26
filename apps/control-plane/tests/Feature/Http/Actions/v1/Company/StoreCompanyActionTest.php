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
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Store Company endpoint', function (): void {
    it('creates a company with an admin membership, audit, and no default resources', function (): void {
        $user = User::factory()->create();

        $response = $this->actingAs($user)->postJson('/api/v1/companies', ['name' => 'New Company']);

        $response->assertCreated()
            ->assertJsonPath('data.name', 'New Company')
            ->assertJsonPath('data.created_by_user_id', $user->getKey())
            ->assertJsonPath('data.role', 'admin');

        $company = Company::query()->where('name', 'New Company')->sole();
        $membership = CompanyMembership::query()->where('company_id', $company->getKey())->sole();

        expect($membership->user_id)->toBe($user->getKey())
            ->and($membership->role)->toBe(CompanyRole::Admin)
            ->and(Project::query()->count())->toBe(0)
            ->and(ApiKey::query()->count())->toBe(0);

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_COMPANY_CREATED)->sole();

        expect($event->result)->toBe(AuditLogger::RESULT_SUCCESS)
            ->and($event->actor_id)->toBe($user->getKey())
            ->and($event->target_id)->toBe($company->getKey())
            ->and($event->company_id)->toBe($company->getKey())
            ->and($event->metadata)->toBe(['role' => 'admin']);
    });

    it('validates the name and rejects owner, role, and audit fields', function (array $payload): void {
        $user = User::factory()->create();

        $this->actingAs($user)->postJson('/api/v1/companies', $payload)
            ->assertStatus(422);

        expect(Company::query()->count())->toBe(0);
    })->with([
        'missing name' => [['name' => '']],
        'non-string name' => [['name' => 123]],
        'client creator' => [['name' => 'Valid', 'created_by_user_id' => 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
        'client role' => [['name' => 'Valid', 'role' => 'admin']],
        'client super admin' => [['name' => 'Valid', 'is_super_admin' => true]],
    ]);

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $user = User::factory()->unverified()->create();

        $this->postJson('/api/v1/companies', ['name' => 'Blocked'])->assertUnauthorized();
        $this->actingAs($user)->postJson('/api/v1/companies', ['name' => 'Blocked'])
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($user)->withToken('envai_sk_invalid')->postJson('/api/v1/companies', ['name' => 'Blocked'])
            ->assertUnauthorized();

        expect(Company::query()->count())->toBe(0);
    });

    it('rate limits company creation per person with an audited failure', function (): void {
        $user = User::factory()->create();

        for ($attempt = 0; $attempt < 10; $attempt++) {
            $this->actingAs($user)->postJson('/api/v1/companies', ['name' => 'Company '.$attempt])
                ->assertCreated();
        }

        $this->actingAs($user)->postJson('/api/v1/companies', ['name' => 'Blocked'])
            ->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');

        expect(Company::query()->count())->toBe(10)
            ->and(AuditEvent::query()
                ->where('action', AuditLogger::ACTION_COMPANY_CREATED)
                ->where('result', AuditLogger::RESULT_FAILURE)
                ->whereRaw("metadata->>'reason' = ?", ['throttled'])
                ->count())->toBe(1);
    });
});
