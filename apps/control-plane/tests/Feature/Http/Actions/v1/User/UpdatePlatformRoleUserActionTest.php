<?php

declare(strict_types=1);

use App\Actions\v1\User\UpdatePlatformRoleUserAction;
use App\Enums\CompanyRole;
use App\Models\AuditEvent;
use App\Models\CompanyMembership;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Tests\Support\ConcurrentDatabaseWorker;
use Tests\Support\InteractsWithTenancy;

uses(InteractsWithTenancy::class);

describe('Update PlatformRole endpoint', function (): void {
    it('rejects a non-super-admin at the action boundary', function (): void {
        expect(fn () => app(UpdatePlatformRoleUserAction::class)->handle(
            collect(['is_super_admin' => true]),
            User::factory()->create(),
            'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV',
        ))->toThrow(AccessDeniedHttpException::class);
    });

    it('sets the global flag deliberately with audit and without touching company roles', function (bool $isSuperAdmin): void {
        $actor = User::factory()->superAdmin()->create();
        $company = $this->createCompany('Company');
        $target = $this->companyUser($company);
        $membership = CompanyMembership::query()->where('user_id', $target->getKey())->sole();

        $this->actingAs($actor)
            ->putJson('/api/v1/users/'.$target->getKey().'/platform-role', ['is_super_admin' => $isSuperAdmin])
            ->assertOk()
            ->assertJsonPath('data.id', $target->getKey())
            ->assertJsonPath('data.is_super_admin', $isSuperAdmin);

        expect($target->fresh()->is_super_admin)->toBe($isSuperAdmin)
            ->and($membership->fresh()->role)->toBe(CompanyRole::User);

        $event = AuditEvent::query()->where('action', AuditLogger::ACTION_PLATFORM_ROLE_UPDATED)->sole();

        expect($event->actor_id)->toBe($actor->getKey())
            ->and($event->target_id)->toBe($target->getKey())
            ->and($event->metadata)->toBe(['is_super_admin' => $isSuperAdmin]);
    })->with([
        'grant' => [true],
        'revoke' => [false],
    ]);

    it('forbids a company admin for existing and unknown identities', function (): void {
        $companyAdmin = $this->companyAdmin($this->createCompany('Company'));
        $target = User::factory()->create();

        $this->actingAs($companyAdmin)
            ->putJson('/api/v1/users/'.$target->getKey().'/platform-role', ['is_super_admin' => true])
            ->assertForbidden();
        $this->actingAs($companyAdmin)
            ->putJson('/api/v1/users/usr_01ARZ3NDEKTSV4RRFFQ69G5FAV/platform-role', ['is_super_admin' => true])
            ->assertForbidden();

        expect($target->fresh()->is_super_admin)->toBeFalse();
    });

    it('validates the flag and rejects profile, company, and role fields', function (array $payload): void {
        $actor = User::factory()->superAdmin()->create();
        $target = User::factory()->create();

        $this->actingAs($actor)
            ->putJson('/api/v1/users/'.$target->getKey().'/platform-role', $payload)
            ->assertStatus(422);
    })->with([
        'missing flag' => [[]],
        'non-boolean flag' => [['is_super_admin' => 'yes']],
        'client email' => [['is_super_admin' => true, 'email' => 'changed@example.com']],
        'client password' => [['is_super_admin' => true, 'password' => 'changed']],
        'client company role' => [['is_super_admin' => true, 'role' => 'admin']],
        'client company' => [['is_super_admin' => true, 'company_id' => 'cmp_01ARZ3NDEKTSV4RRFFQ69G5FAV']],
    ]);

    it('refuses to demote the only global super admin and records the rejection', function (): void {
        $actor = User::factory()->superAdmin()->create();

        $this->actingAs($actor)
            ->putJson('/api/v1/users/'.$actor->getKey().'/platform-role', ['is_super_admin' => false])
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'conflict');

        expect($actor->fresh()->is_super_admin)->toBeTrue();

        $event = AuditEvent::query()->sole();

        expect($event->action)->toBe(AuditLogger::ACTION_PLATFORM_ROLE_UPDATED)
            ->and($event->result)->toBe(AuditLogger::RESULT_FAILURE)
            ->and($event->actor_id)->toBe($actor->getKey())
            ->and($event->target_id)->toBe($actor->getKey())
            ->and($event->metadata)->toBe(['reason' => 'last_super_admin'])
            ->and($event->request_id)->not->toBeEmpty();
    });

    it('allows self-demotion while another global super admin remains and rejects the repeat', function (): void {
        $actor = User::factory()->superAdmin()->create();
        $other = User::factory()->superAdmin()->create();

        $this->actingAs($actor)
            ->putJson('/api/v1/users/'.$actor->getKey().'/platform-role', ['is_super_admin' => false])
            ->assertOk()
            ->assertJsonPath('data.is_super_admin', false);

        expect($actor->fresh()->is_super_admin)->toBeFalse()
            ->and($other->fresh()->is_super_admin)->toBeTrue();

        $event = AuditEvent::query()->sole();

        expect($event->result)->toBe(AuditLogger::RESULT_SUCCESS)
            ->and($event->target_id)->toBe($actor->getKey())
            ->and($event->metadata)->toBe(['is_super_admin' => false]);

        $this->actingAs($actor)
            ->putJson('/api/v1/users/'.$actor->getKey().'/platform-role', ['is_super_admin' => false])
            ->assertForbidden();

        expect($actor->fresh()->is_super_admin)->toBeFalse()
            ->and($other->fresh()->is_super_admin)->toBeTrue()
            ->and(AuditEvent::query()->count())->toBe(1);
    });

    it('allows demoting another global super admin when one remains', function (): void {
        $actor = User::factory()->superAdmin()->create();
        $target = User::factory()->superAdmin()->create();

        $this->actingAs($actor)
            ->putJson('/api/v1/users/'.$target->getKey().'/platform-role', ['is_super_admin' => false])
            ->assertOk()
            ->assertJsonPath('data.is_super_admin', false);

        expect($target->fresh()->is_super_admin)->toBeFalse()
            ->and($actor->fresh()->is_super_admin)->toBeTrue();

        $event = AuditEvent::query()->sole();

        expect($event->result)->toBe(AuditLogger::RESULT_SUCCESS)
            ->and($event->target_id)->toBe($target->getKey());
    });

    it('rejects a stale actor snapshot after acquiring the global lock', function (): void {
        $staleActor = User::factory()->superAdmin()->create();
        $other = User::factory()->superAdmin()->create();

        User::query()->whereKey($staleActor->getKey())->update(['is_super_admin' => false]);

        $this->actingAs($staleActor)
            ->putJson('/api/v1/users/'.$other->getKey().'/platform-role', ['is_super_admin' => false])
            ->assertForbidden();

        expect($other->fresh()->is_super_admin)->toBeTrue()
            ->and(AuditEvent::query()->count())->toBe(0);
    });

    it('serializes concurrent self-demotions so exactly one rejection leaves a super admin', function (): void {
        $connection = DB::connection();
        $connection->commit();

        $first = User::factory()->superAdmin()->create();
        $second = User::factory()->superAdmin()->create();
        $workerIds = [$first->getKey(), $second->getKey()];
        $workers = [];

        try {
            $connection->beginTransaction();
            DB::select('SELECT pg_advisory_xact_lock(?, ?)', [1162763841, 41]);

            foreach ([$first, $second] as $actor) {
                $workers[] = ConcurrentDatabaseWorker::start([
                    'operation' => 'platform-role',
                    'actor_id' => $actor->getKey(),
                    'target_id' => $actor->getKey(),
                    'is_super_admin' => false,
                ]);
            }

            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $connection->commit();

            foreach ($workers as $worker) {
                $worker->wait();
            }

            $results = array_map(static fn (ConcurrentDatabaseWorker $worker): ?string => $worker->result(), $workers);
            $conflicts = array_values(array_filter(
                $results,
                static fn (?string $result): bool => $result !== null && str_contains($result, '"status":409'),
            ));

            $failure = AuditEvent::query()
                ->whereIn('target_id', $workerIds)
                ->where('result', AuditLogger::RESULT_FAILURE)
                ->sole();
            $success = AuditEvent::query()
                ->whereIn('target_id', $workerIds)
                ->where('result', AuditLogger::RESULT_SUCCESS)
                ->sole();

            expect(array_map(static fn (ConcurrentDatabaseWorker $worker): ?int => $worker->exitCode(), $workers))
                ->toBe([0, 0])
                ->and($results)->toContain('success')
                ->and($conflicts)->toHaveCount(1)
                ->and(User::query()->whereIn('id', $workerIds)->where('is_super_admin', true)->count())->toBe(1)
                ->and($failure->metadata)->toBe(['reason' => 'last_super_admin'])
                ->and($failure->target_id)->toBe(User::query()->where('is_super_admin', true)->value('id'))
                ->and($success->metadata)->toBe(['is_super_admin' => false]);
        } finally {
            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            DB::table('audit_events')->whereIn('target_id', $workerIds)->delete();
            DB::table('users')->whereIn('id', $workerIds)->delete();
            $connection->beginTransaction();
        }
    });

    it('rejects a stale actor blocked behind a pending demotion before it can grant', function (): void {
        $connection = DB::connection();
        $connection->commit();

        $staleActor = User::factory()->superAdmin()->create();
        $other = User::factory()->superAdmin()->create();
        $candidate = User::factory()->create();
        $workerIds = [$staleActor->getKey(), $other->getKey(), $candidate->getKey()];
        $workers = [];

        try {
            $connection->beginTransaction();
            DB::select('SELECT pg_advisory_xact_lock(?, ?)', [1162763841, 41]);
            DB::table('users')->where('id', $staleActor->getKey())->update(['is_super_admin' => false]);

            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'platform-role',
                'actor_id' => $staleActor->getKey(),
                'target_id' => $candidate->getKey(),
                'is_super_admin' => true,
            ]);

            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $connection->commit();
            $workers[0]->wait();

            expect($workers[0]->exitCode())->toBe(0)
                ->and($workers[0]->result())->toContain('"status":403')
                ->and($candidate->fresh()->is_super_admin)->toBeFalse()
                ->and($other->fresh()->is_super_admin)->toBeTrue()
                ->and(AuditEvent::query()->count())->toBe(0);
        } finally {
            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            DB::table('audit_events')->whereIn('target_id', $workerIds)->delete();
            DB::table('users')->whereIn('id', $workerIds)->delete();
            $connection->beginTransaction();
        }
    });

    it('reports a missing target with 404 after the global lock', function (): void {
        $actor = User::factory()->superAdmin()->create();
        $missingId = 'usr_01ARZ3NDEKTSV4RRFFQ69G5FAV';

        $this->actingAs($actor)
            ->putJson('/api/v1/users/'.$missingId.'/platform-role', ['is_super_admin' => true])
            ->assertNotFound();

        expect(fn () => app(UpdatePlatformRoleUserAction::class)->handle(
            collect(['is_super_admin' => true]),
            $actor,
            $missingId,
        ))->toThrow(NotFoundHttpException::class);
    });

    it('requires authentication, a verified email, and rejects a bearer', function (): void {
        $unverified = User::factory()->unverified()->create();
        $target = User::factory()->create();

        $this->putJson('/api/v1/users/'.$target->getKey().'/platform-role', ['is_super_admin' => true])
            ->assertUnauthorized();
        $this->actingAs($unverified)
            ->putJson('/api/v1/users/'.$target->getKey().'/platform-role', ['is_super_admin' => true])
            ->assertForbidden()
            ->assertJsonPath('error.type', 'email_not_verified');
        $this->actingAs($unverified)
            ->withToken('envai_sk_invalid')
            ->putJson('/api/v1/users/'.$target->getKey().'/platform-role', ['is_super_admin' => true])
            ->assertUnauthorized();
    });
});
