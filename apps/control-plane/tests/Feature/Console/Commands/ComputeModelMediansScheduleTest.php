<?php

declare(strict_types=1);

use Illuminate\Console\Scheduling\Schedule;

it('schedules the model median refresh every six hours on one server without overlap', function (): void {
    $this->artisan('schedule:list')->assertExitCode(0);

    $event = collect(app(Schedule::class)->events())->first(
        fn ($candidate): bool => str_contains((string) ($candidate->command ?? ''), 'billing:compute-model-medians'),
    );

    expect($event)->not->toBeNull()
        ->and($event->expression)->toBe('0 */6 * * *')
        ->and($event->onOneServer)->toBeTrue()
        ->and($event->withoutOverlapping)->toBeTrue();
});
