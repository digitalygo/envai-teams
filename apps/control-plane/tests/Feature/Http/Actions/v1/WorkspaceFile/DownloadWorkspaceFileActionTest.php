<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Services\Auth\ApiKeyService;
use Illuminate\Support\Str;
use Tests\Support\FakeFilesystemHttpFake;

beforeEach(function (): void {
    config()->set('envai.fake_filesystem.api_url', 'http://vfs.test');
});

describe('Download workspace file endpoint', function (): void {
    it('downloads a markdown file with attachment headers', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $content = "# Guide\n\nSome markdown body.";
        $fake = new FakeFilesystemHttpFake([$prefix.'/wiki/page.md' => $content], [$prefix, $prefix.'/wiki']);

        $response = $this->actingAs($user)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=/wiki/page.md");

        $response
            ->assertOk()
            ->assertHeader('Content-Type', 'text/markdown; charset=utf-8')
            ->assertHeader('Content-Disposition', 'attachment; filename="page.md"')
            ->assertHeader('Content-Length', (string) strlen($content))
            ->assertHeader('X-Content-Type-Options', 'nosniff');

        expect($response->content())->toBe($content);

        $fake->assertBinaryRequested($prefix.'/wiki/page.md');
        $fake->assertCommandNotSent('read_file');
    });

    it('downloads a plain text file as text/plain', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $content = 'hello plain text';
        new FakeFilesystemHttpFake([$prefix.'/notes/readme.txt' => $content], [$prefix, $prefix.'/notes']);

        $response = $this->actingAs($user)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=/notes/readme.txt");

        $response
            ->assertOk()
            ->assertHeader('Content-Type', 'text/plain; charset=utf-8')
            ->assertHeader('Content-Disposition', 'attachment; filename="readme.txt"');

        expect($response->content())->toBe($content);
    });

    it('falls back to octet-stream for an unknown extension', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $content = "\x00\x01\x02\x03";
        new FakeFilesystemHttpFake([$prefix.'/data/blob.xyz' => $content], [$prefix, $prefix.'/data']);

        $response = $this->actingAs($user)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=/data/blob.xyz");

        $response
            ->assertOk()
            ->assertHeader('Content-Type', 'application/octet-stream')
            ->assertHeader('Content-Disposition', 'attachment; filename="blob.xyz"');

        expect($response->content())->toBe($content);
    });

    it('sanitizes unsafe characters from the attachment filename', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/wiki/we"ird.md' => '# Weird'], [$prefix, $prefix.'/wiki']);

        $this->actingAs($user)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=/wiki/we%22ird.md")
            ->assertOk()
            ->assertHeader('Content-Disposition', 'attachment; filename="weird.md"');
    });

    it('maps a missing file to 404', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=/absent.md")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'file_not_found');
    });

    it('maps a directory to 409 without reading content', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix, $prefix.'/wiki']);

        $this->actingAs($user)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=/wiki")
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'file_conflict');

        $fake->assertCommandSent('get_file_metadata', ['path' => $prefix.'/wiki']);
        $fake->assertCommandNotSent('read_file');
        expect($fake->binaryRequests())->toBeEmpty();
    });

    it('rejects a download that exceeds the binary size cap', function (): void {
        config()->set('envai.fake_filesystem.limits.max_binary_bytes', 32);

        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $content = str_repeat('x', 64);
        new FakeFilesystemHttpFake([$prefix.'/big.txt' => $content], [$prefix]);

        $this->actingAs($user)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=/big.txt")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'file_too_large');
    });

    it('rejects traversal and malformed paths', function (string $path): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=".urlencode($path))
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    })->with(['../wiki', '/wiki/../a.md', '/wiki/', '/wiki//a.md', 'wiki']);

    it('rejects the filesystem root', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=".urlencode('/'))
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('requires the path query parameter', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        new FakeFilesystemHttpFake;

        $this->getJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files/download?path=/wiki/page.md')
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $content = 'secret facts';
        new FakeFilesystemHttpFake([$prefix.'/MEMORY.md' => $content], [$prefix]);
        [, $token] = app(ApiKeyService::class)->create($user, 'CI token');

        $response = $this->withToken($token)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=/MEMORY.md");

        $response
            ->assertOk()
            ->assertHeader('Content-Type', 'text/markdown; charset=utf-8');

        expect($response->content())->toBe($content);
    });

    it('returns 403 for a foreign workspace without vfs calls', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($intruder)->get("/api/v1/workspaces/{$workspace->getKey()}/files/download?path=/wiki/page.md")
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied');

        expect($fake->payloads('read_file'))->toBeEmpty();
        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });

    it('returns 404 for a non-existent workspace without vfs calls', function (): void {
        $user = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($user)->get('/api/v1/workspaces/wsp_'.Str::ulid().'/files/download?path=/wiki/page.md')
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });
});
