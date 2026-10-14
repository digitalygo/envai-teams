<?php

declare(strict_types=1);

use App\Models\AgentDefinition;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use App\Services\ChatCron\CronServiceSignature;
use Illuminate\Support\Facades\DB;
use Illuminate\Testing\TestResponse;
use Tests\Support\CronServiceRequest;

beforeEach(function (): void {
    config(['envai.crons.service_secret' => 'envai-cron-test-secret-0123456789abcdef']);
});

function toolCronActor(User $user, array $overrides = []): array
{
    $agent = AgentDefinition::factory()->create([
        'user_id' => $user->getKey(),
        'mode' => 'primary',
        'tools_enabled' => [['name' => 'cron']],
        'permissions' => $overrides['permissions'] ?? [],
        'name' => 'Primary '.uniqid(),
    ]);
    $team = Team::factory()->create([
        'user_id' => $user->getKey(),
        'orchestrator_id' => $agent->getKey(),
    ]);
    $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
    $chat = Chat::factory()->create([
        'workspace_id' => $workspace->getKey(),
        'user_id' => $user->getKey(),
        'team_id' => $team->getKey(),
    ]);

    return [$agent, $team, $workspace, $chat];
}

function toolCronAttachMember(Team $team, AgentDefinition $agent, int $position): void
{
    DB::table('team_agents')->insert([
        'team_id' => $team->getKey(),
        'user_id' => $team->user_id,
        'agent_definition_id' => $agent->getKey(),
        'position' => $position,
        'role' => 'worker',
        'created_at' => now(),
        'updated_at' => now(),
    ]);
}

function toolCronPayload(array $actor, array $args, string $turnId = 'turn-1', string $callId = 'tc_call_1'): array
{
    [$agent, $team, $workspace, $chat] = $actor;

    return [
        'user_id' => $workspace->user_id,
        'workspace_id' => $workspace->getKey(),
        'origin_chat_id' => $chat->getKey(),
        'agent_id' => $agent->getKey(),
        'turn_id' => $turnId,
        'call_id' => $callId,
        'args' => $args,
    ];
}

describe('Tool Chat Cron endpoint', function (): void {
    it('creates a cron owned by the runtime scope and protects the origin chat', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        $actor = toolCronActor($user);

        $response = CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', toolCronPayload($actor, [
            'action' => 'create',
            'prompt' => 'Send the standup summary',
            'target_mode' => 'new_chat',
            'interval_minutes' => 60,
            'repeat_count' => 5,
        ]));

        $response
            ->assertOk()
            ->assertJsonPath('data.target_mode', 'new_chat')
            ->assertJsonPath('data.prompt', 'Send the standup summary')
            ->assertJsonPath('data.interval_minutes', 60)
            ->assertJsonPath('data.repeat_count', 5)
            ->assertJsonPath('data.status', 'active')
            ->assertJsonPath('data.next_due_at', now()->addHour()->toIso8601String())
            ->assertJsonMissingPath('data.user_id');

        $cron = ChatCron::query()->firstOrFail();

        expect($cron->user_id)->toBe($user->getKey())
            ->and($cron->workspace_id)->toBe($actor[2]->getKey())
            ->and($cron->origin_chat_id)->toBe($actor[3]->getKey())
            ->and($cron->team_id)->toBe($actor[1]->getKey())
            ->and($cron->turn_id)->toBe('turn-1')
            ->and($cron->call_id)->toBe('tc_call_1')
            ->and(ChatCronGuard::query()->where('cron_id', $cron->getKey())->where('protected_chat_id', $actor[3]->getKey())->exists())->toBeTrue();
    });

    it('creates a cron with an unchanged multiline Unicode prompt', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        $actor = toolCronActor($user);
        $prompt = "Résumé 東京\nMorning check";

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', toolCronPayload($actor, [
            'action' => 'create',
            'prompt' => $prompt,
            'interval_minutes' => 60,
            'repeat_count' => 1,
        ]))
            ->assertOk()
            ->assertJsonPath('data.prompt', $prompt);

        expect(ChatCron::query()->firstOrFail()->prompt)->toBe($prompt);
    });

    it('defaults the target mode to same chat and returns the original cron on an identical retry', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        $actor = toolCronActor($user);
        $payload = toolCronPayload($actor, [
            'action' => 'create',
            'prompt' => 'Ping',
            'daily_at' => '08:00',
            'timezone' => 'Europe/Rome',
            'repeat_count' => 3,
        ]);

        $first = CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $payload)->assertOk();
        $second = CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $payload)->assertOk();

        expect($first->json('data.id'))->toBe($second->json('data.id'))
            ->and($second->json('data.target_mode'))->toBe('same_chat')
            ->and(ChatCron::query()->count())->toBe(1);
    });

    it('rejects the same call key with a different payload', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        $actor = toolCronActor($user);
        $payload = toolCronPayload($actor, [
            'action' => 'create',
            'prompt' => 'First payload',
            'interval_minutes' => 60,
            'repeat_count' => 2,
        ]);

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $payload)->assertOk();

        $mismatch = $payload;
        $mismatch['args']['prompt'] = 'Different payload';

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $mismatch)
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'cron_call_conflict');

        $original = ChatCron::query()->firstOrFail();

        expect(ChatCron::query()->count())->toBe(1)
            ->and($original->prompt)->toBe('First payload')
            ->and($original->turn_id)->toBe('turn-1')
            ->and($original->call_id)->toBe('tc_call_1');
    });

    it('denies actors outside the origin team or without the cron tool', function (): void {
        $this->freezeTime();

        $owner = User::factory()->create();
        $actor = toolCronActor($owner);

        $intruder = User::factory()->create();

        $foreignPayload = toolCronPayload($actor, [
            'action' => 'create',
            'prompt' => 'Foreign',
            'interval_minutes' => 60,
            'repeat_count' => 1,
        ]);
        $foreignPayload['user_id'] = $intruder->getKey();

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $foreignPayload)
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'cron_scope_denied');

        $unrelatedAgent = AgentDefinition::factory()->create([
            'user_id' => $owner->getKey(),
            'mode' => 'subagent',
            'tools_enabled' => [['name' => 'cron']],
        ]);

        $nonMember = toolCronPayload($actor, [
            'action' => 'create',
            'prompt' => 'Non member',
            'interval_minutes' => 60,
            'repeat_count' => 1,
        ]);
        $nonMember['agent_id'] = $unrelatedAgent->getKey();

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $nonMember)
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'cron_scope_denied');

        $disabledAgent = AgentDefinition::factory()->create([
            'user_id' => $owner->getKey(),
            'mode' => 'subagent',
            'tools_enabled' => [],
        ]);
        toolCronAttachMember($actor[1], $disabledAgent, 1);

        $disabled = toolCronPayload($actor, [
            'action' => 'create',
            'prompt' => 'Disabled',
            'interval_minutes' => 60,
            'repeat_count' => 1,
        ]);
        $disabled['agent_id'] = $disabledAgent->getKey();

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $disabled)
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'cron_scope_denied');

        $forbiddenAgent = AgentDefinition::factory()->create([
            'user_id' => $owner->getKey(),
            'mode' => 'subagent',
            'tools_enabled' => [['name' => 'cron']],
            'permissions' => ['cron' => false],
        ]);
        toolCronAttachMember($actor[1], $forbiddenAgent, 2);

        $forbidden = toolCronPayload($actor, [
            'action' => 'create',
            'prompt' => 'Forbidden',
            'interval_minutes' => 60,
            'repeat_count' => 1,
        ]);
        $forbidden['agent_id'] = $forbiddenAgent->getKey();

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $forbidden)
            ->assertStatus(403)
            ->assertJsonPath('error.type', 'cron_scope_denied');

        expect(ChatCron::query()->count())->toBe(0);
    });

    it('allows a member subagent with the cron tool enabled', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        [$primary, $team, $workspace, $chat] = toolCronActor($user);

        $member = AgentDefinition::factory()->create([
            'user_id' => $user->getKey(),
            'mode' => 'subagent',
            'tools_enabled' => [['name' => 'cron']],
            'permissions' => ['cron' => true],
        ]);
        toolCronAttachMember($team, $member, 1);

        $response = CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', [
            'user_id' => $user->getKey(),
            'workspace_id' => $workspace->getKey(),
            'origin_chat_id' => $chat->getKey(),
            'agent_id' => $member->getKey(),
            'turn_id' => 'turn-member',
            'call_id' => 'tc_member',
            'args' => [
                'action' => 'create',
                'prompt' => 'Member cron',
                'interval_minutes' => 30,
                'repeat_count' => 2,
            ],
        ]);

        $response->assertOk()->assertJsonPath('data.prompt', 'Member cron');
    });

    it('lists only the crons of the origin chat without cancelled ones', function (): void {
        $user = User::factory()->create();
        $actor = toolCronActor($user);
        [$agent, $team, $workspace, $chat] = $actor;

        $kept = ChatCron::factory()->forChat($chat)->create();
        ChatCron::factory()->forChat($chat)->cancelled()->create();
        ChatCron::factory()->create(['workspace_id' => $workspace->getKey(), 'user_id' => $user->getKey()]);

        $response = CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', toolCronPayload($actor, [
            'action' => 'list',
        ]));

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $kept->getKey());
    });

    it('cancels a cron idempotently and fences its pending occurrences', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        $actor = toolCronActor($user);
        [$agent, $team, $workspace, $chat] = $actor;

        $cron = ChatCron::factory()->forChat($chat)->create(['prompt' => 'Pending']);
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'status' => 'pending',
            'prompt' => 'Pending',
        ]);

        $cancel = toolCronPayload($actor, ['action' => 'cancel', 'cron_id' => $cron->getKey()], 'turn-2', 'tc_cancel');

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $cancel)
            ->assertOk()
            ->assertJsonPath('data.id', $cron->getKey())
            ->assertJsonPath('data.status', 'cancelled');

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $cancel)
            ->assertOk()
            ->assertJsonPath('data.status', 'cancelled');

        expect($occurrence->fresh()->status->value)->toBe('cancelled')
            ->and($occurrence->fresh()->prompt)->toBeNull();

        $foreign = toolCronPayload($actor, ['action' => 'cancel', 'cron_id' => 'cron_01j5abcdefghjkmnpqrstvwxyz'], 'turn-3', 'tc_missing');

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $foreign)
            ->assertNotFound()
            ->assertJsonPath('error.type', 'cron_not_found');
    });

    it('rejects unknown arguments and routing overrides', function (array $args, array $overrides = []): void {
        $user = User::factory()->create();
        $actor = toolCronActor($user);
        $payload = toolCronPayload($actor, $args);
        $payload = array_merge($payload, $overrides);

        CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', $payload)
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect(ChatCron::query()->count())->toBe(0);
    })->with([
        'unknown create field' => [['action' => 'create', 'prompt' => 'Ping', 'interval_minutes' => 60, 'repeat_count' => 1, 'owner_id' => 'usr_override']],
        'list cannot carry create fields' => [['action' => 'list', 'prompt' => 'override']],
        'cancel cannot carry create fields' => [['action' => 'cancel', 'cron_id' => 'cron_01j5abcdefghjkmnpqrstvwxyz', 'target_mode' => 'new_chat']],
        'unknown top level routing override' => [['action' => 'list'], ['owner_id' => 'usr_override']],
    ]);

    it('validates the schedule and prompt constraints', function (array $args, string $expectedError): void {
        $this->freezeTime();

        $user = User::factory()->create();
        $actor = toolCronActor($user);

        $response = CronServiceRequest::controlPlane($this, '/internal/v1/crons/tool', toolCronPayload($actor, [
            'action' => 'create',
            ...$args,
        ]));

        $response->assertStatus(422)->assertJsonPath('error.type', 'validation_error');

        expect(ChatCron::query()->count())->toBe(0);

        expect($expectedError)->toBeString();
    })->with([
        'blank prompt' => [['prompt' => '   ', 'interval_minutes' => 60, 'repeat_count' => 1], 'prompt'],
        'non-breaking space prompt' => [['prompt' => "\u{00A0}", 'interval_minutes' => 60, 'repeat_count' => 1], 'prompt'],
        'em space prompt' => [['prompt' => "\u{2003}", 'interval_minutes' => 60, 'repeat_count' => 1], 'prompt'],
        'ideographic space prompt' => [['prompt' => "\u{3000}", 'interval_minutes' => 60, 'repeat_count' => 1], 'prompt'],
        'next line prompt' => [['prompt' => "\u{0085}", 'interval_minutes' => 60, 'repeat_count' => 1], 'prompt'],
        'mixed Unicode whitespace prompt' => [['prompt' => "\u{00A0}\u{2003}\u{3000}\u{0085}\t\n ", 'interval_minutes' => 60, 'repeat_count' => 1], 'prompt'],
        'no termination' => [['prompt' => 'Ok', 'interval_minutes' => 60], 'termination'],
        'both recurrences' => [['prompt' => 'Ok', 'interval_minutes' => 60, 'daily_at' => '08:00', 'timezone' => 'UTC', 'repeat_count' => 1], 'recurrence'],
        'invalid timezone' => [['prompt' => 'Ok', 'daily_at' => '08:00', 'timezone' => 'Not/AZone', 'repeat_count' => 1], 'timezone'],
        'until past the hard cap' => [['prompt' => 'Ok', 'interval_minutes' => 60, 'until' => now()->addDays(31)->toIso8601String()], 'horizon'],
        'prompt too long' => [['prompt' => str_repeat('a', 16001), 'interval_minutes' => 60, 'repeat_count' => 1], 'prompt'],
        'unknown action' => [['action' => 'update'], 'action'],
    ]);

    it('keeps maximum Unicode prompts within the internal response byte limit through resolution and admission', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        $actor = toolCronActor($user);
        $prompt = str_repeat("\u{1F600}", 16000);
        $payload = toolCronPayload($actor, [
            'action' => 'create',
            'prompt' => $prompt,
            'interval_minutes' => 1,
            'repeat_count' => 1,
        ]);
        $requestBody = json_encode($payload, JSON_THROW_ON_ERROR | JSON_UNESCAPED_UNICODE);

        expect(strlen($prompt))->toBe(64000)
            ->and(mb_strlen($prompt))->toBe(16000)
            ->and(strlen($requestBody))->toBeLessThanOrEqual(131072);

        $assertResponse = static function (TestResponse $response) use ($prompt): void {
            $response->assertOk();
            $responseBody = $response->getContent();
            $decoded = json_decode($responseBody, true, flags: JSON_THROW_ON_ERROR);

            expect(strlen($responseBody))->toBeLessThanOrEqual(131072)
                ->and($decoded['data']['prompt'])->toBe($prompt);
        };

        $created = CronServiceRequest::callRaw(
            $this,
            CronServiceSignature::AUDIENCE_CONTROL_PLANE,
            'POST',
            '/internal/v1/crons/tool',
            $requestBody,
        );
        $assertResponse($created);

        $cron = ChatCron::query()->findOrFail($created->json('data.id'));
        $leaseToken = 'lease-token-max-unicode';
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'status' => 'dispatching',
            'prompt' => $prompt,
            'lease_token' => $leaseToken,
            'lease_expires_at' => now()->addMinutes(2),
        ]);

        $resolved = CronServiceRequest::controlPlane(
            $this,
            "/internal/v1/crons/occurrences/{$occurrence->getKey()}/resolve",
            ['lease_token' => $leaseToken],
        );
        $assertResponse($resolved);

        $admitted = CronServiceRequest::controlPlane(
            $this,
            "/internal/v1/crons/occurrences/{$occurrence->getKey()}/admit",
            [
                'lease_token' => $leaseToken,
                'turn_id' => 'turn-max-unicode',
                'dispatch_mode' => 'turn_started',
            ],
        );
        $assertResponse($admitted);
    });
});
