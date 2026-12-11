<?php

declare(strict_types=1);

use Database\Seeders\WikiSmokeSeeder;

it('requires explicit disposable database opt-in', function (): void {
    $previous = getenv('WIKI_SMOKE_DISPOSABLE_DATABASES');
    putenv('WIKI_SMOKE_DISPOSABLE_DATABASES');

    try {
        expect(fn () => app(WikiSmokeSeeder::class)->run())
            ->toThrow(RuntimeException::class, 'Only explicitly disposable testing databases are permitted.');
    } finally {
        if ($previous !== false) {
            putenv('WIKI_SMOKE_DISPOSABLE_DATABASES='.$previous);
        }
    }
});

it('requires a private state path after opt-in', function (): void {
    $previousOptIn = getenv('WIKI_SMOKE_DISPOSABLE_DATABASES');
    $previousState = getenv('WIKI_SMOKE_STATE');
    putenv('WIKI_SMOKE_DISPOSABLE_DATABASES=1');
    putenv('WIKI_SMOKE_STATE');

    try {
        expect(fn () => app(WikiSmokeSeeder::class)->run())
            ->toThrow(RuntimeException::class, 'WIKI_SMOKE_STATE is required.');
    } finally {
        if ($previousOptIn !== false) {
            putenv('WIKI_SMOKE_DISPOSABLE_DATABASES='.$previousOptIn);
        }
        if ($previousState !== false) {
            putenv('WIKI_SMOKE_STATE='.$previousState);
        }
    }
});
