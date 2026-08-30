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

describe('Delete workspace file endpoint', function (): void {
    it('deletes a file without recursion', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([$prefix.'/wiki/guide.md' => 'old'], [$prefix, $prefix.'/wiki']);

        $response = $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki/guide.md");

        $response
            ->assertStatus(204)
            ->assertNoContent();

        $fake->assertCommandSent('rm', ['path' => $prefix.'/wiki/guide.md', 'recursive' => false]);
    });

    it('deletes a directory recursively when requested', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix, $prefix.'/wiki', $prefix.'/wiki/sub']);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki/sub&recursive=true")
            ->assertStatus(204)
            ->assertNoContent();

        $fake->assertCommandSent('rm', ['path' => $prefix.'/wiki/sub', 'recursive' => true]);
    });

    it('round-trips a deletion through index', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/wiki/guide.md' => 'old'], [$prefix, $prefix.'/wiki']);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki/guide.md")
            ->assertStatus(204);

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki/guide.md")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'file_not_found');
    });

    it('forbids deleting protected roots', function (string $path): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=".urlencode($path).'&recursive=true')
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'file_conflict');

        expect($fake->payloads('rm'))->toBeEmpty();
    })->with(['/wiki', '/skills', '/artifact']);

    it('maps a missing path to 404', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/absent")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'file_not_found');
    });

    it('rejects a missing path and the filesystem root', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=".urlencode('/'))
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('rejects a non-boolean recursive flag', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki/guide.md&recursive=banana")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        new FakeFilesystemHttpFake;

        $this->deleteJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files?path=/wiki/guide.md')
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/MEMORY.md' => 'old'], [$prefix]);
        [, $token] = app(ApiKeyService::class)->create($user, 'CI token');

        $this->withToken($token)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/MEMORY.md")
            ->assertStatus(204)
            ->assertNoContent();
    });

    it('returns 403 for a foreign workspace without vfs calls', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($intruder)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/wiki/guide.md")
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied');

        expect($fake->payloads('rm'))->toBeEmpty();
        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });

    it('returns 404 for a non-existent workspace without vfs calls', function (): void {
        $user = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($user)->deleteJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files?path=/wiki/guide.md')
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('rm'))->toBeEmpty();
    });
});
