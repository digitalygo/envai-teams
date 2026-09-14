<?php

declare(strict_types=1);

it('never logs the query string in the apache access log format', function (): void {
    $global = base_path('docker/production/apache-global.conf');
    $vhost = base_path('docker/production/apache-laravel.conf');

    expect(file_exists($global))->toBeTrue();
    expect(file_exists($vhost))->toBeTrue();

    foreach ([$global, $vhost] as $config) {
        $contents = (string) file_get_contents($config);

        expect($contents)->not->toContain('combined')
            ->not->toContain('%r')
            ->not->toContain('%q');
    }

    $globalContents = (string) file_get_contents($global);

    expect($globalContents)->toContain('LogFormat')
        ->toContain('%m %U %H')
        ->toContain('CustomLog /proc/self/fd/1 envai');
    expect((string) file_get_contents($vhost))->toContain('CustomLog /proc/self/fd/1 envai');
});

it('does not define the access log format with the full request line', function (): void {
    $contents = (string) file_get_contents(base_path('docker/production/apache-global.conf'));

    preg_match('/^LogFormat\s+"(?<format>.+)"\s+envai$/m', $contents, $matches);

    expect($matches['format'] ?? null)->toBeString()
        ->and($matches['format'])->toContain('%m')
        ->toContain('%U')
        ->toContain('%H')
        ->not->toContain('%r')
        ->not->toContain('%q');
});
