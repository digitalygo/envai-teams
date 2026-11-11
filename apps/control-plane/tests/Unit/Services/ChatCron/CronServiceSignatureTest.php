<?php

declare(strict_types=1);

use App\Services\ChatCron\CronServiceSignature;

describe('CronServiceSignature', function (): void {
    it('accepts secrets with at least 32 ASCII bytes and non-whitespace content', function (): void {
        expect((new CronServiceSignature(str_repeat('a', 32)))->configured())->toBeTrue();
    });

    it('rejects secrets shorter than 32 bytes', function (): void {
        expect((new CronServiceSignature(str_repeat('a', 31)))->configured())->toBeFalse();
    });

    it('rejects whitespace-only secrets', function (): void {
        expect((new CronServiceSignature(str_repeat(' ', 32)))->configured())->toBeFalse();
    });

    it('rejects secrets containing non-ASCII bytes', function (): void {
        expect((new CronServiceSignature(str_repeat('é', 16)))->configured())->toBeFalse();
    });
});
