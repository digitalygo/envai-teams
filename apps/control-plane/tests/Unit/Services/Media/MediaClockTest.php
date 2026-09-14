<?php

declare(strict_types=1);

use App\Services\Media\MediaClock;

it('derives the retention deadline from a single database clock instant', function (): void {
    $clock = new MediaClock;

    [$t0, $expiresAt] = $clock->deadline(7200);

    expect($expiresAt->timestamp - $t0->timestamp)->toBe(7200);
    expect(abs($t0->diffInSeconds(now())))->toBeLessThan(10);
});

it('derives the staging deadline from a single database clock instant', function (): void {
    $clock = new MediaClock;

    [$t0, $expiresAt] = $clock->deadline(7200);

    expect($expiresAt->timestamp)->toBe($t0->timestamp + 7200);
});

it('never returns a deadline in the past for the configured window', function (): void {
    $clock = new MediaClock;

    [$t0, $expiresAt] = $clock->deadline(7200);

    expect($expiresAt->greaterThan($t0))->toBeTrue();
    expect($expiresAt->greaterThan($clock->now()))->toBeTrue();
});

it('treats the exact expiry instant as expired', function (): void {
    $clock = new MediaClock;

    $now = $clock->now();

    expect($clock->isActive($now))->toBeFalse();
    expect($clock->isActive($now->copy()->subSecond()))->toBeFalse();
    expect($clock->isActive($now->copy()->addSeconds(5)))->toBeTrue();
});
