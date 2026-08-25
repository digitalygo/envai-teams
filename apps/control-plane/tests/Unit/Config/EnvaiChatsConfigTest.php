<?php

declare(strict_types=1);

describe('envai chat retention config', function (): void {
    it('resolves the default event retention window', function (): void {
        expect(config('envai.chats.event_retention_days'))->toBe(30);
    });

    it('resolves the default context retention window', function (): void {
        expect(config('envai.chats.context_retention_days'))->toBe(14);
    });
});
