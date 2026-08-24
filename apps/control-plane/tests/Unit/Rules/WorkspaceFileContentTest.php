<?php

declare(strict_types=1);

use App\Rules\WorkspaceFileContent;

function contentRuleFailures(mixed $value, bool $memoryFile = false): array
{
    $failures = [];

    (new WorkspaceFileContent(memoryFile: $memoryFile))->validate('content', $value, function (string $message) use (&$failures): void {
        $failures[] = $message;
    });

    return $failures;
}

describe('WorkspaceFileContent', function (): void {
    it('accepts normal content', function (string $content): void {
        expect(contentRuleFailures($content))->toBe([]);
    })->with([
        'hello',
        "line one\nline two\n",
        'unicode: ünïcode ✓',
        str_repeat('x', 1048576),
    ]);

    it('rejects empty content', function (): void {
        expect(contentRuleFailures(''))->not->toBeEmpty();
    });

    it('rejects non-string values', function (): void {
        expect(contentRuleFailures(123))->not->toBeEmpty();
        expect(contentRuleFailures(null))->not->toBeEmpty();
        expect(contentRuleFailures([]))->not->toBeEmpty();
    });

    it('rejects invalid utf-8', function (): void {
        expect(contentRuleFailures("\xC3\x28"))->not->toBeEmpty();
    });

    it('rejects content over 1 MiB', function (): void {
        expect(contentRuleFailures(str_repeat('x', 1048577)))->not->toBeEmpty();
    });

    it('rejects more than 1000 lines', function (): void {
        expect(contentRuleFailures(implode("\n", range(1, 1001))))->not->toBeEmpty();
        expect(contentRuleFailures(implode("\n", range(1, 1000))))->toBe([]);
    });

    it('does not count a trailing newline as an extra line', function (): void {
        expect(contentRuleFailures(str_repeat("x\n", 1000)))->toBe([]);
        expect(contentRuleFailures(str_repeat("x\n", 1001)))->not->toBeEmpty();
    });

    it('enforces the memory file character cap', function (): void {
        expect(contentRuleFailures(str_repeat('é', 12000), memoryFile: true))->toBe([]);
        expect(contentRuleFailures(str_repeat('é', 12001), memoryFile: true))->not->toBeEmpty();
    });

    it('does not apply the memory character cap to regular files', function (): void {
        expect(contentRuleFailures(str_repeat('é', 12001)))->toBe([]);
    });

    it('honors the configured content byte limit when no arguments are given', function (): void {
        config()->set('envai.fake_filesystem.limits.max_content_bytes', 16);

        expect(contentRuleFailures(str_repeat('x', 16)))->toBe([]);
        expect(contentRuleFailures(str_repeat('x', 17)))->not->toBeEmpty();
    });

    it('honors the configured line limit when no arguments are given', function (): void {
        config()->set('envai.fake_filesystem.limits.max_lines', 2);

        expect(contentRuleFailures("one\ntwo"))->toBe([]);
        expect(contentRuleFailures("one\ntwo\nthree"))->not->toBeEmpty();
    });

    it('honors the configured memory character cap when no arguments are given', function (): void {
        config()->set('envai.fake_filesystem.limits.max_memory_chars', 2);

        expect(contentRuleFailures('éé', memoryFile: true))->toBe([]);
        expect(contentRuleFailures('ééé', memoryFile: true))->not->toBeEmpty();
    });

    it('prefers explicit constructor arguments over configured limits', function (): void {
        config()->set('envai.fake_filesystem.limits.max_content_bytes', 16);

        $failures = [];

        (new WorkspaceFileContent(maxBytes: 32))->validate('content', str_repeat('x', 32), function (string $message) use (&$failures): void {
            $failures[] = $message;
        });

        expect($failures)->toBe([]);
    });
});
