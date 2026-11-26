<?php

declare(strict_types=1);

use App\Models\AiUsageScope;
use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use App\Services\ChatCron\ChatCronCanceller;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Illuminate\Testing\TestResponse;
use Tests\Support\CronServiceRequest;

beforeEach(function (): void {
    config(['envai.crons.service_secret' => 'envai-cron-test-secret-0123456789abcdef']);
});

function admitCronOccurrence(User $user, array $occurrenceOverrides = [], array $cronOverrides = []): ChatCronOccurrence
{
    $workspace = cronWorkspaceFor($user);
    $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
    $cron = ChatCron::factory()->forChat($chat)->create(['scheduled_count' => 1, ...$cronOverrides]);
    $admissionTurnId = (string) ($occurrenceOverrides['admission_turn_id'] ?? 'turn_'.Str::ulid());
    $createRunningTurn = ! ($occurrenceOverrides['skip_running_turn'] ?? false);
    unset($occurrenceOverrides['admission_turn_id'], $occurrenceOverrides['skip_running_turn']);
    $occurrenceAttributes = array_merge([
        'cron_id' => $cron->getKey(),
        'status' => 'dispatching',
        'prompt' => 'Wake up and report',
        'lease_token' => 'lease-token-1',
        'lease_expires_at' => now()->addMinutes(2),
    ], $occurrenceOverrides);

    if (in_array($occurrenceAttributes['status'], ['admitted', 'delivered'], true)) {
        $occurrenceAttributes['execution_api_key_id'] ??= $cron->api_key_id;
    } elseif ($occurrenceAttributes['status'] === 'dispatching' && $createRunningTurn) {
        cronRunningTurn($workspace, $chat, $cron->api_key_id, (string) ($occurrenceAttributes['turn_id'] ?? $admissionTurnId));
    }

    $occurrence = ChatCronOccurrence::factory()->create($occurrenceAttributes);
    $occurrence->setAttribute('admission_turn_id', $admissionTurnId);

    return $occurrence;
}

function admitCronCall(object $test, ChatCronOccurrence $occurrence, array $overrides = []): TestResponse
{
    return CronServiceRequest::controlPlane(
        $test,
        "/internal/v1/crons/occurrences/{$occurrence->getKey()}/admit",
        array_merge([
            'lease_token' => 'lease-token-1',
            'turn_id' => $occurrence->getAttribute('admission_turn_id') ?? 'turn-1',
            'execution_api_key_id' => $occurrence->execution_api_key_id ?? $occurrence->cron?->api_key_id,
            'dispatch_mode' => 'turn_started',
        ], $overrides),
    );
}

function admitCronLockEvents(): array
{
    return collect(DB::getQueryLog())
        ->pluck('query')
        ->map(static function (string $query): ?array {
            $normalized = strtolower($query);

            if (str_contains($normalized, 'pg_advisory_xact_lock_shared')) {
                return ['workspace_content', 'shared_advisory'];
            }

            if (preg_match('/\bfor (share|update)\b/', $normalized, $modes) !== 1) {
                return null;
            }

            preg_match('/\bfrom\s+"?([a-z_]+)"?/', $normalized, $tables);

            return [$tables[1] ?? '', $modes[1]];
        })
        ->filter()
        ->values()
        ->all();
}

function admitCronOccurrenceAndWriteIndexes(): array
{
    $queries = collect(DB::getQueryLog())->pluck('query');

    return [
        $queries->search(static fn (string $query): bool => str_contains(strtolower($query), 'for update')
            && str_contains(strtolower($query), 'from "chat_cron_occurrences"')),
        $queries->search(static fn (string $query): bool => preg_match('/^(update|insert|delete)\b/', strtolower(ltrim($query))) === 1),
    ];
}

function admitCronExclusivelyLockedTables(array $lockEvents): array
{
    return collect($lockEvents)
        ->filter(static fn (array $event): bool => $event[1] === 'update')
        ->pluck(0)
        ->unique()
        ->values()
        ->all();
}

describe('Admit Chat Cron Occurrence endpoint', function (): void {
    it('admits a leased dispatching occurrence with a stable turn receipt', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user, ['admission_turn_id' => 'turn-1']);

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
        $occurrence = admitCronOccurrence($user, ['admission_turn_id' => 'turn-1']);

        admitCronCall($this, $occurrence)->assertOk()->assertJsonPath('data.outcome', 'admitted');

        $otherKey = ApiKey::factory()->create(['project_id' => $occurrence->cron->project_id]);
        $occurrence->cron->apiKey->forceFill(['revoked_at' => now()])->save();

        admitCronCall($this, $occurrence, [
            'lease_token' => 'another-lease',
            'turn_id' => 'turn-2',
            'execution_api_key_id' => $otherKey->getKey(),
            'dispatch_mode' => 'turn_injected',
        ])
            ->assertOk()
            ->assertJsonPath('data.outcome', 'already_admitted')
            ->assertJsonPath('data.turn_id', 'turn-1')
            ->assertJsonPath('data.dispatch_mode', 'turn_started')
            ->assertJsonPath('data.execution_api_key_id', $occurrence->cron->api_key_id);

        $occurrence->refresh();

        expect($occurrence->turn_id)->toBe('turn-1')
            ->and($occurrence->dispatch_mode->value)->toBe('turn_started');
    });

    it('uses a running turn key for injected work without changing origin attribution', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user, ['admission_turn_id' => 'turn-injected', 'skip_running_turn' => true]);
        $cron = $occurrence->cron;
        $workspace = $cron->workspace;
        $chat = $cron->originChat;
        $executionKey = ApiKey::factory()->create(['project_id' => $cron->project_id]);
        cronRunningTurn($workspace, $chat, $executionKey->getKey(), 'turn-injected');

        admitCronCall($this, $occurrence, [
            'turn_id' => 'turn-injected',
            'execution_api_key_id' => $executionKey->getKey(),
            'dispatch_mode' => 'turn_injected',
        ])
            ->assertOk()
            ->assertJsonPath('data.outcome', 'admitted')
            ->assertJsonPath('data.api_key_id', $cron->api_key_id)
            ->assertJsonPath('data.execution_api_key_id', $executionKey->getKey());

        expect($occurrence->fresh()->api_key_id)->toBe($cron->api_key_id)
            ->and($occurrence->fresh()->execution_api_key_id)->toBe($executionKey->getKey());
    });

    it('denies an injected turn without a running execution journal', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user, ['admission_turn_id' => 'turn-orphan', 'skip_running_turn' => true]);
        $executionKey = ApiKey::factory()->create(['project_id' => $occurrence->cron->project_id]);

        admitCronCall($this, $occurrence, [
            'turn_id' => 'turn-orphan',
            'execution_api_key_id' => $executionKey->getKey(),
            'dispatch_mode' => 'turn_injected',
        ])
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'cron_scope_denied');

        expect($occurrence->fresh()->status->value)->toBe('dispatching')
            ->and($occurrence->fresh()->execution_api_key_id)->toBeNull();
    });

    it('denies an injected turn without an open usage scope', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user, ['admission_turn_id' => 'turn-no-usage', 'skip_running_turn' => true]);
        $cron = $occurrence->cron;
        $executionKey = ApiKey::factory()->create(['project_id' => $cron->project_id]);
        cronRunningTurn($cron->workspace, $cron->originChat, $executionKey->getKey(), 'turn-no-usage');

        AiUsageScope::query()
            ->where('origin_type', 'turn')
            ->where('origin_id', 'turn-no-usage')
            ->delete();

        admitCronCall($this, $occurrence, [
            'turn_id' => 'turn-no-usage',
            'execution_api_key_id' => $executionKey->getKey(),
            'dispatch_mode' => 'turn_injected',
        ])
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'cron_scope_denied');

        expect($occurrence->fresh()->status->value)->toBe('dispatching')
            ->and($occurrence->fresh()->execution_api_key_id)->toBeNull();
    });

    it('denies an injected turn whose journal lease expired', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user, ['admission_turn_id' => 'turn-stale-lease', 'skip_running_turn' => true]);
        $cron = $occurrence->cron;
        $executionKey = ApiKey::factory()->create(['project_id' => $cron->project_id]);
        cronRunningTurn($cron->workspace, $cron->originChat, $executionKey->getKey(), 'turn-stale-lease');

        DB::table('execution_turn_journal')
            ->where('turn_id', 'turn-stale-lease')
            ->update(['lease_expires_at' => now()->subMinute()]);

        admitCronCall($this, $occurrence, [
            'turn_id' => 'turn-stale-lease',
            'execution_api_key_id' => $executionKey->getKey(),
            'dispatch_mode' => 'turn_injected',
        ])
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'cron_scope_denied');

        expect($occurrence->fresh()->status->value)->toBe('dispatching')
            ->and($occurrence->fresh()->execution_api_key_id)->toBeNull();
    });

    it('requires new turns to use the origin key', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user);
        $otherKey = ApiKey::factory()->create(['project_id' => $occurrence->cron->project_id]);

        admitCronCall($this, $occurrence, ['execution_api_key_id' => $otherKey->getKey()])
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_execution_key_conflict');

        expect($occurrence->fresh()->status->value)->toBe('dispatching')
            ->and($occurrence->fresh()->execution_api_key_id)->toBeNull();
    });

    it('admits a new idle turn without an execution journal or usage scope', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user, ['admission_turn_id' => 'turn-fresh', 'skip_running_turn' => true]);
        $cron = $occurrence->cron;

        expect(DB::table('execution_turn_journal')->where('turn_id', 'turn-fresh')->exists())->toBeFalse()
            ->and(AiUsageScope::query()->where('origin_id', 'turn-fresh')->exists())->toBeFalse();

        admitCronCall($this, $occurrence)
            ->assertOk()
            ->assertJsonPath('data.outcome', 'admitted')
            ->assertJsonPath('data.status', 'admitted')
            ->assertJsonPath('data.turn_id', 'turn-fresh')
            ->assertJsonPath('data.dispatch_mode', 'turn_started')
            ->assertJsonPath('data.api_key_id', $cron->api_key_id)
            ->assertJsonPath('data.execution_api_key_id', $cron->api_key_id)
            ->assertJsonPath('data.occurrence_id', $occurrence->getKey());

        $occurrence->refresh();

        expect($occurrence->status->value)->toBe('admitted')
            ->and($occurrence->turn_id)->toBe('turn-fresh')
            ->and($occurrence->dispatch_mode->value)->toBe('turn_started')
            ->and($occurrence->execution_api_key_id)->toBe($cron->api_key_id)
            ->and(DB::table('execution_turn_journal')->where('turn_id', 'turn-fresh')->exists())->toBeFalse()
            ->and(AiUsageScope::query()->where('origin_id', 'turn-fresh')->exists())->toBeFalse();
    });

    it('denies a new turn when the origin key is revoked', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user, ['admission_turn_id' => 'turn-revoked', 'skip_running_turn' => true]);
        $occurrence->cron->apiKey->forceFill(['revoked_at' => now()])->save();

        admitCronCall($this, $occurrence)
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'cron_scope_denied');

        expect($occurrence->fresh()->status->value)->toBe('dispatching')
            ->and($occurrence->fresh()->execution_api_key_id)->toBeNull();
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

        $cancellationWins = admitCronOccurrence($user, ['admission_turn_id' => 'turn-cancelled'], ['next_due_at' => now()->addDay()]);

        app(ChatCronCanceller::class)->cancel($cancellationWins->cron);
        admitCronCall($this, $cancellationWins)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_terminal');

        expect($cancellationWins->fresh()->status->value)->toBe('cancelled')
            ->and($cancellationWins->cron->fresh()->status->value)->toBe('cancelled')
            ->and($cancellationWins->cron->fresh()->delivery_count)->toBe(0);
    });

    it('locks the shared tenant scope before the workspace, chat, cron and occurrence row locks and writes', function (): void {
        $user = User::factory()->create();
        $occurrence = admitCronOccurrence($user);

        $sharedScope = [
            ['projects', 'share'],
            ['api_keys', 'share'],
            ['workspaces', 'share'],
            ['chats', 'share'],
            ['teams', 'share'],
            ['workspace_content', 'shared_advisory'],
        ];

        DB::enableQueryLog();
        DB::flushQueryLog();

        admitCronCall($this, $occurrence)->assertOk();

        $admissionLocks = admitCronLockEvents();
        [$admissionOccurrenceLock, $admissionFirstWrite] = admitCronOccurrenceAndWriteIndexes();

        expect(array_slice($admissionLocks, 0, count($sharedScope)))->toBe($sharedScope)
            ->and(admitCronExclusivelyLockedTables($admissionLocks))->toBe(['chats', 'chat_crons', 'chat_cron_occurrences'])
            ->and($admissionOccurrenceLock)->not->toBeFalse()
            ->and($admissionFirstWrite)->not->toBeFalse()
            ->and($admissionFirstWrite)->toBeGreaterThan($admissionOccurrenceLock);

        DB::flushQueryLog();
        app(ChatCronCanceller::class)->cancel($occurrence->cron);

        $cancellationLocks = admitCronLockEvents();
        [$cancellationOccurrenceLock, $cancellationFirstWrite] = admitCronOccurrenceAndWriteIndexes();

        expect(array_slice($cancellationLocks, 0, count($sharedScope)))->toBe($sharedScope)
            ->and(admitCronExclusivelyLockedTables($cancellationLocks))->toBe(['chats', 'chat_crons', 'chat_cron_occurrences'])
            ->and($cancellationOccurrenceLock)->not->toBeFalse()
            ->and($cancellationFirstWrite)->not->toBeFalse()
            ->and($cancellationFirstWrite)->toBeGreaterThan($cancellationOccurrenceLock);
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

        admitCronCall($this, $missing, ['execution_api_key_id' => 'occ-missing-key'])
            ->assertNotFound()
            ->assertJsonPath('error.type', 'occurrence_not_found');
    });
});
