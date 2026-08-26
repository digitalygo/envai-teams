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

describe('Update workspace file endpoint', function (): void {
    it('updates an existing file and returns the descriptor', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([$prefix.'/wiki/guide.md' => 'old'], [$prefix, $prefix.'/wiki']);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
            'content' => 'new',
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.path', 'wiki/guide.md')
            ->assertJsonPath('data.name', 'guide.md')
            ->assertJsonPath('data.type', 'file')
            ->assertJsonPath('data.size', strlen('new'))
            ->assertJsonPath('data.mime_type', 'text/markdown')
            ->assertJsonMissingPath('data.content')
            ->assertJsonMissingPath('data.entries');

        $fake->assertCommandSent('write_file', [
            'path' => $prefix.'/wiki/guide.md',
            'content_text' => 'new',
            'overwrite' => true,
        ]);
    });

    it('round-trips an updated file through index', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/wiki/guide.md' => 'old'], [$prefix, $prefix.'/wiki']);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
            'content' => 'new',
        ])->assertOk();

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki/guide.md")
            ->assertOk()
            ->assertJsonPath('data.content', 'new');
    });

    it('updates MEMORY.md within the cap', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/MEMORY.md' => 'old'], [$prefix]);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => str_repeat('a', 12000),
        ])->assertOk();
    });

    it('enforces the MEMORY.md 12000 character cap on update', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([$prefix.'/MEMORY.md' => 'old'], [$prefix]);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => str_repeat('a', 12001),
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect($fake->payloads('write_file'))->toBeEmpty();
    });

    it('maps a missing file to 404', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/absent.md',
            'content' => 'new',
        ])
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'file_not_found');
    });

    it('maps a directory target to 409', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey(), '/workspaces/'.$workspace->getKey().'/wiki']);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki',
            'content' => 'new',
        ])
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'file_conflict');
    });

    it('rejects a missing or empty content', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
            'content' => '',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('rejects the filesystem root as target', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/',
            'content' => 'new',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        new FakeFilesystemHttpFake;

        $this->putJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files', [
            'path' => '/wiki/guide.md',
            'content' => 'new',
        ])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/MEMORY.md' => 'old'], [$prefix]);
        [, $token] = app(ApiKeyService::class)->create($user, 'CI token');

        $this->withToken($token)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => 'fresh',
        ])
            ->assertOk()
            ->assertJsonPath('data.name', 'MEMORY.md');
    });

    it('returns 403 for a foreign workspace without vfs calls', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($intruder)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/wiki/guide.md',
            'content' => 'new',
        ])
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied');

        expect($fake->payloads('write_file'))->toBeEmpty();
        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });

    it('returns 404 for a non-existent workspace without vfs calls', function (): void {
        $user = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($user)->putJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files', [
            'path' => '/wiki/guide.md',
            'content' => 'new',
        ])
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('write_file'))->toBeEmpty();
    });
});
