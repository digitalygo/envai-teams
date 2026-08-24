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

describe('Index workspace file endpoint', function (): void {
    it('lists a wiki directory with entry descriptors', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake(
            [
                $prefix.'/wiki/alpha.md' => '# Alpha',
                $prefix.'/wiki/sub/deep.md' => '# Deep',
            ],
            [$prefix, $prefix.'/wiki', $prefix.'/wiki/sub'],
        );

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki");

        $response
            ->assertOk()
            ->assertJsonPath('data.path', 'wiki')
            ->assertJsonPath('data.name', 'wiki')
            ->assertJsonPath('data.type', 'directory')
            ->assertJsonMissingPath('data.content')
            ->assertJsonCount(2, 'data.entries');

        $entries = $response->json('data.entries');

        expect($entries[0]['name'])->toBe('alpha.md');
        expect($entries[0]['path'])->toBe('wiki/alpha.md');
        expect($entries[0]['type'])->toBe('file');
        expect($entries[0]['size'])->toBe(strlen('# Alpha'));
        expect($entries[0]['mime_type'])->toBe('text/markdown');
        expect($entries[0]['modified_at'])->toBe('2026-08-17T14:01:00+00:00');
        expect($entries[0])->not->toHaveKey('content');
        expect($entries[1]['name'])->toBe('sub');
        expect($entries[1]['type'])->toBe('directory');
        expect($entries[1]['mime_type'])->toBeNull();
    });

    it('returns the file content for a file path', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/wiki/guide.md' => '# Guide'], [$prefix, $prefix.'/wiki']);

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki/guide.md");

        $response
            ->assertOk()
            ->assertJsonPath('data.path', 'wiki/guide.md')
            ->assertJsonPath('data.name', 'guide.md')
            ->assertJsonPath('data.type', 'file')
            ->assertJsonPath('data.size', strlen('# Guide'))
            ->assertJsonPath('data.mime_type', 'text/markdown')
            ->assertJsonPath('data.modified_at', '2026-08-17T14:01:00+00:00')
            ->assertJsonPath('data.content', '# Guide')
            ->assertJsonMissingPath('data.entries');
    });

    it('lists the workspace root via allowRoot', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake(
            [$prefix.'/MEMORY.md' => 'facts', $prefix.'/wiki/a.md' => 'a'],
            [$prefix, $prefix.'/wiki', $prefix.'/skills'],
        );

        $response = $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=".urlencode('/'));

        $response
            ->assertOk()
            ->assertJsonPath('data.type', 'directory')
            ->assertJsonCount(3, 'data.entries');

        $names = collect($response->json('data.entries'))->pluck('name')->all();

        expect($names)->toBe(['MEMORY.md', 'skills', 'wiki']);
    });

    it('rejects a path without a leading slash', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=wiki")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('rejects traversal and malformed paths', function (string $path): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=".urlencode($path))
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    })->with(['../wiki', '/wiki/../a.md', '/wiki/', '/wiki//a.md']);

    it('requires the path query parameter', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('maps a missing file to 404', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/absent")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'file_not_found');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        new FakeFilesystemHttpFake;

        $this->getJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files?path=/wiki')
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/MEMORY.md' => 'facts'], [$prefix]);
        [, $token] = app(ApiKeyService::class)->create($user, 'CI token');

        $this->withToken($token)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/MEMORY.md")
            ->assertOk()
            ->assertJsonPath('data.content', 'facts');
    });

    it('returns 403 for a foreign workspace without vfs calls', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($intruder)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki")
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied');

        expect($fake->payloads('ls'))->toBeEmpty();
        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });

    it('returns 404 for a non-existent workspace without vfs calls', function (): void {
        $user = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($user)->getJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files?path=/wiki')
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });
});
