<?php

declare(strict_types=1);

use App\Rules\WorkspaceFilePath;

function pathRuleFailures(mixed $value, bool $allowRoot = false): array
{
    $failures = [];

    (new WorkspaceFilePath(allowRoot: $allowRoot))->validate('path', $value, function (string $message) use (&$failures): void {
        $failures[] = $message;
    });

    return $failures;
}

describe('WorkspaceFilePath', function (): void {
    it('accepts canonical absolute paths', function (string $path): void {
        expect(pathRuleFailures($path))->toBe([]);
    })->with([
        '/wiki',
        '/wiki/page.md',
        '/a/b/c.txt',
        '/MEMORY.md',
        '/docs/plan.pdf',
        '/a/very/very/deep/nested/path.md',
    ]);

    it('rejects non-string values', function (): void {
        expect(pathRuleFailures(123))->not->toBeEmpty();
        expect(pathRuleFailures(null))->not->toBeEmpty();
        expect(pathRuleFailures([]))->not->toBeEmpty();
    });

    it('rejects the filesystem root unless allowed', function (): void {
        expect(pathRuleFailures('/'))->not->toBeEmpty();
    });

    it('allows the filesystem root when allowRoot is set', function (): void {
        expect(pathRuleFailures('/', allowRoot: true))->toBe([]);
    });

    it('rejects invalid paths', function (string $path): void {
        expect(pathRuleFailures($path))->not->toBeEmpty();
    })->with([
        '',
        'wiki',
        'wiki/page.md',
        '/wiki/',
        '/wiki//page.md',
        '/wiki/../page.md',
        '/../x',
        '/a/./b',
        '/a/..',
        '/wiki\\page.md',
        "/wiki\0page.md",
        "/wiki\x01page.md",
        "/wiki\x7fpage.md",
    ]);

    it('rejects paths longer than 1024 bytes', function (): void {
        expect(pathRuleFailures(str_repeat('a', 1025)))->not->toBeEmpty();
    });

    it('rejects segments longer than 255 bytes', function (): void {
        expect(pathRuleFailures('/'.str_repeat('a', 256)))->not->toBeEmpty();
        expect(pathRuleFailures('/'.str_repeat('a', 255).'/b'))->toBe([]);
    });
});
