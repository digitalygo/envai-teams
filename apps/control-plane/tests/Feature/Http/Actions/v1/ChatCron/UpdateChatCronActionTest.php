<?php

declare(strict_types=1);

use App\Actions\v1\ChatCron\UpdateChatCronAction;
use App\Exceptions\CronApiException;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use App\Services\ChatCron\ChatCronGuardService;
use App\Services\ChatCron\ChatCronLocking;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\DB;

describe('Update Chat Cron endpoint', function (): void {
    it('rejects a prevalidated repeat count below the locked scheduled count without changing cron or pending occurrence state', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 10:00:00', 'UTC'));

        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create([
            'created_at' => '2026-06-01 09:00:00',
            'max_until' => '2026-07-01 09:00:00',
            'prompt' => 'Existing prompt',
            'interval_minutes' => 60,
            'repeat_count' => 10,
            'scheduled_count' => 4,
            'delivery_count' => 2,
            'next_due_at' => '2026-06-01 11:00:00',
        ]);
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'status' => 'pending',
            'prompt' => 'Pending snapshot',
            'settings' => ['interval_minutes' => 60, 'repeat_count' => 10],
        ]);

        DB::table('chat_crons')->where('id', $cron->getKey())->update(['scheduled_count' => 5]);

        try {
            app(UpdateChatCronAction::class)->handle(
                collect(['repeat_count' => 4]),
                $cron,
                app(ChatCronGuardService::class),
                app(ChatCronLocking::class),
            );
            test()->fail('The action should reject a repeat count below the locked scheduled count.');
        } catch (CronApiException $exception) {
            expect($exception->errorType)->toBe('cron_schedule_invalid')
                ->and($exception->statusCode)->toBe(409);
        }

        $freshCron = $cron->fresh();
        $freshOccurrence = $occurrence->fresh();

        expect($freshCron->prompt)->toBe('Existing prompt')
            ->and($freshCron->repeat_count)->toBe(10)
            ->and($freshCron->scheduled_count)->toBe(5)
            ->and($freshCron->delivery_count)->toBe(2)
            ->and($freshCron->status->value)->toBe('active')
            ->and($freshCron->next_due_at->toIso8601String())->toBe('2026-06-01T11:00:00+00:00')
            ->and($freshOccurrence->status->value)->toBe('pending')
            ->and($freshOccurrence->prompt)->toBe('Pending snapshot')
            ->and($freshOccurrence->settings['interval_minutes'])->toBe(60)
            ->and($freshOccurrence->settings['repeat_count'])->toBe(10);
    });

    it('finishes future scheduling at the current count while retaining pending occurrences', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 10:00:00', 'UTC'));

        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create([
            'created_at' => '2026-06-01 09:00:00',
            'max_until' => '2026-07-01 09:00:00',
            'prompt' => 'Existing prompt',
            'interval_minutes' => 60,
            'repeat_count' => 10,
            'scheduled_count' => 4,
            'next_due_at' => '2026-06-01 11:00:00',
        ]);
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'status' => 'pending',
            'prompt' => 'Pending snapshot',
            'settings' => ['interval_minutes' => 60, 'repeat_count' => 10],
        ]);
        ChatCronGuard::factory()->create([
            'cron_id' => $cron->getKey(),
            'protected_chat_id' => $chat->getKey(),
        ]);

        app(UpdateChatCronAction::class)->handle(
            collect(['repeat_count' => 4]),
            $cron,
            app(ChatCronGuardService::class),
            app(ChatCronLocking::class),
        );

        $freshCron = $cron->fresh();
        $freshOccurrence = $occurrence->fresh();

        expect($freshCron->repeat_count)->toBe(4)
            ->and($freshCron->scheduled_count)->toBe(4)
            ->and($freshCron->status->value)->toBe('completed')
            ->and($freshCron->next_due_at)->toBeNull()
            ->and($freshCron->prompt)->toBe('')
            ->and($freshOccurrence->status->value)->toBe('pending')
            ->and($freshOccurrence->prompt)->toBe('Pending snapshot')
            ->and($freshOccurrence->settings['interval_minutes'])->toBe(60)
            ->and($freshOccurrence->settings['repeat_count'])->toBe(10)
            ->and(ChatCronGuard::query()->where('cron_id', $cron->getKey())->where('protected_chat_id', $chat->getKey())->exists())->toBeTrue();
    });

    it('updates prompt and future schedule without touching pending snapshots or counters', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 10:00:00', 'UTC'));

        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create([
            'created_at' => '2026-06-01 09:00:00',
            'max_until' => '2026-07-01 09:00:00',
            'prompt' => 'Old prompt',
            'interval_minutes' => 60,
            'repeat_count' => 10,
            'scheduled_count' => 1,
            'delivery_count' => 0,
            'next_due_at' => '2026-06-01 11:00:00',
        ]);
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => '2026-06-01 10:00:00',
            'prompt' => 'Old prompt',
            'settings' => [
                'interval_minutes' => 60,
                'daily_at' => null,
                'timezone' => null,
                'start_at' => null,
                'target_mode' => 'same_chat',
                'repeat_count' => 10,
                'until' => null,
            ],
        ]);

        $response = $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['prompt' => 'New prompt', 'target_mode' => 'new_chat', 'interval_minutes' => 90],
        );

        $response
            ->assertOk()
            ->assertJsonPath('data.prompt', 'New prompt')
            ->assertJsonPath('data.target_mode', 'new_chat')
            ->assertJsonPath('data.interval_minutes', 90)
            ->assertJsonPath('data.scheduled_count', 1)
            ->assertJsonPath('data.delivery_count', 0)
            ->assertJsonPath('data.max_until', '2026-07-01T09:00:00+00:00')
            ->assertJsonPath('data.next_due_at', '2026-06-01T12:00:00+00:00');

        $cron->refresh();

        expect($cron->prompt)->toBe('New prompt')
            ->and($cron->mode->value)->toBe('new_chat')
            ->and($cron->interval_minutes)->toBe(90)
            ->and($cron->scheduled_count)->toBe(1)
            ->and($cron->delivery_count)->toBe(0)
            ->and($cron->max_until->toIso8601String())->toBe('2026-07-01T09:00:00+00:00')
            ->and($cron->next_due_at->toIso8601String())->toBe('2026-06-01T12:00:00+00:00');

        expect($occurrence->fresh()->prompt)->toBe('Old prompt')
            ->and($occurrence->fresh()->settings['interval_minutes'])->toBe(60);
    });

    it('keeps the original first slot anchor instead of scheduling from now', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 12:00:00', 'UTC'));

        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create([
            'created_at' => '2026-06-01 11:30:00',
            'max_until' => '2026-07-01 11:30:00',
            'interval_minutes' => 60,
            'repeat_count' => 10,
        ]);

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['interval_minutes' => 60],
        )->assertOk();

        expect($cron->fresh()->next_due_at->toIso8601String())->toBe('2026-06-01T12:30:00+00:00');
    });

    it('rejects counts below the scheduled occurrences and schedules beyond the original hard cap', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 10:00:00', 'UTC'));

        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create([
            'created_at' => '2026-06-01 09:00:00',
            'max_until' => '2026-07-01 09:00:00',
            'repeat_count' => 10,
            'scheduled_count' => 4,
        ]);

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['repeat_count' => 3],
        )->assertStatus(422)->assertJsonPath('error.type', 'validation_error');

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['until' => '2026-07-02T09:00:00Z'],
        )->assertStatus(422);

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['until' => '2026-05-01T09:00:00Z', 'repeat_count' => null],
        )->assertStatus(422);

        expect($cron->fresh()->repeat_count)->toBe(10)
            ->and($cron->fresh()->scheduled_count)->toBe(4);
    });

    it('rejects immutable fields and invalid recurrence combinations', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create();

        foreach ([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
            'project_id' => $workspace->project_id,
            'api_key_id' => $cron->api_key_id,
            'execution_api_key_id' => $cron->api_key_id,
            'origin_chat_id' => $chat->getKey(),
            'team_id' => $chat->team_id,
            'status' => 'completed',
            'scheduled_count' => 0,
            'delivery_count' => 0,
            'max_until' => '2027-01-01T00:00:00Z',
            'created_at' => '2026-01-01T00:00:00Z',
        ] as $field => $value) {
            $this->actingAs($user)->patchJson(
                "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
                [$field => $value],
            )->assertStatus(422)->assertJsonPath('error.type', 'validation_error');
        }

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['interval_minutes' => 30, 'daily_at' => '08:00', 'timezone' => 'UTC'],
        )->assertStatus(422);

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['prompt' => '   '],
        )->assertStatus(422);

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['timezone' => 'Not/AZone', 'daily_at' => '08:00'],
        )->assertStatus(422);
    });

    it('rejects Unicode whitespace-only prompt updates without changing the cron', function (string $prompt): void {
        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create(['prompt' => 'Existing prompt']);

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['prompt' => $prompt],
        )
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonStructure(['error' => ['details' => ['prompt']]]);

        expect($cron->fresh()->prompt)->toBe('Existing prompt');
    })->with([
        'non-breaking space' => "\u{00A0}",
        'em space' => "\u{2003}",
        'ideographic space' => "\u{3000}",
        'next line' => "\u{0085}",
        'mixed Unicode and ASCII whitespace' => "\u{00A0}\u{2003}\u{3000}\u{0085}\t\n ",
    ]);

    it('preserves a valid multiline Unicode prompt', function (): void {
        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create();
        $prompt = "Résumé 東京\nMorning check";

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['prompt' => $prompt],
        )
            ->assertOk()
            ->assertJsonPath('data.prompt', $prompt);

        expect($cron->fresh()->prompt)->toBe($prompt);
    });

    it('updates a prompt-only patch when factory creation crosses a second boundary', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 10:00:00', 'UTC'));

        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->make();

        $this->travelTo(CarbonImmutable::parse('2026-06-01 10:00:02', 'UTC'));
        $cron->save();

        $prompt = "Résumé 東京\nMorning check";

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['prompt' => $prompt],
        )
            ->assertOk()
            ->assertJsonPath('data.prompt', $prompt);

        expect($cron->fresh()->prompt)->toBe($prompt)
            ->and($cron->fresh()->created_at->toIso8601String())->toBe('2026-06-01T10:00:00+00:00')
            ->and($cron->fresh()->max_until->toIso8601String())->toBe('2026-07-01T10:00:00+00:00');
    });

    it('derives max_until from an explicit created_at alone', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 10:00:00', 'UTC'));
        config(['envai.crons.max_duration_days' => 7]);

        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create(['created_at' => '2026-06-01 09:00:00']);

        expect($cron->max_until->toIso8601String())->toBe('2026-06-08T09:00:00+00:00');

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['prompt' => 'Created-at-only prompt'],
        )
            ->assertOk()
            ->assertJsonPath('data.prompt', 'Created-at-only prompt');

        expect($cron->fresh()->prompt)->toBe('Created-at-only prompt');
    });

    it('rejects a prompt-only patch when the stored schedule horizon is malformed', function (): void {
        $this->travelTo(CarbonImmutable::parse('2026-06-01 10:00:00', 'UTC'));

        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create([
            'created_at' => '2026-06-01 09:00:00',
            'max_until' => '2026-07-01 09:00:30',
            'prompt' => 'Existing prompt',
        ]);

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}",
            ['prompt' => 'New prompt'],
        )
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error')
            ->assertJsonStructure(['error' => ['details' => ['schedule']]]);

        expect($cron->fresh()->prompt)->toBe('Existing prompt');
    });

    it('returns 409 for completed crons, 404 for cancelled and foreign crons', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        $workspace = cronWorkspaceFor($user);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $completed = ChatCron::factory()->forChat($chat)->completed()->create();
        $cancelled = ChatCron::factory()->forChat($chat)->cancelled()->create();

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$completed->getKey()}",
            ['prompt' => 'Later'],
        )->assertStatus(409)->assertJsonPath('error.type', 'cron_not_active');

        $this->actingAs($user)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$cancelled->getKey()}",
            ['prompt' => 'Later'],
        )->assertNotFound();

        $foreign = User::factory()->create();
        $foreignWorkspace = cronWorkspaceFor($foreign);
        $foreignChat = Chat::factory()->create(['workspace_id' => $foreignWorkspace->getKey(), 'project_id' => $foreignWorkspace->project_id]);
        $foreignCron = ChatCron::factory()->forChat($foreignChat)->create();

        $this->actingAs($foreign)->patchJson(
            "/api/v1/workspaces/{$workspace->getKey()}/crons/{$foreignCron->getKey()}",
            ['prompt' => 'Later'],
        )->assertNotFound();
    });
});
