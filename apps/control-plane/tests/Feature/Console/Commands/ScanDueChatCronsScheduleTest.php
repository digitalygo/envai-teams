<?php

declare(strict_types=1);

use Illuminate\Console\Scheduling\Schedule;

it('schedules the chat cron scan every minute on one server with a bounded overlap lock', function (): void {
    $this->artisan('schedule:list')->assertExitCode(0);

    $event = collect(app(Schedule::class)->events())->first(
        fn ($candidate): bool => str_contains((string) ($candidate->command ?? ''), 'chat-crons:scan'),
    );

    expect($event)->not->toBeNull()
        ->and($event->expression)->toBe('* * * * *')
        ->and($event->onOneServer)->toBeTrue()
        ->and($event->withoutOverlapping)->toBeTrue()
        ->and($event->expiresAt)->toBe(5);
});
