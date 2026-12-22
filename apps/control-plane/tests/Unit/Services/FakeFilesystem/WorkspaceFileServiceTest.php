<?php

declare(strict_types=1);

use App\Services\FakeFilesystem\Data\WorkspaceFileData;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemException;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemFailure;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use App\Services\FakeFilesystem\WorkspaceFileService;
use App\Services\Wiki\ManagedWorkspaceFileReader;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Log;
use Tests\Support\FakeFilesystemHttpFake;

function vfsService(): WorkspaceFileService
{
    return new WorkspaceFileService(new FakeFilesystemClient('http://fake-filesystem.test'));
}

beforeEach(function (): void {
    config()->set('envai.fake_filesystem.api_url', 'http://fake-filesystem.test');
});

describe('index', function (): void {
    it('lists an ordinary directory with sorted entry descriptors', function (): void {
        $fake = new FakeFilesystemHttpFake(
            [
                '/workspaces/wsp_1/docs/zeta.md' => 'z',
                '/workspaces/wsp_1/docs/alpha.md' => 'alpha',
                '/workspaces/wsp_1/docs/sub/x.md' => 'x',
            ],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/docs', '/workspaces/wsp_1/docs/sub'],
        );

        $result = vfsService()->index('wsp_1', '/docs');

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

        for ($i = 0; $i < 1100; $i++) {
            $files[sprintf('/workspaces/wsp_1/docs/file-%03d.md', $i)] = 'x';
        }

        $fake = new FakeFilesystemHttpFake($files, ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        $result = vfsService()->index('wsp_1', '/docs');

        expect($result['entries'])->toHaveCount(1000);
        expect($fake->payloads('get_file_metadata'))->toHaveCount(1001);
    });

    it('honors a configured entry limit override', function (): void {
        config()->set('envai.fake_filesystem.limits.max_entries', 2);

        $fake = new FakeFilesystemHttpFake(
            [
                '/workspaces/wsp_1/docs/a.md' => 'a',
                '/workspaces/wsp_1/docs/b.md' => 'b',
                '/workspaces/wsp_1/docs/c.md' => 'c',
            ],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/docs'],
        );

        $result = vfsService()->index('wsp_1', '/docs');

        expect($result['entries'])->toHaveCount(2);
    });

    it('fails with truncated when a file read is truncated', function (): void {
        $content = implode("\n", range(1, 1001));
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/big.txt' => $content], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->index('wsp_1', '/big.txt'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Truncated);
    });
});

it('never falls back to unmanaged Wiki files', function (): void {
    config()->set('wiki.enabled', false);
    Http::fake();
    $service = vfsService();
    $path = '/wiki/legacy.md';

    foreach ([
        fn () => $service->index('wsp_1', $path),
        fn () => $service->download('wsp_1', $path),
        fn () => $service->create('wsp_1', $path, 'old'),
        fn () => $service->update('wsp_1', $path, 'new'),
        fn () => $service->destroy('wsp_1', $path, false),
        fn () => $service->convertToPdf('wsp_1', $path),
    ] as $call) {
        expect($call)->toThrow(WikiException::class);
    }

    Http::assertNothingSent();
});

describe('create', function (): void {
    it('creates the parent directory and writes without overwrite', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        vfsService()->create('wsp_1', '/docs/guide.md', 'hello');

        $fake->assertCommandSent('get_file_metadata', ['path' => '/workspaces/wsp_1/docs/guide.md']);
        $fake->assertCommandSent('mkdir', ['path' => '/workspaces/wsp_1/docs', 'parents' => true]);
        $fake->assertCommandSent('write_file', [
            'path' => '/workspaces/wsp_1/docs/guide.md',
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
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/docs/guide.md' => 'old'], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->create('wsp_1', '/docs/guide.md', 'hello'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
        $fake->assertCommandNotSent('write_file');
    });

    it('maps an existing directory to conflict', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->create('wsp_1', '/docs', 'hello'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
        $fake->assertCommandNotSent('write_file');
    });
});

describe('update', function (): void {
    it('overwrites an existing file', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/docs/guide.md' => 'old'], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        vfsService()->update('wsp_1', '/docs/guide.md', 'new');

        $fake->assertCommandSent('write_file', [
            'path' => '/workspaces/wsp_1/docs/guide.md',
            'content_text' => 'new',
            'overwrite' => true,
        ]);
    });

    it('maps a missing file to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->update('wsp_1', '/docs/guide.md', 'new'));

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('maps a directory to conflict', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->update('wsp_1', '/docs', 'new'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });
});

describe('destroy', function (): void {
    it('deletes a file without recursion', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/docs/guide.md' => 'old'], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        vfsService()->destroy('wsp_1', '/docs/guide.md', false);

        $fake->assertCommandSent('rm', ['path' => '/workspaces/wsp_1/docs/guide.md', 'recursive' => false]);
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
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/docs/guide.md' => 'hello'], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        $result = vfsService()->download('wsp_1', '/docs/guide.md');

        expect($result['content'])->toBe('hello');
        expect($result['descriptor']->name)->toBe('guide.md');
        expect($result['descriptor']->mimeType)->toBe('text/markdown');
        expect($result['contentType'])->toBe('text/markdown');
        $fake->assertBinaryRequested('/workspaces/wsp_1/docs/guide.md');
        $fake->assertCommandNotSent('read_file');
    });

    it('maps a missing file to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->download('wsp_1', '/absent.md'));

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('maps a directory to conflict', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->download('wsp_1', '/docs'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });

    it('fails with truncated when the download exceeds the binary cap', function (): void {
        config()->set('envai.fake_filesystem.limits.max_binary_bytes', 32);
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/big.txt' => str_repeat('x', 64)], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->download('wsp_1', '/big.txt'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Truncated);
    });
});

describe('convertToPdf', function (): void {
    it('converts a markdown file through the fake filesystem and cleans up', function (): void {
        $fake = new FakeFilesystemHttpFake(
            ['/workspaces/wsp_1/docs/guide.md' => '# Guide'],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/docs'],
        );

        $result = vfsService()->convertToPdf('wsp_1', '/docs/guide.md');

        expect($result['content'])->toBe("%PDF-1.7\n% fake pdf");
        expect($result['name'])->toBe('guide.pdf');

        $payloads = $fake->payloads('convert_file');
        expect($payloads)->toHaveCount(1);
        expect($payloads[0]['source'])->toBe('/workspaces/wsp_1/docs/guide.md');
        expect($payloads[0]['overwrite'])->toBeFalse();
        expect($payloads[0]['destination'])->toStartWith('/workspaces/wsp_1/docs/.guide-');
        expect($payloads[0]['destination'])->toEndWith('.pdf');

        $destination = $payloads[0]['destination'];
        $fake->assertBinaryRequested($destination);
        $fake->assertCommandSent('rm', ['path' => $destination, 'recursive' => false]);
    });

    it('places the temporary destination next to the source', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/MEMORY.md' => 'facts'], ['/workspaces/wsp_1']);

        vfsService()->convertToPdf('wsp_1', '/MEMORY.md');

        $destination = $fake->payloads('convert_file')[0]['destination'];
        expect($destination)->toStartWith('/workspaces/wsp_1/.MEMORY-');
        expect($destination)->toEndWith('.pdf');
    });

    it('retries once with a fresh random destination when the first convert conflicts', function (): void {
        $fake = new FakeFilesystemHttpFake(
            ['/workspaces/wsp_1/docs/guide.md' => '# Guide'],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/docs'],
        );
        $fake->convertFileConflicts = 1;

        $result = vfsService()->convertToPdf('wsp_1', '/docs/guide.md');

        expect($result['content'])->toBe("%PDF-1.7\n% fake pdf");
        expect($result['name'])->toBe('guide.pdf');

        $payloads = $fake->payloads('convert_file');
        expect($payloads)->toHaveCount(2);
        expect($payloads[0]['overwrite'])->toBeFalse();
        expect($payloads[1]['overwrite'])->toBeFalse();
        expect($payloads[0]['destination'])->not->toBe($payloads[1]['destination']);
        expect($payloads[1]['destination'])->toStartWith('/workspaces/wsp_1/docs/.guide-');
        expect($payloads[1]['destination'])->toEndWith('.pdf');

        $fake->assertBinaryRequested($payloads[1]['destination']);
        $fake->assertCommandSent('rm', ['path' => $payloads[1]['destination'], 'recursive' => false]);
    });

    it('propagates a second convert conflict', function (): void {
        $fake = new FakeFilesystemHttpFake(
            ['/workspaces/wsp_1/docs/guide.md' => '# Guide'],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/docs'],
        );
        $fake->convertFileConflicts = 2;

        $e = expectFakeFilesystemFailure(fn () => vfsService()->convertToPdf('wsp_1', '/docs/guide.md'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);

        $payloads = $fake->payloads('convert_file');
        expect($payloads)->toHaveCount(2);
        expect($payloads[0]['destination'])->not->toBe($payloads[1]['destination']);
        expect($fake->binaryRequests())->toBeEmpty();
    });

    it('maps a missing file to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->convertToPdf('wsp_1', '/absent.md'));

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('maps a directory to conflict', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->convertToPdf('wsp_1', '/docs'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });

    it('rejects unsupported extensions as invalid paths', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/docs/plan.pdf' => 'pdf-bytes'], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->convertToPdf('wsp_1', '/docs/plan.pdf'));

        expect($e->failure())->toBe(FakeFilesystemFailure::InvalidPath);
        $fake->assertCommandNotSent('convert_file');
    });

    it('fails with truncated when the converter output is not a pdf', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/docs/guide.md' => '# Guide'], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);
        $fake->pdfFixture = 'not a pdf at all';

        $e = expectFakeFilesystemFailure(fn () => vfsService()->convertToPdf('wsp_1', '/docs/guide.md'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Truncated);
    });

    it('fails with truncated when the pdf output exceeds the binary cap', function (): void {
        config()->set('envai.fake_filesystem.limits.max_binary_bytes', 32);
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/docs/guide.md' => '# Guide'], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);
        $fake->pdfFixture = str_repeat('%PDF-1.7', 40);

        $e = expectFakeFilesystemFailure(fn () => vfsService()->convertToPdf('wsp_1', '/docs/guide.md'));

        expect($e->failure())->toBe(FakeFilesystemFailure::Truncated);
    });

    it('cleans up the temporary destination when the output is oversized', function (): void {
        config()->set('envai.fake_filesystem.limits.max_binary_bytes', 32);
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/docs/guide.md' => '# Guide'], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);
        $fake->pdfFixture = str_repeat('%PDF-1.7', 40);

        expect(fn () => vfsService()->convertToPdf('wsp_1', '/docs/guide.md'))->toThrow(FakeFilesystemException::class);

        $destination = $fake->payloads('convert_file')[0]['destination'];
        $fake->assertCommandSent('rm', ['path' => $destination, 'recursive' => false]);
    });

    it('logs a warning when the cleanup delete fails', function (): void {
        Log::spy();
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/docs/guide.md' => '# Guide'], ['/workspaces/wsp_1', '/workspaces/wsp_1/docs']);
        $fake->conversionError = 'unsupported format pair';
        $fake->deleteError = 'permission denied';

        expect(fn () => vfsService()->convertToPdf('wsp_1', '/docs/guide.md'))
            ->toThrow(function (FakeFilesystemException $e): void {
                expect($e->failure())->toBe(FakeFilesystemFailure::Unavailable);
            });

        $destination = $fake->payloads('convert_file')[0]['destination'];
        $fake->assertCommandSent('rm', ['path' => $destination, 'recursive' => false]);

        Log::shouldHaveReceived('warning')
            ->once()
            ->with('Failed to clean up the temporary pdf conversion output', Mockery::on(fn (array $context): bool => $context['destination'] === $destination));
    });
});

describe('managed dispatch', function (): void {
    it('resolves the managed reader from the container for the wiki root', function (): void {
        Http::preventStrayRequests();
        $descriptor = new WorkspaceFileData('wiki', 'wiki', 'directory', 0, null, null, ['wiki_root' => true]);
        $reader = Mockery::mock(ManagedWorkspaceFileReader::class);
        $reader->shouldReceive('index')
            ->once()
            ->with('wsp_1', '/wiki')
            ->andReturn(['descriptor' => $descriptor, 'entries' => [], 'content' => null]);
        app()->instance(ManagedWorkspaceFileReader::class, $reader);

        $result = vfsService()->index('wsp_1', '/wiki');

        expect($result['descriptor']->extra)->toBe(['wiki_root' => true]);
        expect($result['entries'])->toBe([]);
        Http::assertNothingSent();
    });
});
