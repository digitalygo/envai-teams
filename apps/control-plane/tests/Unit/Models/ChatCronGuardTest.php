<?php

declare(strict_types=1);

use App\Models\Chat;
use App\Models\ChatCron;
use App\Models\ChatCronGuard;

describe('ChatCronGuard', function (): void {
    it('uses the cgd_ prefix and resolves its cron and protected chat', function (): void {
        $chat = Chat::factory()->create();
        $cron = ChatCron::factory()->forChat($chat)->create();
        $guard = ChatCronGuard::factory()->create(['cron_id' => $cron->getKey()]);

        expect($guard->getKey())->toStartWith('cgd_');
        expect($guard->cron)->toBeInstanceOf(ChatCron::class);
        expect($guard->cron->getKey())->toBe($cron->getKey());
        expect($guard->protectedChat)->toBeInstanceOf(Chat::class);
        expect($guard->protectedChat->getKey())->toBe($chat->getKey());
    });

    it('defaults the protected chat to the cron origin chat', function (): void {
        $guard = ChatCronGuard::factory()->create();

        expect($guard->protected_chat_id)->toBe($guard->cron->origin_chat_id);
    });
});
