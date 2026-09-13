<?php

declare(strict_types=1);

use Illuminate\Console\Scheduling\Schedule;

it('schedules graph purge and object reclamation every minute with bounded overlap locks', function (): void {
    $this->artisan('schedule:list')->assertExitCode(0);

    $events = collect(app(Schedule::class)->events());

    $expectations = [
        'envai:prune-expired-artifacts' => 10,
        'envai:reclaim-media-objects' => 30,
        'envai:recover-image-generation-deliveries' => 10,
    ];

    foreach ($expectations as $command => $expiresAt) {
        $event = $events->first(
            fn ($candidate): bool => str_contains((string) ($candidate->command ?? ''), $command),
        );

        expect($event)->not->toBeNull();
        expect($event->expression)->toBe('* * * * *');
        expect($event->withoutOverlapping)->toBeTrue();
        expect($event->expiresAt)->toBe($expiresAt);
    }
});
