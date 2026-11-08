<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Models\Team;
use App\Models\User;
use App\Models\Workspace;
use App\Services\ChatCron\ChatCronGuardService;
use App\Services\ChatCron\ChatCronTurnProtection;
use App\Services\ChatCron\Enums\ChatCronDispatchMode;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpKernel\Exception\HttpException;

function chatCronGuardDeleteFails(callable $callback): bool
{
    try {
        DB::transaction($callback);
    } catch (QueryException) {
        return true;
    }

    return false;
}

function chatCronGuardService(): ChatCronGuardService
{
    return app(ChatCronGuardService::class);
}

describe('ChatCronGuardService', function (): void {
    it('protects the origin chat idempotently', function (): void {
        $cron = ChatCron::factory()->create();

        $first = chatCronGuardService()->protect($cron);
        $second = chatCronGuardService()->protect($cron);

        expect($first->getKey())->toBe($second->getKey());
        expect($first->protected_chat_id)->toBe($cron->origin_chat_id);
        expect(ChatCronGuard::query()->count())->toBe(1);
        expect(chatCronGuardService()->isProtected($cron->origin_chat_id))->toBeTrue();
    });

    it('keeps a cron when its key creator is removed', function (): void {
        $creator = User::factory()->create();
        $workspace = Workspace::factory()->create();
        $chat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
        $cron = ChatCron::factory()->forChat($chat)->create();
        $cron->apiKey->forceFill(['created_by_user_id' => $creator->getKey()])->save();
        chatCronGuardService()->protect($cron);

        $creator->delete();

        expect(ChatCron::query()->whereKey($cron->getKey())->exists())->toBeTrue()
            ->and($cron->apiKey->fresh()->created_by_user_id)->toBeNull()
            ->and(ChatCronGuard::query()->where('cron_id', $cron->getKey())->exists())->toBeTrue();
    });

    it('blocks direct cron deletion while the guard exists', function (): void {
        $cron = ChatCron::factory()->create();
        chatCronGuardService()->protect($cron);

        expect(chatCronGuardDeleteFails(fn () => ChatCron::query()->whereKey($cron->getKey())->delete()))->toBeTrue();
        expect(ChatCronGuard::query()->count())->toBe(1);
    });

    it('keeps the guard for terminal crons with non terminal deliveries', function (ChatCronOccurrenceStatus $status): void {
        $cron = ChatCron::factory()->cancelled()->create();
        chatCronGuardService()->protect($cron);
        ChatCronOccurrence::factory()->create(['cron_id' => $cron->getKey(), 'status' => $status->value]);

        expect(chatCronGuardService()->releaseForChat($cron->origin_chat_id))->toBe(0);
        expect(chatCronGuardService()->isProtected($cron->origin_chat_id))->toBeTrue();
    })->with([
        'pending' => ChatCronOccurrenceStatus::Pending,
        'dispatching' => ChatCronOccurrenceStatus::Dispatching,
        'admitted' => ChatCronOccurrenceStatus::Admitted,
    ]);

    it('releases the guard for terminal crons with terminal deliveries', function (ChatCronOccurrenceStatus $status): void {
        $cron = ChatCron::factory()->cancelled()->create();
        chatCronGuardService()->protect($cron);
        ChatCronOccurrence::factory()->create(['cron_id' => $cron->getKey(), 'status' => $status->value]);

        expect(chatCronGuardService()->releaseForChat($cron->origin_chat_id))->toBe(1);
        expect(chatCronGuardService()->isProtected($cron->origin_chat_id))->toBeFalse();
    })->with([
        'delivered' => ChatCronOccurrenceStatus::Delivered,
        'failed' => ChatCronOccurrenceStatus::Failed,
        'cancelled' => ChatCronOccurrenceStatus::Cancelled,
    ]);

    it('releases the guard before the chat is tombstoned', function (): void {
        $cron = ChatCron::factory()->cancelled()->create();
        chatCronGuardService()->protect($cron);
        ChatCronOccurrence::factory()->delivered()->create(['cron_id' => $cron->getKey()]);

        expect(chatCronGuardService()->releaseForChat($cron->origin_chat_id))->toBe(1);
        expect(chatCronGuardService()->releaseForChat($cron->origin_chat_id))->toBe(0);

        Chat::query()->whereKey($cron->origin_chat_id)->firstOrFail()->delete();

        expect(Chat::withTrashed()->whereKey($cron->origin_chat_id)->firstOrFail()->trashed())->toBeTrue();
        expect(ChatCron::query()->count())->toBe(1);
        expect(ChatCronOccurrence::query()->count())->toBe(1);
        expect(ChatCronGuard::query()->count())->toBe(0);
    });

    it('releases only the guards whose crons no longer block', function (): void {
        $chat = Chat::factory()->create();
        $active = ChatCron::factory()->forChat($chat)->create();
        $finished = ChatCron::factory()->forChat($chat)->cancelled()->create();

        chatCronGuardService()->protect($active);
        chatCronGuardService()->protect($finished);

        expect(chatCronGuardService()->releaseForChat($chat->getKey()))->toBe(1);
        expect(chatCronGuardService()->isProtected($chat->getKey()))->toBeTrue();
        expect(ChatCronGuard::query()->where('cron_id', $active->getKey())->exists())->toBeTrue();
        expect(ChatCronGuard::query()->where('cron_id', $finished->getKey())->exists())->toBeFalse();
    });

    it('releases a single cron without touching sibling guards', function (): void {
        $chat = Chat::factory()->create();
        $first = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $second = ChatCron::factory()->forChat($chat)->cancelled()->create();

        chatCronGuardService()->protect($first);
        chatCronGuardService()->protect($second);

        expect(chatCronGuardService()->release($first))->toBe(1);
        expect(chatCronGuardService()->release($first))->toBe(0);
        expect(chatCronGuardService()->isProtected($chat->getKey()))->toBeTrue();
        expect(ChatCronGuard::query()->where('cron_id', $second->getKey())->exists())->toBeTrue();
    });

    it('does not release an active cron guard on demand', function (): void {
        $cron = ChatCron::factory()->create();
        chatCronGuardService()->protect($cron);

        expect(chatCronGuardService()->release($cron))->toBe(0);
        expect(chatCronGuardService()->isProtected($cron->origin_chat_id))->toBeTrue();
    });

    it('keeps the origin guard of an active cron after releasing a delivered destination guard', function (): void {
        $cron = ChatCron::factory()->newChat()->create();
        $destination = Chat::factory()->create([
            'workspace_id' => $cron->workspace_id,
            'project_id' => $cron->project_id,
        ]);

        ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'destination_chat_id' => $destination->getKey(),
        ]);

        chatCronGuardService()->protect($cron);
        chatCronGuardService()->protect($cron, $destination->getKey());

        expect(chatCronGuardService()->release($cron))->toBe(1);
        expect(chatCronGuardService()->isProtected($cron->origin_chat_id))->toBeTrue();
        expect(chatCronGuardService()->isProtected($destination->getKey()))->toBeFalse();
    });

    it('keeps the origin guard when releaseForChat targets a delivered destination', function (): void {
        $cron = ChatCron::factory()->newChat()->create();
        $destination = Chat::factory()->create([
            'workspace_id' => $cron->workspace_id,
            'project_id' => $cron->project_id,
        ]);

        ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'destination_chat_id' => $destination->getKey(),
        ]);

        chatCronGuardService()->protect($cron);
        chatCronGuardService()->protect($cron, $destination->getKey());

        expect(chatCronGuardService()->releaseForChat($destination->getKey()))->toBe(1);
        expect(chatCronGuardService()->isProtected($destination->getKey()))->toBeFalse();
        expect(chatCronGuardService()->isProtected($cron->origin_chat_id))->toBeTrue();
    });

    it('releases each destination guard only when its own destination has no pending entries', function (): void {
        $cron = ChatCron::factory()->newChat()->create();
        $delivered = Chat::factory()->create([
            'workspace_id' => $cron->workspace_id,
            'project_id' => $cron->project_id,
        ]);
        $waiting = Chat::factory()->create([
            'workspace_id' => $cron->workspace_id,
            'project_id' => $cron->project_id,
        ]);

        ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now(),
            'destination_chat_id' => $delivered->getKey(),
        ]);
        ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->addMinute(),
            'destination_chat_id' => $waiting->getKey(),
        ]);

        chatCronGuardService()->protect($cron);
        chatCronGuardService()->protect($cron, $delivered->getKey());
        chatCronGuardService()->protect($cron, $waiting->getKey());

        expect(chatCronGuardService()->release($cron))->toBe(1);
        expect(chatCronGuardService()->isProtected($delivered->getKey()))->toBeFalse();
        expect(chatCronGuardService()->isProtected($waiting->getKey()))->toBeTrue();
        expect(chatCronGuardService()->isProtected($cron->origin_chat_id))->toBeTrue();
    });

    it('keeps the origin guard of terminal crons with pending entries', function (): void {
        $cancelled = ChatCron::factory()->cancelled()->create();
        $completed = ChatCron::factory()->completed()->create();

        chatCronGuardService()->protect($cancelled);
        chatCronGuardService()->protect($completed);

        ChatCronOccurrence::factory()->create(['cron_id' => $cancelled->getKey()]);
        ChatCronOccurrence::factory()->create(['cron_id' => $completed->getKey()]);

        expect(chatCronGuardService()->release($cancelled))->toBe(0);
        expect(chatCronGuardService()->release($completed))->toBe(0);
        expect(chatCronGuardService()->isProtected($cancelled->origin_chat_id))->toBeTrue();
        expect(chatCronGuardService()->isProtected($completed->origin_chat_id))->toBeTrue();
    });

    it('releases the origin guard once the last entry reaches a terminal status', function (): void {
        $cron = ChatCron::factory()->cancelled()->create();
        chatCronGuardService()->protect($cron);
        $occurrence = ChatCronOccurrence::factory()->create(['cron_id' => $cron->getKey()]);

        expect(chatCronGuardService()->release($cron))->toBe(0);
        expect(chatCronGuardService()->isProtected($cron->origin_chat_id))->toBeTrue();

        $occurrence->update(['status' => ChatCronOccurrenceStatus::Delivered->value]);

        expect(chatCronGuardService()->release($cron))->toBe(1);
        expect(chatCronGuardService()->isProtected($cron->origin_chat_id))->toBeFalse();
    });

    it('reports no protection without a guard', function (): void {
        $chat = Chat::factory()->create();

        expect(chatCronGuardService()->isProtected($chat->getKey()))->toBeFalse();
        expect(chatCronGuardService()->releaseForChat($chat->getKey()))->toBe(0);
    });

    it('protects a generated occurrence destination in the same project and workspace', function (): void {
        $cron = ChatCron::factory()->newChat()->create();
        $destination = Chat::factory()->create([
            'workspace_id' => $cron->workspace_id,
            'project_id' => $cron->project_id,
        ]);

        ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'destination_chat_id' => $destination->getKey(),
        ]);

        $guard = chatCronGuardService()->protect($cron, $destination->getKey());

        expect($guard->protected_chat_id)->toBe($destination->getKey());
        expect(chatCronGuardService()->isProtected($destination->getKey()))->toBeTrue();
    });

    it('fails closed when the cron no longer exists', function (): void {
        $cron = ChatCron::factory()->create();
        $cron->delete();

        expect(fn () => chatCronGuardService()->protect($cron))
            ->toThrow(InvalidArgumentException::class);
        expect(chatCronGuardService()->release($cron))->toBe(0);
    });

    it('fails closed for unrelated or missing chats', function (): void {
        $cron = ChatCron::factory()->create();

        expect(fn () => chatCronGuardService()->protect($cron, Chat::factory()->create()->getKey()))
            ->toThrow(InvalidArgumentException::class);
        expect(fn () => chatCronGuardService()->protect($cron, 'cht_missing'))
            ->toThrow(InvalidArgumentException::class);
        expect(ChatCronGuard::query()->count())->toBe(0);
    });

    it('rejects destination chats from another workspace or project', function (): void {
        $cron = ChatCron::factory()->newChat()->create();

        $sameProjectOtherWorkspace = Workspace::factory()->create(['project_id' => $cron->project_id]);
        $sameProjectChat = Chat::factory()->create(['workspace_id' => $sameProjectOtherWorkspace->getKey()]);

        ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now(),
            'destination_chat_id' => $sameProjectChat->getKey(),
        ]);

        expect(fn () => chatCronGuardService()->protect($cron, $sameProjectChat->getKey()))
            ->toThrow(InvalidArgumentException::class);

        $foreignWorkspace = Workspace::factory()->create();
        $foreignChat = Chat::factory()->create(['workspace_id' => $foreignWorkspace->getKey()]);
        $foreignDestinationWasRejected = false;

        try {
            DB::transaction(fn () => ChatCronOccurrence::factory()->create([
                'cron_id' => $cron->getKey(),
                'scheduled_at' => now()->addMinute(),
                'destination_chat_id' => $foreignChat->getKey(),
            ]));
        } catch (QueryException $exception) {
            $foreignDestinationWasRejected = str_contains(
                $exception->getMessage(),
                'chat_cron_occurrences_destination_chat_id_project_id_foreign',
            );
        }

        expect($foreignDestinationWasRejected)->toBeTrue();
        expect(ChatCronGuard::query()->count())->toBe(0);
    });

    it('locks the cron before creating its guard', function (): void {
        $cron = ChatCron::factory()->create();

        DB::enableQueryLog();

        chatCronGuardService()->protect($cron);

        $queries = collect(DB::getQueryLog())->pluck('query');

        $cronLock = $queries->search(fn (string $query): bool => str_contains($query, 'from "chat_crons"') && str_contains($query, 'for update'));
        $guardWrite = $queries->search(fn (string $query): bool => str_contains($query, 'insert into "chat_cron_guards"'));

        expect($cronLock)->not->toBeFalse();
        expect($guardWrite)->not->toBeFalse();
        expect($cronLock)->toBeLessThan($guardWrite);
    });

    it('locks the cron before its guard rows on release', function (): void {
        $cron = ChatCron::factory()->cancelled()->create();
        chatCronGuardService()->protect($cron);

        DB::enableQueryLog();

        expect(chatCronGuardService()->release($cron))->toBe(1);

        $queries = collect(DB::getQueryLog())->pluck('query');

        $cronLock = $queries->search(fn (string $query): bool => str_contains($query, 'from "chat_crons"') && str_contains($query, 'for update'));
        $guardLock = $queries->search(fn (string $query): bool => str_contains($query, 'from "chat_cron_guards"') && str_contains($query, 'for update'));

        expect($cronLock)->not->toBeFalse();
        expect($guardLock)->not->toBeFalse();
        expect($cronLock)->toBeLessThan($guardLock);
    });

    it('locks the crons before the guard rows on releaseForChat', function (): void {
        $chat = Chat::factory()->create();
        $first = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $second = ChatCron::factory()->forChat($chat)->cancelled()->create();

        chatCronGuardService()->protect($first);
        chatCronGuardService()->protect($second);

        DB::enableQueryLog();

        expect(chatCronGuardService()->releaseForChat($chat->getKey()))->toBe(2);

        $queries = collect(DB::getQueryLog())->pluck('query');

        $cronLock = $queries->search(fn (string $query): bool => str_contains($query, 'from "chat_crons"') && str_contains($query, 'for update'));
        $guardLock = $queries->search(fn (string $query): bool => str_contains($query, 'from "chat_cron_guards"') && str_contains($query, 'for update'));

        expect($cronLock)->not->toBeFalse();
        expect($guardLock)->not->toBeFalse();
        expect($cronLock)->toBeLessThan($guardLock);
    });

    it('uses the occurrence target mode snapshot for running turn protection after a cron patch', function (string $snapshotMode, string $patchedMode): void {
        $origin = Chat::factory()->create();
        $cron = ChatCron::factory()->forChat($origin)->cancelled()->create(['mode' => $snapshotMode]);
        $destination = $snapshotMode === 'new_chat'
            ? Chat::factory()->create([
                'workspace_id' => $cron->workspace_id,
                'project_id' => $cron->project_id,
                'team_id' => $cron->team_id,
            ])
            : null;
        $targetChat = $destination ?? $origin;
        $turnId = 'turn-snapshot-'.$snapshotMode;
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'destination_chat_id' => $destination?->getKey(),
            'settings' => ['target_mode' => $snapshotMode],
            'turn_id' => $turnId,
            'dispatch_mode' => ChatCronDispatchMode::TurnStarted->value,
        ]);
        cronRunningTurn($cron->workspace, $targetChat, $cron->api_key_id, $turnId);
        DB::table('execution_turn_journal')->where('turn_id', $turnId)->update(['lease_expires_at' => now()->subMinute()]);

        $eligibleOccurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'scheduled_at' => now()->addMinute(),
            'destination_chat_id' => $destination?->getKey(),
            'execution_api_key_id' => null,
            'settings' => ['target_mode' => $snapshotMode],
            'turn_id' => null,
        ]);
        DB::table('chat_cron_occurrences')
            ->where('id', $eligibleOccurrence->getKey())
            ->update(['updated_at' => now()->subDays(40)]);

        $cron->forceFill(['mode' => $patchedMode])->save();
        chatCronGuardService()->protect($cron);

        if ($destination !== null) {
            chatCronGuardService()->protect($cron, $destination->getKey());
        }

        $protection = app(ChatCronTurnProtection::class);
        $releasableChatIds = $protection->releasableGuardChatIds(10)->all();

        expect($protection->protectsOccurrence($cron->fresh(), $occurrence->fresh()))->toBeTrue()
            ->and($releasableChatIds)->not->toContain($origin->getKey());

        if ($destination !== null) {
            expect($releasableChatIds)->not->toContain($destination->getKey());
        }
    })->with([
        'new chat snapshot after patch to same chat' => ['new_chat', 'same_chat'],
        'same chat snapshot after patch to new chat' => ['same_chat', 'new_chat'],
    ]);

    it('retains source and destination guards for a delivered occurrence with a running turn after its lease expires', function (): void {
        $origin = Chat::factory()->create();
        $cron = ChatCron::factory()->forChat($origin)->newChat()->cancelled()->create();
        $destination = Chat::factory()->create([
            'workspace_id' => $cron->workspace_id,
            'project_id' => $cron->project_id,
            'team_id' => $cron->team_id,
        ]);
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'destination_chat_id' => $destination->getKey(),
            'turn_id' => 'turn-running-destination',
            'dispatch_mode' => ChatCronDispatchMode::TurnStarted->value,
        ]);
        cronRunningTurn($cron->workspace, $destination, $cron->api_key_id, $occurrence->turn_id);
        DB::table('execution_turn_journal')->where('turn_id', $occurrence->turn_id)->update(['lease_expires_at' => now()->subMinute()]);

        chatCronGuardService()->protect($cron);
        chatCronGuardService()->protect($cron, $destination->getKey());

        expect(chatCronGuardService()->release($cron))->toBe(0)
            ->and(chatCronGuardService()->isProtected($cron->origin_chat_id))->toBeTrue()
            ->and(chatCronGuardService()->isProtected($destination->getKey()))->toBeTrue();
    });

    it('uses the injected execution key rather than the revoked origin key for turn protection after its creator is deleted', function (): void {
        $chat = Chat::factory()->create();
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $creator = User::factory()->create();
        $executionKey = ApiKey::factory()->create(['project_id' => $cron->project_id]);
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'execution_api_key_id' => $executionKey->getKey(),
            'turn_id' => 'turn-injected-by-second-key',
            'dispatch_mode' => ChatCronDispatchMode::TurnInjected->value,
        ]);
        cronRunningTurn($cron->workspace, $chat, $executionKey->getKey(), $occurrence->turn_id);
        $cron->apiKey->forceFill(['revoked_at' => now(), 'created_by_user_id' => $creator->getKey()])->save();
        $creator->delete();
        chatCronGuardService()->protect($cron);

        expect(chatCronGuardService()->release($cron))->toBe(0)
            ->and(chatCronGuardService()->isProtected($chat->getKey()))->toBeTrue();
    });

    it('keeps a terminal occurrence protected by a scoped open usage record without a journal row', function (): void {
        $chat = Chat::factory()->create();
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'turn_id' => 'turn-open-usage-without-journal',
            'dispatch_mode' => ChatCronDispatchMode::TurnStarted->value,
        ]);
        cronRunningTurn($cron->workspace, $chat, $cron->api_key_id, $occurrence->turn_id);
        DB::table('execution_turn_journal')->where('turn_id', $occurrence->turn_id)->delete();
        DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update(['updated_at' => now()->subDays(5)]);
        chatCronGuardService()->protect($cron);

        expect(chatCronGuardService()->release($cron))->toBe(0)
            ->and(chatCronGuardService()->isProtected($chat->getKey()))->toBeTrue();
    });

    it('keeps old delivered and failed receipts protected by an open usage scope with a close request and no journal', function (string $status): void {
        $chat = Chat::factory()->create();
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $executionKey = ApiKey::factory()->create(['project_id' => $cron->project_id]);
        $occurrence = ChatCronOccurrence::factory()->create([
            'cron_id' => $cron->getKey(),
            'status' => $status,
            'execution_api_key_id' => $executionKey->getKey(),
            'turn_id' => 'turn-close-open-'.$status,
            'dispatch_mode' => ChatCronDispatchMode::TurnInjected->value,
        ]);
        DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update(['updated_at' => now()->subDays(40)]);
        cronRunningTurn($cron->workspace, $chat, $executionKey->getKey(), $occurrence->turn_id);
        DB::table('execution_turn_journal')
            ->where('turn_id', $occurrence->turn_id)
            ->where('api_key_id', $executionKey->getKey())
            ->delete();
        DB::table('ai_usage_scopes')
            ->where('origin_id', $occurrence->turn_id)
            ->where('api_key_id', $executionKey->getKey())
            ->update(['close_requested_at' => now()]);

        $protection = app(ChatCronTurnProtection::class);
        $deletionStatus = null;

        try {
            chatCronGuardService()->assertDeletableChats([$chat->getKey()]);
        } catch (HttpException $exception) {
            $deletionStatus = $exception->getStatusCode();
        }

        expect($deletionStatus)->toBe(409)
            ->and(ChatCronGuard::query()->where('protected_chat_id', $chat->getKey())->exists())->toBeFalse()
            ->and($protection->protectsOccurrence($cron, $occurrence->fresh()))->toBeTrue();

        chatCronGuardService()->protect($cron);

        expect(chatCronGuardService()->release($cron))->toBe(0)
            ->and(chatCronGuardService()->isProtected($chat->getKey()))->toBeTrue();
    })->with(['delivered', 'failed']);

    it('keeps terminal occurrences during the bounded missing admission grace and releases them afterwards', function (): void {
        $chat = Chat::factory()->create();
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'turn_id' => 'turn-missing-admission-proof',
            'dispatch_mode' => ChatCronDispatchMode::TurnStarted->value,
        ]);
        chatCronGuardService()->protect($cron);

        expect(chatCronGuardService()->release($cron))->toBe(0)
            ->and(chatCronGuardService()->isProtected($chat->getKey()))->toBeTrue();

        DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update(['updated_at' => now()->subSeconds(301)]);

        expect(chatCronGuardService()->release($cron))->toBe(1)
            ->and(chatCronGuardService()->isProtected($chat->getKey()))->toBeFalse();
    });

    it('does not let a different turn on the same chat pin a terminal occurrence', function (): void {
        $chat = Chat::factory()->create();
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'turn_id' => 'turn-old-occurrence',
            'dispatch_mode' => ChatCronDispatchMode::TurnStarted->value,
        ]);
        DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update(['updated_at' => now()->subSeconds(301)]);
        cronRunningTurn($cron->workspace, $chat, $cron->api_key_id, 'turn-later-execution');
        chatCronGuardService()->protect($cron);

        expect(chatCronGuardService()->release($cron))->toBe(1)
            ->and(chatCronGuardService()->isProtected($chat->getKey()))->toBeFalse();
    });

    it('does not treat a journal from another tenant scope as the occurrence execution', function (string $mismatch): void {
        $chat = Chat::factory()->create();
        $cron = ChatCron::factory()->forChat($chat)->cancelled()->create();
        $executionKey = ApiKey::factory()->create(['project_id' => $cron->project_id]);
        $occurrence = ChatCronOccurrence::factory()->delivered()->create([
            'cron_id' => $cron->getKey(),
            'execution_api_key_id' => $executionKey->getKey(),
            'turn_id' => 'turn-scope-mismatch',
            'dispatch_mode' => ChatCronDispatchMode::TurnInjected->value,
        ]);
        DB::table('chat_cron_occurrences')->where('id', $occurrence->getKey())->update(['updated_at' => now()->subSeconds(301)]);

        [$journalWorkspace, $journalChat, $journalKey] = match ($mismatch) {
            'key' => [$cron->workspace, $chat, $cron->api_key_id],
            'workspace' => (function () use ($cron, $executionKey): array {
                $workspace = Workspace::factory()->create(['project_id' => $cron->project_id]);

                return [$workspace, Chat::factory()->create([
                    'workspace_id' => $workspace->getKey(),
                    'project_id' => $cron->project_id,
                    'team_id' => $cron->team_id,
                ]), $executionKey->getKey()];
            })(),
            'chat' => [$cron->workspace, Chat::factory()->create([
                'workspace_id' => $cron->workspace_id,
                'project_id' => $cron->project_id,
                'team_id' => $cron->team_id,
            ]), $executionKey->getKey()],
            'team' => [$cron->workspace, Chat::factory()->create([
                'workspace_id' => $cron->workspace_id,
                'project_id' => $cron->project_id,
                'team_id' => Team::factory()->create(['project_id' => $cron->project_id])->getKey(),
            ]), $executionKey->getKey()],
            'project' => (function (): array {
                $workspace = Workspace::factory()->create();
                $foreignChat = Chat::factory()->create(['workspace_id' => $workspace->getKey(), 'project_id' => $workspace->project_id]);
                $foreignKey = ApiKey::factory()->create(['project_id' => $workspace->project_id]);

                return [$workspace, $foreignChat, $foreignKey->getKey()];
            })(),
        };

        cronRunningTurn($journalWorkspace, $journalChat, $journalKey, $occurrence->turn_id);
        chatCronGuardService()->protect($cron);

        expect(chatCronGuardService()->release($cron))->toBe(1)
            ->and(chatCronGuardService()->isProtected($chat->getKey()))->toBeFalse();
    })->with([
        'wrong key' => 'key',
        'wrong workspace' => 'workspace',
        'wrong chat' => 'chat',
        'wrong team' => 'team',
        'wrong project' => 'project',
    ]);
});
