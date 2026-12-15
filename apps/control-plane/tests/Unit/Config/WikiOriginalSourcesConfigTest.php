<?php

declare(strict_types=1);

const WIKI_ORIGINAL_SOURCES_FLAG = 'WIKI_ORIGINAL_SOURCES_ENABLED';

function withWikiOriginalSourcesFlag(?string $value, Closure $callback): mixed
{
    $previousProcess = getenv(WIKI_ORIGINAL_SOURCES_FLAG);
    $previousEnv = $_ENV[WIKI_ORIGINAL_SOURCES_FLAG] ?? null;
    $previousServer = $_SERVER[WIKI_ORIGINAL_SOURCES_FLAG] ?? null;

    if ($value === null) {
        putenv(WIKI_ORIGINAL_SOURCES_FLAG);
        unset($_ENV[WIKI_ORIGINAL_SOURCES_FLAG], $_SERVER[WIKI_ORIGINAL_SOURCES_FLAG]);
    } else {
        putenv(WIKI_ORIGINAL_SOURCES_FLAG.'='.$value);
        $_ENV[WIKI_ORIGINAL_SOURCES_FLAG] = $value;
        $_SERVER[WIKI_ORIGINAL_SOURCES_FLAG] = $value;
    }

    try {
        return $callback();
    } finally {
        if ($previousProcess === false) {
            putenv(WIKI_ORIGINAL_SOURCES_FLAG);
        } else {
            putenv(WIKI_ORIGINAL_SOURCES_FLAG.'='.$previousProcess);
        }

        if ($previousEnv === null) {
            unset($_ENV[WIKI_ORIGINAL_SOURCES_FLAG]);
        } else {
            $_ENV[WIKI_ORIGINAL_SOURCES_FLAG] = $previousEnv;
        }

        if ($previousServer === null) {
            unset($_SERVER[WIKI_ORIGINAL_SOURCES_FLAG]);
        } else {
            $_SERVER[WIKI_ORIGINAL_SOURCES_FLAG] = $previousServer;
        }
    }
}

describe('wiki original sources config flag', function (): void {
    it('enables original staging only for the exact lowercase true literal', function (string $value, bool $expected): void {
        $resolved = withWikiOriginalSourcesFlag($value, fn (): array => require config_path('wiki.php'));

        expect($resolved['original_sources_enabled'])->toBe($expected);
    })->with([
        'exact literal' => ['true', true],
        'uppercase' => ['TRUE', false],
        'capitalized' => ['True', false],
        'numeric one' => ['1', false],
        'on' => ['on', false],
        'yes' => ['yes', false],
        'false' => ['false', false],
        'uppercase false' => ['FALSE', false],
        'parenthesized true' => ['(true)', false],
        'leading space' => [' true', false],
        'trailing space' => ['true ', false],
        'empty' => ['', false],
    ]);

    it('fails closed when the flag is unset', function (): void {
        $resolved = withWikiOriginalSourcesFlag(null, fn (): array => require config_path('wiki.php'));

        expect($resolved['original_sources_enabled'])->toBeFalse();
    });

    it('keeps the managed wiki flag resolution unchanged', function (): void {
        $resolved = withWikiOriginalSourcesFlag('true', fn (): array => require config_path('wiki.php'));

        expect($resolved['enabled'])->toBeBool()
            ->and($resolved['original_sources_enabled'])->toBeTrue();
    });
});
