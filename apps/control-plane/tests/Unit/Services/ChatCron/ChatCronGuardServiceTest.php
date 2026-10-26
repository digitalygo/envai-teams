<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;
use App\Models\ChatCronOccurrence;
use App\Models\User;
use App\Models\Workspace;
use App\Services\ChatCron\ChatCronGuardService;
use App\Services\ChatCron\Enums\ChatCronOccurrenceStatus;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;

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
});
