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

describe('Create workspace file endpoint', function (): void {
    it('creates a wiki page and returns the descriptor without content', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
            'content' => '# Guide',
        ]);

        $response
            ->assertStatus(201)
            ->assertJsonPath('data.path', 'wiki/guide.md')
            ->assertJsonPath('data.name', 'guide.md')
            ->assertJsonPath('data.type', 'file')
            ->assertJsonPath('data.size', strlen('# Guide'))
            ->assertJsonPath('data.mime_type', 'text/markdown')
            ->assertJsonMissingPath('data.content')
            ->assertJsonMissingPath('data.entries');

        $fake->assertCommandSent('write_file', [
            'path' => $prefix.'/wiki/guide.md',
            'content_text' => '# Guide',
            'overwrite' => false,
        ]);
        $fake->assertCommandSent('mkdir', ['path' => $prefix.'/wiki', 'parents' => true]);
    });

    it('round-trips a created file through index', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
            'content' => '# Guide',
        ])->assertStatus(201);

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki/guide.md")
            ->assertOk()
            ->assertJsonPath('data.content', '# Guide');
    });

    it('creates a nested file under skills with parent mkdir', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/skills/sub/deep.md',
            'content' => 'deep',
        ])->assertStatus(201);

        $fake->assertCommandSent('mkdir', ['path' => $prefix.'/skills/sub', 'parents' => true]);
        $fake->assertCommandSent('write_file', [
            'path' => $prefix.'/skills/sub/deep.md',
            'content_text' => 'deep',
            'overwrite' => false,
        ]);
    });

    it('creates MEMORY.md without a parent mkdir', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => 'facts',
        ])->assertStatus(201);

        $fake->assertCommandNotSent('mkdir');
        $fake->assertCommandSent('write_file', [
            'path' => $prefix.'/MEMORY.md',
            'content_text' => 'facts',
            'overwrite' => false,
        ]);
    });

    it('enforces the MEMORY.md 12000 character cap', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => str_repeat('a', 12001),
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect($fake->payloads('write_file'))->toBeEmpty();
    });

    it('accepts MEMORY.md content at the cap boundary', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => str_repeat('a', 12000),
        ])->assertStatus(201);
    });

    it('does not apply the memory cap to other files', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/long.md',
            'content' => str_repeat('a', 12001),
        ])->assertStatus(201);
    });

    it('maps a duplicate create to 409', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([$prefix.'/wiki/guide.md' => 'old'], [$prefix, $prefix.'/wiki']);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
            'content' => 'new',
        ])
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'file_conflict');

        expect($fake->payloads('write_file'))->toBeEmpty();
    });

    it('rejects a missing or empty content', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
            'content' => '',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('rejects a missing path and the filesystem root', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'content' => 'facts',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/',
            'content' => 'facts',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('rejects a path with traversal', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/../secret.md',
            'content' => 'facts',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        new FakeFilesystemHttpFake;

        $this->postJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files', [
            'path' => '/wiki/guide.md',
            'content' => '# Guide',
        ])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);
        [, $token] = app(ApiKeyService::class)->create($user, 'CI token');

        $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => 'facts',
        ])
            ->assertStatus(201)
            ->assertJsonPath('data.name', 'MEMORY.md');
    });

    it('returns 403 for a foreign workspace without vfs calls', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($intruder)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
            'content' => '# Guide',
        ])
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied');

        expect($fake->payloads('write_file'))->toBeEmpty();
        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });

    it('returns 404 for a non-existent workspace without vfs calls', function (): void {
        $user = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($user)->postJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files', [
            'path' => '/wiki/guide.md',
            'content' => '# Guide',
        ])
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('write_file'))->toBeEmpty();
    });
});
