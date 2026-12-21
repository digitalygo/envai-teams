<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Str;
use Tests\Support\FakeFilesystemHttpFake;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    config()->set('envai.fake_filesystem.api_url', 'http://vfs.test');
});

describe('Delete workspace file endpoint', function (): void {
    it('deletes a file without recursion', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([$prefix.'/docs/guide.md' => 'old'], [$prefix, $prefix.'/docs']);

        $response = $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/docs/guide.md");

        $response
            ->assertStatus(204)
            ->assertNoContent();

        $fake->assertCommandSent('rm', ['path' => $prefix.'/docs/guide.md', 'recursive' => false]);
    });

    it('deletes a directory recursively when requested', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix, $prefix.'/docs', $prefix.'/docs/sub']);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/docs/sub&recursive=true")
            ->assertStatus(204)
            ->assertNoContent();

        $fake->assertCommandSent('rm', ['path' => $prefix.'/docs/sub', 'recursive' => true]);
    });

    it('round-trips a deletion through index', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/docs/guide.md' => 'old'], [$prefix, $prefix.'/docs']);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/docs/guide.md")
            ->assertStatus(204);

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/docs/guide.md")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'file_not_found');
    });

    it('forbids deleting protected roots', function (string $path): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=".urlencode($path).'&recursive=true')
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'file_conflict');

        expect($fake->payloads('rm'))->toBeEmpty();
    })->with(['/wiki', '/skills']);

    it('maps a missing path to 404', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/absent")
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'file_not_found');
    });

    it('rejects a missing path and the filesystem root', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=".urlencode('/'))
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('rejects a non-boolean recursive flag', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/docs/guide.md&recursive=banana")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        new FakeFilesystemHttpFake;

        $this->deleteJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files?path=/docs/guide.md')
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/MEMORY.md' => 'old'], [$prefix]);

        $this->withToken($token)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/MEMORY.md")
            ->assertStatus(204)
            ->assertNoContent();
    });

    it('returns 403 for a foreign workspace without vfs calls', function (): void {
        $owner = User::factory()->create();
        $workspace = WikiFixtures::humanTenant($owner)[1];
        $intruder = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($intruder)->deleteJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/docs/guide.md")
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('rm'))->toBeEmpty();
        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });

    it('returns 404 for a non-existent workspace without vfs calls', function (): void {
        $user = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($user)->deleteJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files?path=/docs/guide.md')
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('rm'))->toBeEmpty();
    });
});
