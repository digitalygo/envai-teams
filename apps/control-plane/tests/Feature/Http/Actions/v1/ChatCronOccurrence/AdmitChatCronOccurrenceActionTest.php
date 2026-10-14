<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use App\Models\Workspace;
use App\Services\ChatCron\ChatCronCanceller;
use Illuminate\Support\Facades\DB;
use Illuminate\Testing\TestResponse;
use Tests\Support\CronServiceRequest;

beforeEach(function (): void {
    config(['envai.crons.service_secret' => 'envai-cron-test-secret-0123456789abcdef']);
});

function admitCronOccurrence(User $user, array $occurrenceOverrides = [], array $cronOverrides = []): ChatCronOccurrence
{
    $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
    $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'user_id' => $user->getKey()]);
    $cron = ChatCron::factory()->forChat($chat)->create(['scheduled_count' => 1, ...$cronOverrides]);

    return ChatCronOccurrence::factory()->create(array_merge([
        'cron_id' => $cron->getKey(),
        'status' => 'dispatching',
        'prompt' => 'Wake up and report',
        'lease_token' => 'lease-token-1',
        'lease_expires_at' => now()->addMinutes(2),
    ], $occurrenceOverrides));
}

function admitCronCall(object $test, ChatCronOccurrence $occurrence, array $overrides = []): TestResponse
{
    return CronServiceRequest::controlPlane(
        $test,
        "/internal/v1/crons/occurrences/{$occurrence->getKey()}/admit",
        array_merge([
            'lease_token' => 'lease-token-1',
            'turn_id' => 'turn-1',
            'dispatch_mode' => 'turn_started',
        ], $overrides),
    );
}

describe('Admit Chat Cron Occurrence endpoint', function (): void {
    it('admits a leased dispatching occurrence with a stable turn receipt', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user);

        $response = admitCronCall($this, $occurrence);

        $response
            ->assertOk()
            ->assertJsonPath('data.outcome', 'admitted')
            ->assertJsonPath('data.status', 'admitted')
            ->assertJsonPath('data.turn_id', 'turn-1')
            ->assertJsonPath('data.dispatch_mode', 'turn_started')
            ->assertJsonPath('data.occurrence_id', $occurrence->getKey());

        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('admitted')
            ->and($occurrence->turn_id)->toBe('turn-1')
            ->and($occurrence->dispatch_mode->value)->toBe('turn_started')
            ->and($occurrence->lease_token)->toBeNull()
            ->and($occurrence->lease_expires_at)->toBeNull();
    });

    it('returns the prior receipt on repeats and never overwrites the admitted turn', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user);

        admitCronCall($this, $occurrence)->assertOk()->assertJsonPath('data.outcome', 'admitted');

        admitCronCall($this, $occurrence, [
            'lease_token' => 'another-lease',
            'turn_id' => 'turn-2',
            'dispatch_mode' => 'turn_injected',
        ])
            ->assertOk()
            ->assertJsonPath('data.outcome', 'already_admitted')
            ->assertJsonPath('data.turn_id', 'turn-1')
            ->assertJsonPath('data.dispatch_mode', 'turn_started');

        $occurrence->refresh();

        expect($occurrence->turn_id)->toBe('turn-1')
            ->and($occurrence->dispatch_mode->value)->toBe('turn_started');
    });

    it('treats a delivered receipt as already admitted', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user, [
            'status' => 'delivered',
            'prompt' => null,
            'lease_token' => null,
            'lease_expires_at' => null,
            'turn_id' => 'turn-done',
            'dispatch_mode' => 'turn_injected',
        ]);

        admitCronCall($this, $occurrence, ['lease_token' => 'stale'])
            ->assertOk()
            ->assertJsonPath('data.outcome', 'already_admitted')
            ->assertJsonPath('data.status', 'delivered')
            ->assertJsonPath('data.turn_id', 'turn-done');
    });

    it('serializes admission and cancellation so each order has one winner', function (): void {
        $user = User::factory()->create();
        $admissionWins = admitCronOccurrence($user);

        admitCronCall($this, $admissionWins)->assertOk();
        app(ChatCronCanceller::class)->cancel($admissionWins->cron);

        expect($admissionWins->fresh()->status->value)->toBe('admitted')
            ->and($admissionWins->cron->fresh()->status->value)->toBe('cancelled')
            ->and($admissionWins->cron->fresh()->delivery_count)->toBe(0);

        $cancellationWins = admitCronOccurrence($user, [], ['next_due_at' => now()->addDay()]);

        app(ChatCronCanceller::class)->cancel($cancellationWins->cron);
        admitCronCall($this, $cancellationWins)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_terminal');

        expect($cancellationWins->fresh()->status->value)->toBe('cancelled')
            ->and($cancellationWins->cron->fresh()->status->value)->toBe('cancelled')
            ->and($cancellationWins->cron->fresh()->delivery_count)->toBe(0);
    });

    it('locks admission scope in workspace, chat, cron and occurrence order', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user);

        DB::enableQueryLog();
        DB::flushQueryLog();

        admitCronCall($this, $occurrence)->assertOk();

        $lockedTables = collect(DB::getQueryLog())
            ->pluck('query')
            ->filter(static fn (string $query): bool => str_contains(strtolower($query), 'for update'))
            ->map(static function (string $query): string {
                preg_match('/from ["`]?([a-z_]+)["`]?/i', $query, $matches);

                return $matches[1] ?? '';
            })
            ->filter()
            ->values()
            ->all();

        $workspaceLock = array_search('workspaces', $lockedTables, true);
        $chatLock = array_search('chats', $lockedTables, true);
        $cronLock = array_search('chat_crons', $lockedTables, true);
        $occurrenceLock = array_search('chat_cron_occurrences', $lockedTables, true);

        expect($workspaceLock)->not->toBeFalse()
            ->and($chatLock)->toBeGreaterThan($workspaceLock)
            ->and($cronLock)->toBeGreaterThan($chatLock)
            ->and($occurrenceLock)->toBeGreaterThan($cronLock);

        DB::flushQueryLog();
        app(ChatCronCanceller::class)->cancel($occurrence->cron);

        $cancelTables = collect(DB::getQueryLog())
            ->pluck('query')
            ->filter(static fn (string $query): bool => str_contains(strtolower($query), 'for update'))
            ->map(static function (string $query): string {
                preg_match('/from ["`]?([a-z_]+)["`]?/i', $query, $matches);

                return $matches[1] ?? '';
            })
            ->filter()
            ->values()
            ->all();

        $cancelWorkspaceLock = array_search('workspaces', $cancelTables, true);
        $cancelChatLock = array_search('chats', $cancelTables, true);
        $cancelCronLock = array_search('chat_crons', $cancelTables, true);
        $cancelOccurrenceLock = array_search('chat_cron_occurrences', $cancelTables, true);

        expect($cancelWorkspaceLock)->not->toBeFalse()
            ->and($cancelChatLock)->toBeGreaterThan($cancelWorkspaceLock)
            ->and($cancelCronLock)->toBeGreaterThan($cancelChatLock)
            ->and($cancelOccurrenceLock)->toBeGreaterThan($cancelCronLock);
    });

    it('allows admitting a pending occurrence after until without a cutoff check', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user, ['scheduled_at' => now()->subHour()], [
            'until' => now()->subMinutes(30),
            'max_until' => now()->subMinutes(10),
        ]);

        admitCronCall($this, $occurrence)
            ->assertOk()
            ->assertJsonPath('data.outcome', 'admitted');
    });

    it('rejects invalid states and leases with conflict errors', function (): void {
        $user = User::factory()->create();

        $wrongLease = admitCronOccurrence($user);
        admitCronCall($this, $wrongLease, ['lease_token' => 'wrong'])
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_lease_invalid');

        $expired = admitCronOccurrence($user, ['lease_expires_at' => now()->subMinute()]);
        admitCronCall($this, $expired)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_lease_invalid');

        $pending = admitCronOccurrence($user, [
            'status' => 'pending',
            'lease_token' => null,
            'lease_expires_at' => null,
        ]);
        admitCronCall($this, $pending)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_terminal');

        $cancelled = admitCronOccurrence($user, [
            'status' => 'cancelled',
            'prompt' => null,
            'lease_token' => null,
            'lease_expires_at' => null,
        ]);
        admitCronCall($this, $cancelled)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_terminal');

        $failed = admitCronOccurrence($user, [
            'status' => 'failed',
            'prompt' => null,
            'lease_token' => null,
            'lease_expires_at' => null,
        ]);
        admitCronCall($this, $failed)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_terminal');

        $missing = new ChatCronOccurrence;
        $missing->id = 'occ_01j5abcdefghjkmnpqrstvwxyz';

        admitCronCall($this, $missing)
            ->assertNotFound()
            ->assertJsonPath('error.type', 'occurrence_not_found');
    });
});
