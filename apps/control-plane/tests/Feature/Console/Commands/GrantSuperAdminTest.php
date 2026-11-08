<?php

declare(strict_types=1);

use App\Models\AuditEvent;
use App\Models\User;
use App\Services\Audit\AuditLogger;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Hash;
use Tests\Support\ConcurrentDatabaseWorker;

describe('grant super admin command', function (): void {
    it('grants the flag to an existing normalized email without changing credentials', function (): void {
        $user = User::factory()->create(['email' => 'First.Admin@Example.COM']);
        $passwordHash = $user->password;
        $userCount = User::query()->count();

        $this->artisan('envai:grant-super-admin', ['email' => 'FIRST.ADMIN@example.com'])
            ->expectsOutput('Super admin granted to user '.$user->getKey().'.')
            ->assertSuccessful();

        expect($user->fresh()->is_super_admin)->toBeTrue()
            ->and($user->fresh()->password)->toBe($passwordHash)
            ->and(Hash::check('password', (string) $user->fresh()->password))->toBeTrue()
            ->and(User::query()->count())->toBe($userCount)
            ->and(AuditEvent::query()->count())->toBe(1);

        $event = AuditEvent::query()->sole();

        expect($event->action)->toBe(AuditLogger::ACTION_SUPER_ADMIN_GRANTED)
            ->and($event->result)->toBe('success')
            ->and($event->actor_type)->toBe('system')
            ->and($event->actor_id)->toBeNull()
            ->and($event->target_type)->toBe('user')
            ->and($event->target_id)->toBe($user->getKey())
            ->and($event->metadata)->toBe(['granted' => true]);
    });

    it('fails when the email does not belong to an existing account', function (): void {
        $userCount = User::query()->count();

        $this->artisan('envai:grant-super-admin', ['email' => 'missing@example.com'])
            ->expectsOutput('No user found with the provided email address.')
            ->assertFailed();

        expect(User::query()->count())->toBe($userCount)
            ->and(AuditEvent::query()->sole()->result)->toBe('failure')
            ->and(AuditEvent::query()->sole()->target_id)->toBeNull();
    });

    it('serializes concurrent first-bootstrap attempts for different users', function (): void {
        $connection = DB::connection();
        $connection->commit();

        $first = User::factory()->create();
        $second = User::factory()->create();
        $workers = [];

        try {
            $connection->beginTransaction();
            DB::select('SELECT pg_advisory_xact_lock(?, ?)', [1162763841, 41]);

            foreach ([$first, $second] as $user) {
                $workers[] = ConcurrentDatabaseWorker::start([
                    'operation' => 'grant',
                    'email' => $user->email,
                ]);
            }

            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $connection->commit();

            foreach ($workers as $worker) {
                $worker->wait();
            }

            $workerResults = array_count_values(array_map(
                static fn (ConcurrentDatabaseWorker $worker): ?string => $worker->result(),
                $workers,
            ));
            ksort($workerResults);

            $events = AuditEvent::query()
                ->where('action', AuditLogger::ACTION_SUPER_ADMIN_GRANTED)
                ->whereIn('target_id', [$first->getKey(), $second->getKey()])
                ->get();

            expect(array_map(static fn (ConcurrentDatabaseWorker $worker): ?int => $worker->exitCode(), $workers))
                ->toBe([0, 0])
                ->and($workerResults)
                ->toBe(['failure' => 1, 'success' => 1])
                ->and(User::query()->whereIn('id', [$first->getKey(), $second->getKey()])->where('is_super_admin', true)->count())
                ->toBe(1)
                ->and($events->where('result', 'success'))->toHaveCount(1)
                ->and($events->where('result', 'failure'))->toHaveCount(1);
        } finally {
            if ($connection->transactionLevel() > 0) {
                $connection->rollBack();
            }

            foreach ($workers as $worker) {
                $worker->cleanup();
            }

            DB::table('audit_events')
                ->where('action', AuditLogger::ACTION_SUPER_ADMIN_GRANTED)
                ->whereIn('target_id', [$first->getKey(), $second->getKey()])
                ->delete();
            DB::table('users')->whereIn('id', [$first->getKey(), $second->getKey()])->delete();
            $connection->beginTransaction();
        }
    });

    it('coordinates the bootstrap with a concurrent last-super-admin demotion', function (): void {
        $connection = DB::connection();
        $connection->commit();

        $superAdmin = User::factory()->superAdmin()->create();
        $candidate = User::factory()->create();
        $workerIds = [$superAdmin->getKey(), $candidate->getKey()];
        $workers = [];

        try {
            $connection->beginTransaction();
            DB::select('SELECT pg_advisory_xact_lock(?, ?)', [1162763841, 41]);

            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'platform-role',
                'actor_id' => $superAdmin->getKey(),
                'target_id' => $superAdmin->getKey(),
                'is_super_admin' => false,
            ]);
            $workers[] = ConcurrentDatabaseWorker::start([
                'operation' => 'grant',
                'email' => $candidate->email,
            ]);

            ConcurrentDatabaseWorker::waitForLockWaiters($workers);
            $connection->commit();

            foreach ($workers as $worker) {
                $worker->wait();
            }

            $results = array_map(static fn (ConcurrentDatabaseWorker $worker): ?string => $worker->result(), $workers);

            $demotionFailure = AuditEvent::query()
                ->where('action', AuditLogger::ACTION_PLATFORM_ROLE_UPDATED)
                ->where('target_id', $superAdmin->getKey())
                ->sole();
            $bootstrapFailure = AuditEvent::query()
                ->where('action', AuditLogger::ACTION_SUPER_ADMIN_GRANTED)
                ->where('target_id', $candidate->getKey())
                ->sole();

            expect(array_map(static fn (ConcurrentDatabaseWorker $worker): ?int => $worker->exitCode(), $workers))
                ->toBe([0, 0])
                ->and($results[0])->toContain('"status":409')
                ->and($results[1])->toBe('failure')
                ->and($superAdmin->fresh()->is_super_admin)->toBeTrue()
                ->and($candidate->fresh()->is_super_admin)->toBeFalse()
                ->and($demotionFailure->result)->toBe(AuditLogger::RESULT_FAILURE)
                ->and($demotionFailure->metadata)->toBe(['reason' => 'last_super_admin'])
                ->and($bootstrapFailure->result)->toBe(AuditLogger::RESULT_FAILURE)
                ->and($bootstrapFailure->metadata)->toBe(['reason' => 'super_admin_exists', 'granted' => false]);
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

    it('refuses to create a second super admin', function (): void {
        $first = User::factory()->create(['is_super_admin' => true]);
        $second = User::factory()->create();

        $this->artisan('envai:grant-super-admin', ['email' => $second->email])
            ->expectsOutput('A super admin already exists. The first super admin bootstrap has already been completed.')
            ->assertFailed();

        expect($first->fresh()->is_super_admin)->toBeTrue()
            ->and($second->fresh()->is_super_admin)->toBeFalse()
            ->and(AuditEvent::query()->sole()->result)->toBe('failure')
            ->and(AuditEvent::query()->sole()->metadata)->toBe([
                'reason' => 'super_admin_exists',
                'granted' => false,
            ]);
    });
});
