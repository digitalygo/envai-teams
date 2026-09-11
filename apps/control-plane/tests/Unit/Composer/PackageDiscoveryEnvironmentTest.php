<?php

declare(strict_types=1);

describe('composer package discovery environment', function (): void {
    it('sets the build environment immediately before package discovery', function (): void {
        $composer = json_decode(
            (string) file_get_contents(base_path('composer.json')),
            true,
            flags: JSON_THROW_ON_ERROR,
        );

        $scripts = $composer['scripts']['post-autoload-dump'] ?? [];
        $discoveryIndex = array_search('@php artisan package:discover --ansi', $scripts, true);

        expect($scripts)->toContain('@putenv APP_ENV=build')
            ->and($discoveryIndex)->not->toBeFalse()
            ->and($scripts[$discoveryIndex - 1] ?? null)->toBe('@putenv APP_ENV=build');
    });
});
