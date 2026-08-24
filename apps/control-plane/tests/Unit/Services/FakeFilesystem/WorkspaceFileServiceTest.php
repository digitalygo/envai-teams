<?php

declare(strict_types=1);

use App\Services\FakeFilesystem\Data\WorkspaceFileData;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemFailure;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\FakeFilesystem\WorkspaceFileService;
use Tests\Support\FakeFilesystemHttpFake;

function vfsService(): WorkspaceFileService
{
    return new WorkspaceFileService(new FakeFilesystemClient('http://fake-filesystem.test'));
}

beforeEach(function (): void {
    config()->set('envai.fake_filesystem.api_url', 'http://fake-filesystem.test');
});

describe('index', function (): void {
    it('lists a directory with sorted entry descriptors', function (): void {
        $fake = new FakeFilesystemHttpFake(
            [
                '/workspaces/wsp_1/wiki/zeta.md' => 'z',
                '/workspaces/wsp_1/wiki/alpha.md' => 'alpha',
                '/workspaces/wsp_1/wiki/sub/x.md' => 'x',
            ],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki', '/workspaces/wsp_1/wiki/sub'],
        );

        $result = vfsService()->index('wsp_1', '/wiki');

        expect($result['descriptor']->type)->toBe('directory');
        expect($result['entries'])->toHaveCount(3);
        expect($result['content'])->toBeNull();
        expect(array_map(fn (WorkspaceFileData $entry): string => $entry->name, $result['entries']))->toBe(['alpha.md', 'sub', 'zeta.md']);
        expect($result['entries'][0]->mimeType)->toBe('text/markdown');
        expect($result['entries'][1]->type)->toBe('directory');
        expect($result['entries'][1]->mimeType)->toBeNull();
    });

    it('lists the workspace root', function (): void {
        $fake = new FakeFilesystemHttpFake(
            [
                '/workspaces/wsp_1/MEMORY.md' => 'facts',
                '/workspaces/wsp_1/wiki/a.md' => 'a',
            ],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki'],
        );

        $result = vfsService()->index('wsp_1', '/');

        expect($result['descriptor']->type)->toBe('directory');
        expect(array_map(fn (WorkspaceFileData $entry): string => $entry->name, $result['entries']))->toBe(['MEMORY.md', 'wiki']);
    });

    it('returns file content for a file path', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/MEMORY.md' => 'facts'], ['/workspaces/wsp_1']);

        $result = vfsService()->index('wsp_1', '/MEMORY.md');

        expect($result['entries'])->toBeNull();
        expect($result['content'])->toBe('facts');
        expect($result['descriptor']->name)->toBe('MEMORY.md');
        expect($result['descriptor']->path)->toBe('MEMORY.md');
        expect($result['descriptor']->type)->toBe('file');
        expect($result['descriptor']->mimeType)->toBe('text/markdown');
    });

    it('fails with not found for a missing path', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->index('wsp_1', '/absent'));

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('caps directory listings at the configured entry limit', function (): void {
        $files = [];

        for ($i = 0; $i < 600; $i++) {
            $files[sprintf('/workspaces/wsp_1/wiki/file-%03d.md', $i)] = 'x';
        }

        $fake = new FakeFilesystemHttpFake($files, ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $result = vfsService()->index('wsp_1', '/wiki');

        expect($result['entries'])->toHaveCount(500);
        expect($fake->payloads('get_file_metadata'))->toHaveCount(501);
    });

    it('honors a configured entry limit override', function (): void {
        config()->set('envai.fake_filesystem.limits.max_entries', 2);

        $fake = new FakeFilesystemHttpFake(
            [
                '/workspaces/wsp_1/wiki/a.md' => 'a',
                '/workspaces/wsp_1/wiki/b.md' => 'b',
                '/workspaces/wsp_1/wiki/c.md' => 'c',
            ],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki'],
        );

        $result = vfsService()->index('wsp_1', '/wiki');

        expect($result['entries'])->toHaveCount(2);
    });

    it('fails with truncated when a file read is truncated', function (): void {
        $content = implode("\n", range(1, 1001));
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/big.txt' => $content], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->index('wsp_1', '/big.txt'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Truncated);
    });
});

describe('create', function (): void {
    it('creates the parent directory and writes without overwrite', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        vfsService()->create('wsp_1', '/wiki/guide.md', 'hello');

        $fake->assertCommandSent('get_file_metadata', ['path' => '/workspaces/wsp_1/wiki/guide.md']);
        $fake->assertCommandSent('mkdir', ['path' => '/workspaces/wsp_1/wiki', 'parents' => true]);
        $fake->assertCommandSent('write_file', [
            'path' => '/workspaces/wsp_1/wiki/guide.md',
            'content_text' => 'hello',
            'overwrite' => false,
        ]);
    });

    it('does not mkdir when the parent is the workspace root', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        vfsService()->create('wsp_1', '/MEMORY.md', 'facts');

        $fake->assertCommandSent('write_file', [
            'path' => '/workspaces/wsp_1/MEMORY.md',
            'content_text' => 'facts',
            'overwrite' => false,
        ]);
        $fake->assertCommandNotSent('mkdir');
    });

    it('maps an existing file to conflict', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/guide.md' => 'old'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->create('wsp_1', '/wiki/guide.md', 'hello'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
        $fake->assertCommandNotSent('write_file');
    });

    it('maps an existing directory to conflict', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->create('wsp_1', '/wiki', 'hello'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
        $fake->assertCommandNotSent('write_file');
    });
});

describe('update', function (): void {
    it('overwrites an existing file', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/guide.md' => 'old'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        vfsService()->update('wsp_1', '/wiki/guide.md', 'new');

        $fake->assertCommandSent('write_file', [
            'path' => '/workspaces/wsp_1/wiki/guide.md',
            'content_text' => 'new',
            'overwrite' => true,
        ]);
    });

    it('maps a missing file to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->update('wsp_1', '/wiki/guide.md', 'new'));

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('maps a directory to conflict', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->update('wsp_1', '/wiki', 'new'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });
});

describe('destroy', function (): void {
    it('deletes a file without recursion', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/guide.md' => 'old'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        vfsService()->destroy('wsp_1', '/wiki/guide.md', false);

        $fake->assertCommandSent('rm', ['path' => '/workspaces/wsp_1/wiki/guide.md', 'recursive' => false]);
    });

    it('forbids deleting protected roots', function (string $path): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->destroy('wsp_1', $path, true));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
        $fake->assertCommandNotSent('rm');
    })->with(['/', '/wiki', '/skills']);

    it('maps a missing path to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->destroy('wsp_1', '/absent', true));

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });
});

describe('download', function (): void {
    it('returns the file content and descriptor', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/guide.md' => 'hello'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $result = vfsService()->download('wsp_1', '/wiki/guide.md');

        expect($result['content'])->toBe('hello');
        expect($result['descriptor']->name)->toBe('guide.md');
        expect($result['descriptor']->mimeType)->toBe('text/markdown');
    });

    it('maps a missing file to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->download('wsp_1', '/absent.md'));

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('maps a directory to conflict', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->download('wsp_1', '/wiki'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });

    it('fails with truncated when the file is too large', function (): void {
        $content = implode("\n", range(1, 1001));
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/big.txt' => $content], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->download('wsp_1', '/big.txt'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Truncated);
    });
});

describe('convertSource', function (): void {
    it('returns the content and file name', function (): void {
        $fake = new FakeFilesystemHttpFake(
            ['/workspaces/wsp_1/docs/plan.pdf' => 'pdf-bytes'],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/docs'],
        );

        $result = vfsService()->convertSource('wsp_1', '/docs/plan.pdf');

        expect($result['content'])->toBe('pdf-bytes');
        expect($result['name'])->toBe('plan.pdf');
    });

    it('maps a directory to conflict', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->convertSource('wsp_1', '/docs'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });

    it('fails with truncated when the file is too large', function (): void {
        $content = implode("\n", range(1, 1001));
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/big.pdf' => $content], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->convertSource('wsp_1', '/big.pdf'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Truncated);
    });
});
