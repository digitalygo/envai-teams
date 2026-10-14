<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use App\Models\Workspace;
use App\Services\ChatCron\ChatCronGuardService;

describe('Delete Chat Cron endpoint', function (): void {
    it('cancels pending and dispatching occurrences while preserving admitted ones', function (): void {
        $this->freezeTime();

        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'user_id' => $user->getKey()]);
        $cron = ChatCron::factory()->forChat($chat)->create([
            'prompt' => 'Keep this out of storage',
            'next_due_at' => now()->addHour(),
        ]);

        $pending = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->addMinutes(1),
            'status' => 'pending',
            'prompt' => 'Pending prompt',
        ]);
        $dispatching = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->addMinutes(2),
            'status' => 'dispatching',
            'prompt' => 'Dispatching prompt',
            'lease_token' => 'lease-token',
            'lease_expires_at' => now()->addMinute(),
        ]);
        $admitted = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->addMinutes(3),
            'status' => 'admitted',
            'prompt' => 'Admitted prompt',
            'turn_id' => 'turn-1',
            'dispatch_mode' => 'turn_started',
        ]);

        $response = $this->actingAs($user)
            ->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}");

        $response->assertNoContent();

        $cron->refresh();

        expect($cron->status->value)->toBe('cancelled')
            ->and($cron->next_due_at)->toBeNull()
            ->and($cron->prompt)->toBe('')
            ->and($cron->scheduled_count)->toBe(0)
            ->and($cron->delivery_count)->toBe(0);

        $pending->refresh();
        $dispatching->refresh();
        $admitted->refresh();

        expect($pending->status->value)->toBe('cancelled')
            ->and($pending->prompt)->toBeNull()
            ->and($dispatching->status->value)->toBe('cancelled')
            ->and($dispatching->lease_token)->toBeNull()
            ->and($dispatching->lease_expires_at)->toBeNull()
            ->and($admitted->status->value)->toBe('admitted')
            ->and($admitted->prompt)->toBe('Admitted prompt')
            ->and($admitted->turn_id)->toBe('turn-1');
    });

    it('hides the cancelled cron from the read endpoints and keeps receipt metadata', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'user_id' => $user->getKey()]);
        $cron = ChatCron::factory()->forChat($chat)->create();
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'prompt' => null,
            'turn_id' => 'turn-9',
            'dispatch_mode' => 'turn_injected',
        ]);

        $this->actingAs($user)
            ->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}")
            ->assertNoContent();

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons")
            ->assertOk()
            ->assertJsonCount(0, 'data');

        $this->actingAs($user)
            ->getJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}")
            ->assertNotFound();

        $this->actingAs($user)
            ->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}")
            ->assertNotFound();

        $occurrence->refresh();

        expect(ChatCron::query()->find($cron->getKey()))->not->toBeNull()
            ->and($occurrence->status->value)->toBe('delivered')
            ->and($occurrence->turn_id)->toBe('turn-9');
    });

    it('releases the origin guard once no non terminal occurrence remains', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'user_id' => $user->getKey()]);
        $cron = ChatCron::factory()->forChat($chat)->create();

        app(ChatCronGuardService::class)->protect($cron);
        expect(ChatCronGuard::query()->where('cron_id', $cron->getKey())->exists())->toBeTrue();

        $this->actingAs($user)
            ->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}")
            ->assertNoContent();

        expect(ChatCronGuard::query()->where('cron_id', $cron->getKey())->exists())->toBeFalse();
    });

    it('keeps the origin guard while an admitted occurrence is still open', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'user_id' => $user->getKey()]);
        $cron = ChatCron::factory()->forChat($chat)->create();
        ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'status' => 'admitted',
            'turn_id' => 'turn-1',
            'dispatch_mode' => 'turn_started',
        ]);

        app(ChatCronGuardService::class)->protect($cron);

        $this->actingAs($user)
            ->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}")
            ->assertNoContent();

        expect(ChatCronGuard::query()->where('cron_id', $cron->getKey())->exists())->toBeTrue();
    });

    it('returns 404 for a foreign cron', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $foreign = User::factory()->create();
        $foreignWorkspace = Workspace::factory()->create(['user_id' => $foreign->getKey()]);
        $foreignChat = Chat::factory()->create(['workspace_id' => $foreignWorkspace->getKey(), 'user_id' => $foreign->getKey()]);
        $cron = ChatCron::factory()->forChat($foreignChat)->create();

        $this->actingAs($foreign)
            ->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}")
            ->assertNotFound();

        expect($cron->fresh()->status->value)->toBe('active');
    });

    it('returns 401 for unauthenticated requests without cancelling the cron', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'user_id' => $user->getKey()]);
        $cron = ChatCron::factory()->forChat($chat)->create();

        $this->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/crons/{$cron->getKey()}")
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');

        expect($cron->fresh()->status->value)->toBe('active');
    });
});
