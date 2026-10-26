<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronOccurrence;
use App\Services\ChatCron\Enums\ChatCronDispatchMode;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Carbon\CarbonImmutable;

describe('ChatCronOccurrence', function (): void {
    it('uses the occ_ prefix and casts its state', function (): void {
        $cron = ChatCron::factory()->create();
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'status' => 'admitted',
            'execution_api_key_id' => $cron->api_key_id,
            'dispatch_mode' => 'turn_started',
            'settings' => [
                'interval_minutes' => 60,
                'daily_at' => null,
                'timezone' => null,
                'start_at' => null,
                'target_mode' => 'same_chat',
                'repeat_count' => 10,
                'until' => null,
            ],
            'scheduled_at' => CarbonImmutable::parse('2026-01-15T10:00:00Z'),
        ]);

        expect($occurrence->getKey())->toStartWith('occ_');
        expect($occurrence->status)->toBe(ChatCronOccurrenceStatus::Admitted);
        expect($occurrence->dispatch_mode)->toBe(ChatCronDispatchMode::TurnStarted);
        expect($occurrence->settings)->toMatchArray([
            'interval_minutes' => 60,
            'daily_at' => null,
            'timezone' => null,
            'start_at' => null,
            'target_mode' => 'same_chat',
            'repeat_count' => 10,
            'until' => null,
        ]);
        expect($occurrence->scheduled_at->toIso8601String())->toBe('2026-01-15T10:00:00+00:00');
        expect($occurrence->isTerminal())->toBeFalse();
    });

    it('reports terminal states', function (ChatCronOccurrenceStatus $status, bool $terminal): void {
        $occurrence = ChatCronOccurrence::factory()->create(['status' => $status->value]);

        expect($occurrence->isTerminal())->toBe($terminal);
        expect($status->isTerminal())->toBe($terminal);
    })->with([
        [ChatCronOccurrenceStatus::Pending, false],
        [ChatCronOccurrenceStatus::Dispatching, false],
        [ChatCronOccurrenceStatus::Admitted, false],
        [ChatCronOccurrenceStatus::Delivered, true],
        [ChatCronOccurrenceStatus::Failed, true],
        [ChatCronOccurrenceStatus::Cancelled, true],
    ]);

    it('lists the non terminal statuses', function (): void {
        expect(ChatCronOccurrenceStatus::nonTerminalValues())->toBe(['pending', 'dispatching', 'admitted']);
    });

    it('allows the initial attempt plus three retries', function (): void {
        expect(ChatCronOccurrence::MAX_DELIVERY_ATTEMPTS)->toBe(4);

        $occurrence = ChatCronOccurrence::factory()->create(['attempts' => 3]);

        expect($occurrence->canRetry())->toBeTrue();

        $occurrence->attempts = 4;

        expect($occurrence->canRetry())->toBeFalse();
    });

    it('resolves its cron and destination chat', function (): void {
        $cron = ChatCron::factory()->newChat()->create();
        $destination = Chat::factory()->create([
            'workspace_id' => $cron->workspace_id,
            'project_id' => $cron->project_id,
            'team_id' => $cron->team_id,
        ]);
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'destination_chat_id' => $destination->getKey(),
        ]);

        expect($occurrence->cron)->toBeInstanceOf(ChatCron::class);
        expect($occurrence->destinationChat->getKey())->toBe($destination->getKey());
    });
});
