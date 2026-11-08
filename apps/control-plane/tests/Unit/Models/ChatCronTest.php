<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Models\Team;
use App\Models\Workspace;
use App\Services\ChatCron\Enums\ChatCronMode;
use App\Services\ChatCron\Enums\ChatCronStatus;
use Carbon\CarbonImmutable;

describe('ChatCron', function (): void {
    it('uses the cron_ prefix and casts its state', function (): void {
        $cron = ChatCron::factory()->daily('09:30', 'Europe/Rome')->create(['mode' => 'new_chat']);

        expect($cron->getKey())->toStartWith('cron_');
        expect($cron->mode)->toBe(ChatCronMode::NewChat);
        expect($cron->status)->toBe(ChatCronStatus::Active);
        expect($cron->interval_minutes)->toBeNull();
        expect($cron->daily_at)->toBe('09:30');
        expect($cron->timezone)->toBe('Europe/Rome');
        expect($cron->scheduled_count)->toBe(0);
        expect($cron->delivery_count)->toBe(0);
    });

    it('does not mass assign project provenance columns', function (): void {
        $cron = new ChatCron([
            'project_id' => 'prj_forged',
            'api_key_id' => 'key_forged',
            'workspace_id' => 'wsp_forged',
            'origin_chat_id' => 'cht_forged',
            'team_id' => 'team_forged',
            'mode' => 'same_chat',
        ]);

        expect($cron->project_id)->toBeNull();
        expect($cron->api_key_id)->toBeNull();
        expect($cron->workspace_id)->toBeNull();
        expect($cron->origin_chat_id)->toBeNull();
        expect($cron->team_id)->toBeNull();
        expect($cron->mode)->toBe(ChatCronMode::SameChat);
    });

    it('resolves its project, api key, origin chat, workspace, team, occurrences and guards', function (): void {
        $chat = Chat::factory()->create();
        $cron = ChatCron::factory()->forChat($chat)->create();

        expect($cron->originChat->getKey())->toBe($chat->getKey());
        expect($cron->originChat)->toBeInstanceOf(Chat::class);
        expect($cron->workspace->getKey())->toBe($chat->workspace_id);
        expect($cron->workspace)->toBeInstanceOf(Workspace::class);
        expect($cron->team->getKey())->toBe($chat->team_id);
        expect($cron->team)->toBeInstanceOf(Team::class);
        expect($cron->project->getKey())->toBe($chat->project_id);
        expect($cron->apiKey->project_id)->toBe($chat->project_id);

        ChatCronOccurrence::factory()->create(['cron_id' => $cron->getKey()]);
        ChatCronGuard::factory()->create(['cron_id' => $cron->getKey()]);

        expect($cron->occurrences()->count())->toBe(1);
        expect($cron->guards()->count())->toBe(1);
    });

    it('casts the schedule timestamps to immutable instants', function (): void {
        $cron = ChatCron::factory()->create();

        expect($cron->max_until)->toBeInstanceOf(CarbonImmutable::class);
        expect($cron->next_due_at)->toBeInstanceOf(CarbonImmutable::class);
    });

    it('supports the status helpers and factory states', function (): void {
        expect(ChatCronStatus::Active->isActive())->toBeTrue();
        expect(ChatCronStatus::Completed->isActive())->toBeFalse();

        $completed = ChatCron::factory()->completed()->create();
        $cancelled = ChatCron::factory()->cancelled()->create();
        $newChat = ChatCron::factory()->newChat()->create();

        expect($completed->status)->toBe(ChatCronStatus::Completed);
        expect($cancelled->status)->toBe(ChatCronStatus::Cancelled);
        expect($newChat->mode)->toBe(ChatCronMode::NewChat);
    });
});
