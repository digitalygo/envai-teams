<?php

declare(strict_types=1);

use App\Jobs\ChatCron\DeliverChatCronOccurrence;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use App\Services\ChatCron\ChatCronAdmitter;
use App\Services\ChatCron\ChatCronGuardService;
use App\Services\ChatCron\ChatCronOccurrenceTerminator;
use App\Services\ChatCron\ChatCronScanner;
use App\Services\ChatCron\CronDeliveryResult;
use App\Services\ChatCron\Enums\ChatCronDispatchMode;
use Carbon\CarbonImmutable;
use Illuminate\Database\Events\QueryExecuted;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Schema;
use Tests\Support\CronServiceTestFixtures;

beforeEach(function (): void {
    Queue::fake();
});

function scanDueCron(array $cronOverrides = []): ChatCron
{
    $user = User::factory()->create();
    $workspace = cronWorkspaceFor($user);
    $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
    $createdAt = $cronOverrides['created_at'] ?? now()->subHours(3)->format('Y-m-d H:i:s');

    return ChatCron::factory()->forChat($chat)->create(array_merge([
        'created_at' => $createdAt,
        'max_until' => CarbonImmutable::parse($createdAt)->addDays(30)->format('Y-m-d H:i:s'),
        'prompt' => 'Snapshot prompt',
        'interval_minutes' => 60,
        'repeat_count' => 3,
        'scheduled_count' => 0,
        'delivery_count' => 0,
        'next_due_at' => CarbonImmutable::parse($createdAt)->addMinutes(60)->format('Y-m-d H:i:s'),
        'status' => 'active',
    ], $cronOverrides));
}

function scanChatCrons(): void
{
    app(ChatCronScanner::class)->scan();
}

function mockScanCronTableState(array $presentTables): void
{
    foreach (['chat_crons', 'chat_cron_occurrences', 'chat_cron_guards'] as $table) {
        Schema::shouldReceive('hasTable')
            ->once()
            ->with($table)
            ->andReturn(in_array($table, $presentTables, true));
    }
}

describe('Scan due chat crons', function (): void {
    it('materializes every due slot with its original time, consumes the count and completes the cron', function (): void {
        config(['envai.crons.service_secret' => CronServiceTestFixtures::SECRET]);
        $this->travelTo(CarbonImmutable::parse('2026-06-01 12:00:00', 'UTC'));

        $cron = scanDueCron([
            'created_at' => '2026-06-01 09:00:00',
            'interval_minutes' => 60,
            'repeat_count' => 3,
        ]);

        $this->artisan('chat-crons:scan')->assertSuccessful();

        $occurrences = ChatCronOccurrence::query()->where('cron_id', $cron->getKey())->orderBy('scheduled_at')->get();

        expect($occurrences)->toHaveCount(3)
            ->and($occurrences->pluck('scheduled_at')->map->toIso8601String()->all())->toBe([
                '2026-06-01T10:00:00+00:00',
                '2026-06-01T11:00:00+00:00',
                '2026-06-01T12:00:00+00:00',
            ]);

        expect($occurrences->pluck('prompt')->unique()->all())->toBe(['Snapshot prompt'])
            ->and($occurrences->pluck('settings')->first()['interval_minutes'])->toBe(60)
            ->and($occurrences->pluck('settings')->first()['target_mode'])->toBe('same_chat');

        $cron->refresh();

        expect($cron->scheduled_count)->toBe(3)
            ->and($cron->status->value)->toBe('completed')
            ->and($cron->next_due_at)->toBeNull()
            ->and($cron->prompt)->toBe('');

        Queue::assertPushed(DeliverChatCronOccurrence::class, 3);
    });

    it('does nothing successfully before cron tables are installed', function (): void {
        mockScanCronTableState([]);
        Http::fake();

        $queries = [];
        DB::listen(function (QueryExecuted $query) use (&$queries): void {
            $queries[] = $query->sql;
        });

        $this->artisan('chat-crons:scan')->assertSuccessful();

        expect($queries)->toBeEmpty();
        Http::assertNothingSent();
    });

    it('fails closed when only some cron tables are installed', function (): void {
        mockScanCronTableState(['chat_crons']);
        Http::fake();

        $queries = [];
        DB::listen(function (QueryExecuted $query) use (&$queries): void {
            $queries[] = $query->sql;
        });

        $this->artisan('chat-crons:scan')
            ->assertExitCode(1)
            ->expectsOutputToContain('The chat cron schema is incomplete; scanning is disabled.')
            ->doesntExpectOutputToContain('select')
            ->doesntExpectOutputToContain('Snapshot prompt');

        expect($queries)->toBeEmpty();
        Http::assertNothingSent();
    });

    it('does not query or consume due crons without a valid service secret', function (?string $secret): void {
        $this->freezeTime();
        $cron = scanDueCron();
        config(['envai.crons.service_secret' => $secret]);
        mockScanCronTableState(['chat_crons', 'chat_cron_occurrences', 'chat_cron_guards']);
        Http::fake();

        $queries = [];
        DB::listen(function (QueryExecuted $query) use (&$queries): void {
            $queries[] = $query->sql;
        });

        $this->artisan('chat-crons:scan')->assertSuccessful();

        expect($queries)->toBeEmpty()
            ->and($cron->fresh()->scheduled_count)->toBe(0);
        Http::assertNothingSent();
    })->with([
        'missing' => [null],
        'whitespace-only' => [str_repeat(' ', 32)],
        'non-ASCII' => [str_repeat('é', 16)],
    ]);

    it('backfills in bounded batches without scheduling new dates past the horizon', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 12:00:00', 'UTC'));

        $cron = scanDueCron([
            'created_at' => '2026-06-01 10:20:00',
            'interval_minutes' => 1,
            'repeat_count' => 100,
            'next_due_at' => '2026-06-01 10:21:00',
        ]);

        scanChatCrons();

        $cron->refresh();

        expect($cron->scheduled_count)->toBe(50)
            ->and($cron->status->value)->toBe('active')
            ->and($cron->next_due_at->toIso8601String())->toBe('2026-06-01T11:11:00+00:00')
            ->and(ChatCronOccurrence::query()->count())->toBe(50);

        scanChatCrons();

        $cron->refresh();

        expect($cron->scheduled_count)->toBe(100)
            ->and($cron->status->value)->toBe('completed')
            ->and($cron->next_due_at)->toBeNull()
            ->and(ChatCronOccurrence::query()->count())->toBe(100);

        expect(CarbonImmutable::parse((string) ChatCronOccurrence::query()->max('scheduled_at'))->utc()->toIso8601String())
            ->toBe('2026-06-01T12:00:00+00:00');
    });

    it('stops at until and never materializes a future slot', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 12:00:00', 'UTC'));

        $cron = scanDueCron([
            'created_at' => '2026-06-01 09:00:00',
            'interval_minutes' => 60,
            'repeat_count' => 100,
            'until' => '2026-06-01 10:30:00',
        ]);

        scanChatCrons();

        $cron->refresh();

        expect(ChatCronOccurrence::query()->count())->toBe(1)
            ->and(ChatCronOccurrence::query()->first()->scheduled_at->toIso8601String())->toBe('2026-06-01T10:00:00+00:00')
            ->and($cron->scheduled_count)->toBe(1)
            ->and($cron->status->value)->toBe('completed')
            ->and($cron->next_due_at)->toBeNull();

        $future = scanDueCron([
            'created_at' => '2026-06-01 11:55:00',
            'next_due_at' => '2026-06-01 12:30:00',
        ]);

        scanChatCrons();

        expect(ChatCronOccurrence::query()->where('cron_id', $future->getKey())->count())->toBe(0)
            ->and($future->fresh()->scheduled_count)->toBe(0)
            ->and($future->fresh()->status->value)->toBe('active');
    });

    it('releases the origin guard when the schedule completes while occurrences are still pending', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 12:00:00', 'UTC'));

        $cron = scanDueCron([
            'created_at' => '2026-06-01 09:00:00',
            'repeat_count' => 1,
        ]);

        app(ChatCronGuardService::class)->protect($cron);

        scanChatCrons();

        expect($cron->fresh()->status->value)->toBe('completed')
            ->and(ChatCronGuard::query()->where('cron_id', $cron->getKey())->exists())->toBeTrue();

        $occurrence = ChatCronOccurrence::query()->where('cron_id', $cron->getKey())->firstOrFail();
        $occurrence->forceFill([
            'status' => 'dispatching',
            'lease_token' => 'lease-token',
            'lease_expires_at' => now()->addMinute(),
        ])->save();

        $workspace = $cron->workspace;
        $chat = $cron->originChat;
        cronRunningTurn($workspace, $chat, $cron->api_key_id, 'turn-1');
        $admitted = app(ChatCronAdmitter::class)->admit(
            $occurrence->fresh(),
            'lease-token',
            'turn-1',
            $cron->api_key_id,
            ChatCronDispatchMode::TurnStarted,
        );
        $receipt = $admitted->occurrence;
        $delivered = app(ChatCronOccurrenceTerminator::class)->deliver(
            $receipt,
            'lease-token',
            CronDeliveryResult::accepted([
                'status' => 'accepted',
                'occurrence_id' => $receipt->getKey(),
                'chat_id' => $cron->origin_chat_id,
                'turn_id' => 'turn-1',
                'dispatch_mode' => 'turn_started',
            ], 202),
        );

        expect($delivered)->toBeTrue()
            ->and(ChatCronGuard::query()->where('cron_id', $cron->getKey())->exists())->toBeFalse();
    });

    it('redispatches pending occurrences whose retry window is due', function (): void {
        $this->freezeTime();

        $cron = scanDueCron(['next_due_at' => now()->addDay()]);

        $due = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->subMinutes(5),
            'status' => 'pending',
            'attempts' => 1,
            'retry_at' => now()->subSecond(),
        ]);
        $waiting = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->subMinutes(4),
            'status' => 'pending',
            'attempts' => 1,
            'retry_at' => now()->addMinute(),
        ]);

        scanChatCrons();

        Queue::assertPushed(
            DeliverChatCronOccurrence::class,
            fn (DeliverChatCronOccurrence $job): bool => $job->occurrenceId === $due->getKey(),
        );
        Queue::assertNotPushed(
            DeliverChatCronOccurrence::class,
            fn (DeliverChatCronOccurrence $job): bool => $job->occurrenceId === $waiting->getKey(),
        );
    });

    it('recovers expired dispatch claims and fails exhausted ones', function (): void {
        $this->freezeTime();

        $cron = scanDueCron(['next_due_at' => now()->addDay()]);

        $stale = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->subMinutes(5),
            'status' => 'dispatching',
            'attempts' => 1,
            'lease_token' => 'stale-lease',
            'lease_expires_at' => now()->subMinute(),
        ]);
        $exhausted = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->subMinutes(4),
            'status' => 'dispatching',
            'attempts' => 4,
            'prompt' => 'Attempted',
            'lease_token' => 'exhausted-lease',
            'lease_expires_at' => now()->subMinute(),
        ]);

        scanChatCrons();

        $stale->refresh();
        $exhausted->refresh();

        expect($stale->status->value)->toBe('pending')
            ->and($stale->attempts)->toBe(1)
            ->and($stale->lease_token)->toBeNull()
            ->and($exhausted->status->value)->toBe('failed')
            ->and($exhausted->last_error_code)->toBe('delivery_attempts_exhausted')
            ->and($exhausted->prompt)->toBeNull();

        Queue::assertPushed(
            DeliverChatCronOccurrence::class,
            fn (DeliverChatCronOccurrence $job): bool => $job->occurrenceId === $stale->getKey(),
        );
    });

    it('finalizes unconfirmed admissions to a terminal failure without replaying', function (): void {
        $this->freezeTime();

        $cron = scanDueCron(['next_due_at' => now()->addDay()]);

        $unconfirmed = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'execution_api_key_id' => $cron->api_key_id,
            'scheduled_at' => now()->subMinutes(30),
            'status' => 'admitted',
            'prompt' => 'Admitted but unconfirmed',
            'turn_id' => 'turn-lost',
            'dispatch_mode' => 'turn_started',
        ]);
        $freshAdmission = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'execution_api_key_id' => $cron->api_key_id,
            'scheduled_at' => now()->subMinutes(1),
            'status' => 'admitted',
            'prompt' => 'Recent',
            'turn_id' => 'turn-fresh',
            'dispatch_mode' => 'turn_started',
        ]);

        DB::table('chat_cron_occurrences')->where('id', $unconfirmed->getKey())->update(['updated_at' => now()->subMinutes(10)]);
        DB::table('chat_cron_occurrences')->where('id', $freshAdmission->getKey())->update(['updated_at' => now()->subSeconds(60)]);

        scanChatCrons();

        $unconfirmed->refresh();
        $freshAdmission->refresh();

        expect($unconfirmed->status->value)->toBe('failed')
            ->and($unconfirmed->last_error_code)->toBe('admission_unconfirmed')
            ->and($unconfirmed->prompt)->toBeNull()
            ->and($unconfirmed->turn_id)->toBe('turn-lost')
            ->and($freshAdmission->status->value)->toBe('admitted');

        Queue::assertNotPushed(DeliverChatCronOccurrence::class);
    });

    it('keeps materializing later slots after a permanent delivery failure', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 12:00:00', 'UTC'));

        $cron = scanDueCron([
            'created_at' => '2026-06-01 09:00:00',
            'interval_minutes' => 60,
            'repeat_count' => 4,
        ]);

        ChatCronOccurrence::factory()->failed()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => '2026-06-01 10:00:00',
            'prompt' => null,
            'attempts' => 4,
            'last_error_code' => 'delivery_rejected',
        ]);

        scanChatCrons();

        $cron->refresh();

        expect($cron->scheduled_count)->toBe(3)
            ->and($cron->status->value)->toBe('active')
            ->and($cron->next_due_at->toIso8601String())->toBe('2026-06-01T13:00:00+00:00')
            ->and(ChatCronOccurrence::query()->where('status', 'pending')->count())->toBe(2);
    });

    it('prunes only terminal occurrence metadata past the retention window', function (): void {
        $this->freezeTime();

        $cron = scanDueCron(['next_due_at' => now()->addDay()]);

        $old = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->subDays(40),
            'prompt' => null,
        ]);
        $recent = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->subDay(),
            'prompt' => null,
        ]);

        DB::table('chat_cron_occurrences')->where('id', $old->getKey())->update(['updated_at' => now()->subDays(40)]);
        DB::table('chat_cron_occurrences')->where('id', $recent->getKey())->update(['updated_at' => now()->subDay()]);

        scanChatCrons();

        expect(ChatCronOccurrence::query()->find($old->getKey()))->toBeNull()
            ->and(ChatCronOccurrence::query()->find($recent->getKey()))->not->toBeNull();
    });
});
