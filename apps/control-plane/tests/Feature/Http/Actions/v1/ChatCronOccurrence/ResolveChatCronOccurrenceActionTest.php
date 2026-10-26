<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use App\Models\Workspace;
use Illuminate\Testing\TestResponse;
use Tests\Support\CronServiceRequest;

beforeEach(function (): void {
    config(['envai.crons.service_secret' => 'envai-cron-test-secret-0123456789abcdef']);
});

function resolveCronOccurrence(User $user, string $mode = 'same_chat', array $occurrenceOverrides = [], array $cronOverrides = []): array
{
    $workspace = cronWorkspaceFor($user);
    $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
    $cron = ChatCron::factory()->forChat($chat)->create(array_merge(['mode' => $mode, 'scheduled_count' => 1], $cronOverrides));
    $occurrenceAttributes = array_merge([
        'cron_id' => $cron->getKey(),
        'status' => 'dispatching',
        'prompt' => 'Wake up and report',
        'lease_token' => 'lease-token-1',
        'lease_expires_at' => now()->addMinutes(2),
    ], $occurrenceOverrides);

    if (in_array($occurrenceAttributes['status'], ['admitted', 'delivered'], true)) {
        $occurrenceAttributes['execution_api_key_id'] ??= $cron->api_key_id;
    }

    $occurrence = ChatCronOccurrence::factory()->create($occurrenceAttributes);

    return [$cron, $occurrence, $chat, $workspace];
}

function resolveCronCall(object $test, ChatCronOccurrence $occurrence, string $lease = 'lease-token-1'): TestResponse
{
    return CronServiceRequest::controlPlane(
        $test,
        "/internal/v1/crons/occurrences/{$occurrence->getKey()}/resolve",
        ['lease_token' => $lease],
    );
}

describe('Resolve Chat Cron Occurrence endpoint', function (): void {
    it('returns the stored scope and prompt for a leased same chat occurrence', function (): void {
        $user = User::factory()->create();
        [$cron, $occurrence, $chat, $workspace] = resolveCronOccurrence($user);

        $response = resolveCronCall($this, $occurrence);

        $response
            ->assertOk()
            ->assertJsonPath('data.occurrence_id', $occurrence->getKey())
            ->assertJsonPath('data.cron_id', $cron->getKey())
            ->assertJsonPath('data.project_id', $cron->project_id)
            ->assertJsonPath('data.api_key_id', $cron->api_key_id)
            ->assertJsonPath('data.execution_api_key_id', null)
            ->assertJsonPath('data.workspace_id', $workspace->getKey())
            ->assertJsonPath('data.origin_chat_id', $chat->getKey())
            ->assertJsonPath('data.chat_id', $chat->getKey())
            ->assertJsonPath('data.team_id', $chat->team_id)
            ->assertJsonPath('data.prompt', 'Wake up and report')
            ->assertJsonPath('data.target_mode', 'same_chat')
            ->assertJsonPath('data.status', 'dispatching')
            ->assertJsonPath('data.turn_id', null)
            ->assertJsonPath('data.dispatch_mode', null)
            ->assertJsonStructure(['data' => [
                'occurrence_id',
                'cron_id',
                'project_id',
                'api_key_id',
                'execution_api_key_id',
                'workspace_id',
                'origin_chat_id',
                'chat_id',
                'team_id',
                'prompt',
                'scheduled_at',
                'target_mode',
                'status',
                'turn_id',
                'dispatch_mode',
            ]]);
    });

    it('keeps a same chat occurrence snapshot after the cron mode and prompt change', function (): void {
        $user = User::factory()->create();
        [$cron, $occurrence, $origin, $workspace] = resolveCronOccurrence($user, 'same_chat');

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['target_mode' => 'new_chat', 'prompt' => 'Future prompt'],
        )->assertOk();

        $response = resolveCronCall($this, $occurrence);

        $response
            ->assertOk()
            ->assertJsonPath('data.chat_id', $origin->getKey())
            ->assertJsonPath('data.target_mode', 'same_chat')
            ->assertJsonPath('data.prompt', 'Wake up and report');

        expect($occurrence->fresh()->destination_chat_id)->toBeNull();
        expect(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(1);
    });

    it('keeps a new chat occurrence snapshot and reuses its destination after the cron changes', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        [$cron, $occurrence, $origin, $workspace] = resolveCronOccurrence($user, 'new_chat');

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['target_mode' => 'same_chat', 'prompt' => 'Future prompt'],
        )->assertOk();

        $first = resolveCronCall($this, $occurrence)->assertOk();
        $destinationId = $first->json('data.chat_id');
        $second = resolveCronCall($this, $occurrence)->assertOk();

        $first
            ->assertJsonPath('data.target_mode', 'new_chat')
            ->assertJsonPath('data.prompt', 'Wake up and report');
        $second
            ->assertJsonPath('data.chat_id', $destinationId)
            ->assertJsonPath('data.target_mode', 'new_chat')
            ->assertJsonPath('data.prompt', 'Wake up and report');

        expect($destinationId)->not->toBe($origin->getKey())
            ->and($occurrence->fresh()->destination_chat_id)->toBe($destinationId)
            ->and(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(2);
    });

    it('fails closed when an occurrence target mode snapshot is malformed', function (): void {
        $user = User::factory()->create();
        [, $occurrence, , $workspace] = resolveCronOccurrence($user, 'new_chat', [
            'settings' => ['interval_minutes' => 60, 'daily_at' => null, 'timezone' => null, 'start_at' => null, 'target_mode' => 'unknown', 'repeat_count' => 10, 'until' => null],
        ]);

        resolveCronCall($this, $occurrence)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_settings_invalid');

        expect(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(1)
            ->and($occurrence->fresh()->destination_chat_id)->toBeNull();
    });

    it('requires an active origin key before resolving a new delivery', function (): void {
        $user = User::factory()->create();
        [$cron, $occurrence, , $workspace] = resolveCronOccurrence($user, 'new_chat');
        $cron->apiKey->forceFill(['revoked_at' => now()])->save();

        resolveCronCall($this, $occurrence)
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'cron_scope_denied');

        expect($occurrence->fresh()->destination_chat_id)->toBeNull()
            ->and(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(1);
    });

    it('reconciles an admitted receipt after origin key revocation without reopening work', function (): void {
        $user = User::factory()->create();
        [$cron, $occurrence] = resolveCronOccurrence($user);
        $occurrence->forceFill([
            'status' => 'admitted',
            'execution_api_key_id' => $cron->api_key_id,
            'turn_id' => 'turn-reconcile',
            'dispatch_mode' => 'turn_started',
        ])->save();
        $cron->apiKey->forceFill(['revoked_at' => now()])->save();

        resolveCronCall($this, $occurrence, 'expired-lease')
            ->assertOk()
            ->assertJsonPath('data.status', 'admitted')
            ->assertJsonPath('data.turn_id', 'turn-reconcile')
            ->assertJsonPath('data.api_key_id', $cron->api_key_id)
            ->assertJsonPath('data.execution_api_key_id', $cron->api_key_id);
    });

    it('creates a single destination chat for a new chat occurrence and protects it', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        [$cron, $occurrence, $chat, $workspace] = resolveCronOccurrence($user, 'new_chat');

        $first = resolveCronCall($this, $occurrence)->assertOk();
        $destinationId = $first->json('data.chat_id');

        expect($destinationId)->not->toBe($chat->getKey());

        $second = resolveCronCall($this, $occurrence)->assertOk();

        expect($second->json('data.chat_id'))->toBe($destinationId)
            ->and(Chat::query()->where('workspace_id', $workspace->getKey())->count())->toBe(2)
            ->and($occurrence->fresh()->destination_chat_id)->toBe($destinationId);

        $destination = Chat::query()->findOrFail($destinationId);

        expect($destination->workspace_id)->toBe($workspace->getKey())
            ->and($destination->project_id)->toBe($cron->project_id)
            ->and($destination->team_id)->toBe($chat->team_id);

        expect(ChatCronGuard::query()
            ->where('cron_id', $cron->getKey())
            ->where('protected_chat_id', $destinationId)
            ->exists())->toBeTrue();
    });

    it('reuses admitted and delivered receipts regardless of the old lease', function (string $status): void {
        $user = User::factory()->create();
        [$cron, $occurrence] = resolveCronOccurrence($user, 'same_chat', [
            'status' => $status,
            'lease_token' => null,
            'lease_expires_at' => null,
            'turn_id' => 'turn-receipt',
            'dispatch_mode' => 'turn_injected',
            'prompt' => $status === 'delivered' ? null : 'Kept',
        ]);

        $response = resolveCronCall($this, $occurrence, 'no-longer-valid');

        $response
            ->assertOk()
            ->assertJsonPath('data.status', $status)
            ->assertJsonPath('data.turn_id', 'turn-receipt')
            ->assertJsonPath('data.dispatch_mode', 'turn_injected')
            ->assertJsonPath('data.chat_id', $cron->origin_chat_id);
    })->with(['admitted', 'delivered']);

    it('allows a pending occurrence to drain after until', function (): void {
        $user = User::factory()->create();
        [$cron, $occurrence] = resolveCronOccurrence($user, 'same_chat', [
            'scheduled_at' => now()->subHour(),
        ], [
            'until' => now()->subMinutes(30),
            'max_until' => now()->subMinutes(10),
        ]);

        resolveCronCall($this, $occurrence)
            ->assertOk()
            ->assertJsonPath('data.status', 'dispatching');
    });

    it('rejects invalid leases, non dispatching states and foreign destinations', function (): void {
        $user = User::factory()->create();
        [, $occurrence] = resolveCronOccurrence($user);

        resolveCronCall($this, $occurrence, 'wrong-lease')
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_lease_invalid');

        resolveCronCall($this, $occurrence)
            ->assertOk();

        $expired = ChatCronOccurrence::factory()->create([
            'cron_id' => $occurrence->cron_id,
            'scheduled_at' => now()->addMinutes(5),
            'status' => 'dispatching',
            'lease_token' => 'expired-lease',
            'lease_expires_at' => now()->subMinute(),
        ]);

        resolveCronCall($this, $expired, 'expired-lease')
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_lease_invalid');

        $pending = ChatCronOccurrence::factory()->create([
            'cron_id' => $occurrence->cron_id,
            'scheduled_at' => now()->addMinutes(10),
            'status' => 'pending',
            'lease_token' => null,
            'lease_expires_at' => null,
        ]);

        resolveCronCall($this, $pending)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_not_dispatching');

        $cancelled = ChatCronOccurrence::factory()->cancelled()->create([
            'cron_id' => $occurrence->cron_id,
            'scheduled_at' => now()->addMinutes(15),
            'prompt' => null,
        ]);

        resolveCronCall($this, $cancelled)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_not_dispatching');

        $missing = new ChatCronOccurrence;
        $missing->id = 'occ_01j5abcdefghjkmnpqrstvwxyz';

        resolveCronCall($this, $missing)
            ->assertNotFound()
            ->assertJsonPath('error.type', 'occurrence_not_found');
    });

    it('fails closed on a cross tenant destination chat', function (): void {
        $user = User::factory()->create();
        [, $occurrence, , $workspace] = resolveCronOccurrence($user, 'new_chat');

        $foreignWorkspace = Workspace::factory()->create(['project_id' => $workspace->project_id]);
        $foreignChat = Chat::factory()->create([
            'workspace_id' => $foreignWorkspace->getKey(),
            'project_id' => $workspace->project_id,
        ]);

        $occurrence->forceFill(['destination_chat_id' => $foreignChat->getKey()])->save();

        resolveCronCall($this, $occurrence)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'occurrence_destination_conflict');
    });
});
