<?php

declare(strict_types=1);

use App\Services\FakeFilesystem\Exceptions\FakeFilesystemFailure;
use App\Services\FakeFilesystem\FakeFilesystemClient;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Http;
use Tests\Support\FakeFilesystemHttpFake;

beforeEach(function (): void {
    config()->set('envai.fake_filesystem.api_url', 'http://fake-filesystem.test');
});

describe('path mapping', function (): void {
    it('maps absolute paths into the workspace prefix', function (string $path, string $expected): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki', '/workspaces/wsp_1/wiki/sub']);

        (new FakeFilesystemClient('http://fake-filesystem.test'))->listDirectory('wsp_1', $path);

        $fake->assertCommandSent('ls', ['path' => $expected]);
    })->with([
        ['/', '/workspaces/wsp_1'],
        ['/wiki', '/workspaces/wsp_1/wiki'],
        ['/wiki/sub', '/workspaces/wsp_1/wiki/sub'],
    ]);

    it('rejects invalid workspace ids without calling the service', function (string $workspaceId): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->listDirectory($workspaceId, '/wiki'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::InvalidPath);
        $fake->assertCommandNotSent('ls');
    })->with(['', 'a/b', 'a\\b', '.', '..', 'a.b']);

    it('rejects invalid paths without calling the service', function (string $path): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->readFile('wsp_1', $path),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::InvalidPath);
        $fake->assertCommandNotSent('read_file');
    })->with([
        'wiki',
        '/wiki/../page.md',
        '/wiki\\page.md',
        "/wiki\0page.md",
        "/wiki\x01page.md",
        '/wiki//page.md',
        '/wiki/',
    ]);
});

describe('ls', function (): void {
    it('returns the sorted entry names of a directory', function (): void {
        $fake = new FakeFilesystemHttpFake(
            [
                '/workspaces/wsp_1/wiki/zeta.md' => 'z',
                '/workspaces/wsp_1/wiki/alpha.md' => 'a',
                '/workspaces/wsp_1/wiki/sub/x.md' => 'x',
            ],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki'],
        );

        $names = (new FakeFilesystemClient('http://fake-filesystem.test'))->listDirectory('wsp_1', '/wiki');

        expect($names)->toBe(['alpha.md', 'sub', 'zeta.md']);
    });

    it('maps a missing directory to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->listDirectory('wsp_1', '/absent'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('maps a path that is a file to conflict', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/a.md' => 'a'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->listDirectory('wsp_1', '/wiki/a.md'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });
});

describe('strict workspace cleanup listing', function (): void {
    it('does not trim direct raw child names or conflate exact empty lists with errors', function (string $response, array $expected): void {
        Http::fake([
            '*/v1/filesystem/commands/ls' => Http::response(['response' => $response, 'truncated' => false]),
        ]);

        expect(FakeFilesystemClient::fromConfig()->listWorkspaceRootForCleanup('wsp_1'))->toBe($expected);
        Http::assertSent(fn ($request) => $request['path'] === '/workspaces/wsp_1');
    })->with([
        ['artifact'."\n".' notes.md '."\n".'skills', ['artifact', ' notes.md ', 'skills']],
        ['', []],
        ['no such file or directory', ['no such file or directory']],
    ]);

    it('rejects ambiguous or truncated data before a caller can request deletion', function (string $response, bool $truncated, FakeFilesystemFailure $failure): void {
        Http::fake([
            '*/v1/filesystem/commands/ls' => Http::response(['response' => $response, 'truncated' => $truncated]),
        ]);

        $e = expectFakeFilesystemFailure(fn () => FakeFilesystemClient::fromConfig()->listWorkspaceRootForCleanup('wsp_1'));

        expect($e->failure())->toBe($failure);
    })->with([
        ['', true, FakeFilesystemFailure::Truncated],
        ["safe\n", false, FakeFilesystemFailure::MalformedResponse],
        ["safe\nsafe", false, FakeFilesystemFailure::MalformedResponse],
        ["safe\n..", false, FakeFilesystemFailure::MalformedResponse],
        ["safe\nother/child", false, FakeFilesystemFailure::MalformedResponse],
        ["safe\nname\r", false, FakeFilesystemFailure::MalformedResponse],
        [' ', false, FakeFilesystemFailure::MalformedResponse],
        ["ls: cannot access '/workspaces/wsp_2': No such file or directory", false, FakeFilesystemFailure::MalformedResponse],
        ["ls: cannot access '/workspaces/wsp_1': No such file or directory", false, FakeFilesystemFailure::NotFound],
    ]);

    it('recognizes only the precise complete recursive root deletion denial', function (string $response, string $path, bool $recursive, bool $truncated, FakeFilesystemFailure $failure): void {
        Http::fake([
            '*/v1/filesystem/commands/rm' => Http::response(['response' => $response, 'truncated' => $truncated]),
        ]);

        $e = expectFakeFilesystemFailure(fn () => FakeFilesystemClient::fromConfig()->delete('wsp_1', $path, $recursive));

        expect($e->failure())->toBe($failure);
    })->with([
        ['managed namespace access denied', '/', true, false, FakeFilesystemFailure::ManagedNamespace],
        ['managed namespace access denied', '/', false, false, FakeFilesystemFailure::Unavailable],
        ['managed namespace access denied', '/child', true, false, FakeFilesystemFailure::Unavailable],
        ['managed namespace access denied', '/', true, true, FakeFilesystemFailure::Truncated],
        ['unexpected managed namespace access denied', '/', true, false, FakeFilesystemFailure::Unavailable],
        ['managed namespace access denied ', '/', true, false, FakeFilesystemFailure::Unavailable],
    ]);
});

describe('read_file', function (): void {
    it('returns the raw content without truncation', function (): void {
        $fake = new FakeFilesystemHttpFake(
            ['/workspaces/wsp_1/wiki/a.md' => "line one\nline two\nunicode: ünïcode ✓"],
            ['/workspaces/wsp_1'],
        );

        $result = (new FakeFilesystemClient('http://fake-filesystem.test'))->readFile('wsp_1', '/wiki/a.md');

        expect($result->content)->toBe("line one\nline two\nunicode: ünïcode ✓");
        expect($result->truncated)->toBeFalse();
    });

    it('passes through the truncated flag for files over 1000 lines', function (): void {
        $content = implode("\n", range(1, 1001));
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/big.md' => $content], ['/workspaces/wsp_1']);

        $result = (new FakeFilesystemClient('http://fake-filesystem.test'))->readFile('wsp_1', '/wiki/big.md');

        expect($result->truncated)->toBeTrue();
        expect($result->content)->toBe(implode("\n", range(1, 1000)));
    });

    it('maps a missing file to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->readFile('wsp_1', '/wiki/a.md'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('maps a directory path to conflict', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->readFile('wsp_1', '/wiki'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });
});

describe('write_file', function (): void {
    it('sends the content and overwrite flag', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        (new FakeFilesystemClient('http://fake-filesystem.test'))->writeFile('wsp_1', '/wiki/a.md', 'hello', false);

        $fake->assertCommandSent('write_file', [
            'path' => '/workspaces/wsp_1/wiki/a.md',
            'content_text' => 'hello',
            'overwrite' => false,
        ]);
    });

    it('accepts an empty response on success', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/a.md' => 'old'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        (new FakeFilesystemClient('http://fake-filesystem.test'))->writeFile('wsp_1', '/wiki/a.md', 'new', true);

        $fake->assertCommandSent('write_file', [
            'path' => '/workspaces/wsp_1/wiki/a.md',
            'content_text' => 'new',
            'overwrite' => true,
        ]);
    });

    it('maps an existing file without overwrite to conflict', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/a.md' => 'old'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->writeFile('wsp_1', '/wiki/a.md', 'new', false),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });
});

describe('mkdir', function (): void {
    it('sends parents true and skips the root', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        (new FakeFilesystemClient('http://fake-filesystem.test'))->mkdir('wsp_1', '/wiki');
        (new FakeFilesystemClient('http://fake-filesystem.test'))->mkdir('wsp_1', '/');

        $fake->assertCommandSent('mkdir', ['path' => '/workspaces/wsp_1/wiki', 'parents' => true]);
        $fake->assertCommandNotSent('mkdir', ['path' => '/workspaces/wsp_1', 'parents' => true]);
    });

    it('accepts an ok response on success', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        (new FakeFilesystemClient('http://fake-filesystem.test'))->mkdir('wsp_1', '/wiki');

        $fake->assertCommandSent('mkdir', ['path' => '/workspaces/wsp_1/wiki', 'parents' => true]);
    });

    it('maps a file at the target path to conflict', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki' => 'a file'], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->mkdir('wsp_1', '/wiki'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });
});

describe('get_file_metadata', function (): void {
    it('parses the metadata block for files', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/a.md' => '12345'], ['/workspaces/wsp_1']);

        $metadata = (new FakeFilesystemClient('http://fake-filesystem.test'))->metadata('wsp_1', '/wiki/a.md');

        expect($metadata->path)->toBe('/wiki/a.md');
        expect($metadata->size)->toBe(5);
        expect($metadata->type)->toBe('file');
        expect($metadata->modifiedAt)->not->toBeNull();
        expect($metadata->modifiedAt->format('Y-m-d H:i:s'))->toBe('2026-08-17 14:01:00');
    });

    it('parses the metadata block for directories', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $metadata = (new FakeFilesystemClient('http://fake-filesystem.test'))->metadata('wsp_1', '/wiki');

        expect($metadata->type)->toBe('directory');
        expect($metadata->size)->toBe(0);
    });

    it('parses an rfc3339 modified timestamp', function (): void {
        Http::fake([
            '*/v1/filesystem/commands/get_file_metadata' => Http::response([
                'response' => "Size: 7\nType: file\nModified: 2026-08-17T14:01:00Z",
                'truncated' => false,
            ]),
        ]);

        $metadata = (new FakeFilesystemClient('http://fake-filesystem.test'))->metadata('wsp_1', '/wiki/a.md');

        expect($metadata->modifiedAt)->not->toBeNull();
        expect($metadata->modifiedAt->toIso8601String())->toBe('2026-08-17T14:01:00+00:00');
    });

    it('maps a missing path to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->metadata('wsp_1', '/absent'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('maps an invalid metadata block to malformed response', function (): void {
        Http::fake([
            '*/v1/filesystem/commands/get_file_metadata' => Http::response([
                'response' => "Size: nope\nModified: 2026-08-17 14:01:00",
                'truncated' => false,
            ]),
        ]);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->metadata('wsp_1', '/wiki/a.md'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::MalformedResponse);
    });
});

describe('rm', function (): void {
    it('sends the recursive flag', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/a.md' => 'a'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        (new FakeFilesystemClient('http://fake-filesystem.test'))->delete('wsp_1', '/wiki/a.md', true);

        $fake->assertCommandSent('rm', ['path' => '/workspaces/wsp_1/wiki/a.md', 'recursive' => true]);
    });

    it('accepts an ok response on success', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/a.md' => 'a'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        (new FakeFilesystemClient('http://fake-filesystem.test'))->delete('wsp_1', '/wiki/a.md', false);

        $fake->assertCommandSent('rm', ['path' => '/workspaces/wsp_1/wiki/a.md', 'recursive' => false]);
    });

    it('maps a missing path to not found', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->delete('wsp_1', '/absent', false),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });
});

describe('convert_file', function (): void {
    it('sends the source, destination and overwrite flag', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/a.md' => 'a'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        (new FakeFilesystemClient('http://fake-filesystem.test'))->convertFile('wsp_1', '/wiki/a.md', '/wiki/.a-x.pdf', true);

        $fake->assertCommandSent('convert_file', [
            'source' => '/workspaces/wsp_1/wiki/a.md',
            'destination' => '/workspaces/wsp_1/wiki/.a-x.pdf',
            'overwrite' => true,
        ]);
    });

    it('defaults overwrite to false', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/a.md' => 'a'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        (new FakeFilesystemClient('http://fake-filesystem.test'))->convertFile('wsp_1', '/wiki/a.md', '/wiki/.a-x.pdf');

        $fake->assertCommandSent('convert_file', [
            'source' => '/workspaces/wsp_1/wiki/a.md',
            'destination' => '/workspaces/wsp_1/wiki/.a-x.pdf',
            'overwrite' => false,
        ]);
    });

    it('maps a missing source to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->convertFile('wsp_1', '/absent.md', '/wiki/.absent-x.pdf'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('maps a source that is a directory to conflict', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->convertFile('wsp_1', '/wiki', '/wiki/.wiki-x.pdf'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });

    it('maps an existing destination without overwrite to conflict', function (): void {
        $fake = new FakeFilesystemHttpFake(
            ['/workspaces/wsp_1/wiki/a.md' => 'a', '/workspaces/wsp_1/wiki/.a-x.pdf' => 'old'],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki'],
        );

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->convertFile('wsp_1', '/wiki/a.md', '/wiki/.a-x.pdf'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });

    it('maps an unknown converter error text to unavailable', function (): void {
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/wiki/a.md' => 'a'], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);
        $fake->conversionError = 'unsupported format pair';

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->convertFile('wsp_1', '/wiki/a.md', '/wiki/.a-x.pdf'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Unavailable);
    });

    it('maps a non-success http status to unavailable', function (): void {
        Http::fake([
            '*/v1/filesystem/commands/convert_file' => Http::response(['response' => 'boom'], 500),
        ]);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->convertFile('wsp_1', '/wiki/a.md', '/wiki/.a-x.pdf'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Unavailable);
    });
});

describe('binary download', function (): void {
    it('returns the raw bytes and detected content type', function (): void {
        $fake = new FakeFilesystemHttpFake(
            ['/workspaces/wsp_1/docs/plan.pdf' => "%PDF-1.7\nfixture"],
            ['/workspaces/wsp_1', '/workspaces/wsp_1/docs'],
        );

        $result = (new FakeFilesystemClient('http://fake-filesystem.test'))->downloadBinary('wsp_1', '/docs/plan.pdf');

        expect($result['content'])->toBe("%PDF-1.7\nfixture");
        expect($result['contentType'])->toBe('application/pdf');
        $fake->assertBinaryRequested('/workspaces/wsp_1/docs/plan.pdf');
    });

    it('maps a missing path envelope to not found', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->downloadBinary('wsp_1', '/absent.md'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::NotFound);
    });

    it('maps a directory envelope to conflict', function (): void {
        new FakeFilesystemHttpFake([], ['/workspaces/wsp_1', '/workspaces/wsp_1/wiki']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->downloadBinary('wsp_1', '/wiki'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Conflict);
    });

    it('maps an unknown error envelope to unavailable', function (): void {
        Http::fake([
            '*/v1/filesystem/binary*' => Http::response(
                ['response' => 'binary: /workspaces/wsp_1/x: boom'],
                200,
                ['Content-Type' => 'application/json'],
            ),
        ]);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->downloadBinary('wsp_1', '/x'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Unavailable);
    });

    it('maps a non-success http status to unavailable', function (): void {
        Http::fake([
            '*/v1/filesystem/binary*' => Http::response(['response' => 'internal server error'], 500),
        ]);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->downloadBinary('wsp_1', '/x'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Unavailable);
    });

    it('rejects bodies over the binary size cap', function (): void {
        config()->set('envai.fake_filesystem.limits.max_binary_bytes', 32);
        new FakeFilesystemHttpFake(['/workspaces/wsp_1/big.bin' => str_repeat('x', 64)], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->downloadBinary('wsp_1', '/big.bin'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Truncated);
    });

    it('rejects an advertised content length over the cap without reading the body', function (): void {
        config()->set('envai.fake_filesystem.limits.max_binary_bytes', 32);
        $fake = new FakeFilesystemHttpFake(['/workspaces/wsp_1/huge.bin' => 'tiny'], ['/workspaces/wsp_1']);
        $fake->binaryContentLengthOverrides['/workspaces/wsp_1/huge.bin'] = 1024 * 1024;

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->downloadBinary('wsp_1', '/huge.bin'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Truncated);
    });

    it('aborts mid-stream once the accumulated body exceeds the cap', function (): void {
        config()->set('envai.fake_filesystem.limits.max_binary_bytes', 128 * 1024);
        $fake = new FakeFilesystemHttpFake(
            ['/workspaces/wsp_1/huge.bin' => str_repeat('x', (128 * 1024) + 1)],
            ['/workspaces/wsp_1'],
        );
        $fake->binaryWithoutContentLength['/workspaces/wsp_1/huge.bin'] = true;

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->downloadBinary('wsp_1', '/huge.bin'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Truncated);
    });

    it('treats a json file whose body is not an envelope as success', function (): void {
        Http::fake([
            '*/v1/filesystem/binary*' => Http::response(
                '{"name": "config", "enabled": true}',
                200,
                ['Content-Type' => 'application/json'],
            ),
        ]);

        $result = (new FakeFilesystemClient('http://fake-filesystem.test'))->downloadBinary('wsp_1', '/config.json');

        expect($result['content'])->toBe('{"name": "config", "enabled": true}');
    });
});

describe('transport errors', function (): void {
    it('maps an invalid json envelope to malformed response', function (): void {
        Http::fake([
            '*/v1/filesystem/commands/read_file' => Http::response('this is not json', 200),
        ]);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->readFile('wsp_1', '/wiki/a.md'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::MalformedResponse);
    });

    it('rejects envelopes without a response field', function (): void {
        Http::fake([
            '*/v1/filesystem/commands/read_file' => Http::response(['truncated' => false], 200),
        ]);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->readFile('wsp_1', '/wiki/a.md'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::MalformedResponse);
    });

    it('maps a non-success http status to unavailable', function (): void {
        Http::fake([
            '*/v1/filesystem/commands/read_file' => Http::response(['response' => 'boom'], 500),
        ]);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->readFile('wsp_1', '/wiki/a.md'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Unavailable);
    });

    it('maps a connection error to unavailable', function (): void {
        Http::fake([
            '*/v1/filesystem/commands/read_file' => fn () => throw new ConnectionException('connection refused'),
        ]);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->readFile('wsp_1', '/wiki/a.md'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Unavailable);
    });

    it('fails with unavailable when the service is not configured', function (): void {
        config()->set('envai.fake_filesystem.api_url', '');
        Http::fake();

        $e = expectFakeFilesystemFailure(
            fn () => FakeFilesystemClient::fromConfig()->readFile('wsp_1', '/wiki/a.md'),
        );

        expect($e->failure())->toBe(FakeFilesystemFailure::Unavailable);
        Http::assertNothingSent();
    });

    it('never leaks raw vfs error text in the exception message', function (): void {
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/wsp_1']);

        $e = expectFakeFilesystemFailure(
            fn () => (new FakeFilesystemClient('http://fake-filesystem.test'))->readFile('wsp_1', '/absent.md'),
        );

        expect($e->getMessage())->toContain('read_file');
        expect($e->getMessage())->not->toContain('No such file or directory');
        expect($e->getMessage())->not->toContain('/workspaces/wsp_1');
    });
});
