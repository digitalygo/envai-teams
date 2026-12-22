<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Str;
use Tests\Support\FakeFilesystemHttpFake;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    config()->set('envai.fake_filesystem.api_url', 'http://vfs.test');
});

describe('Update workspace file endpoint', function (): void {
    it('updates an existing file and returns the descriptor', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([$prefix.'/docs/guide.md' => 'old'], [$prefix, $prefix.'/docs']);

        $response = $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
            'content' => 'new',
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.path', 'docs/guide.md')
            ->assertJsonPath('data.name', 'guide.md')
            ->assertJsonPath('data.type', 'file')
            ->assertJsonPath('data.size', strlen('new'))
            ->assertJsonPath('data.mime_type', 'text/markdown')
            ->assertJsonMissingPath('data.content')
            ->assertJsonMissingPath('data.entries');

        $fake->assertCommandSent('write_file', [
            'path' => $prefix.'/docs/guide.md',
            'content_text' => 'new',
            'overwrite' => true,
        ]);
    });

    it('round-trips an updated file through index', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/docs/guide.md' => 'old'], [$prefix, $prefix.'/docs']);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
            'content' => 'new',
        ])->assertOk();

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/docs/guide.md")
            ->assertOk()
            ->assertJsonPath('data.content', 'new');
    });

    it('keeps a legacy workspace skill readable but requires a description on save', function (): void {
        [$user, $workspace] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        $path = '/skills/legacy.md';
        $fake = new FakeFilesystemHttpFake([$prefix.$path => '# Legacy'], [$prefix, $prefix.'/skills']);
        $url = "/api/v1/workspaces/{$workspace->getKey()}/files";
        $this->actingAs($user)->getJson($url.'?path='.$path)->assertOk()
            ->assertJsonPath('data.content', '# Legacy');

        $this->putJson($url, ['path' => $path, 'content' => '# Missing description'])
            ->assertUnprocessable()->assertJsonStructure(['error' => ['details' => ['content']]]);
        $fake->assertCommandNotSent('write_file');

        $valid = "---\ndescription: Use for upgrades.\n---\n# Repaired";
        $this->putJson($url, ['path' => $path, 'content' => $valid])->assertOk();
        $fake->assertCommandSent('write_file', [
            'path' => $prefix.$path,
            'content_text' => $valid,
            'overwrite' => true,
        ]);
    });

    it('updates MEMORY.md within the cap', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/MEMORY.md' => 'old'], [$prefix]);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => str_repeat('a', 24000),
        ])->assertOk();
    });

    it('enforces the MEMORY.md 24000 character cap on update', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([$prefix.'/MEMORY.md' => 'old'], [$prefix]);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => str_repeat('a', 24001),
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect($fake->payloads('write_file'))->toBeEmpty();
    });

    it('maps a missing file to 404', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/absent.md',
            'content' => 'new',
        ])
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'file_not_found');
    });

    it('maps a directory target to 409', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey(), '/workspaces/'.$workspace->getKey().'/docs']);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs',
            'content' => 'new',
        ])
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'file_conflict');
    });

    it('rejects a missing or empty content', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $this->actingAs($user)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
            'content' => '',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('rejects the filesystem root as target', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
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
            'path' => '/docs/guide.md',
            'content' => 'new',
        ])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/MEMORY.md' => 'old'], [$prefix]);

        $this->withToken($token)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => 'fresh',
        ])
            ->assertOk()
            ->assertJsonPath('data.name', 'MEMORY.md');
    });

    it('returns 403 for a foreign workspace without vfs calls', function (): void {
        $owner = User::factory()->create();
        $workspace = WikiFixtures::humanTenant($owner)[1];
        $intruder = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($intruder)->putJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
            'content' => 'new',
        ])
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('write_file'))->toBeEmpty();
        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });

    it('returns 404 for a non-existent workspace without vfs calls', function (): void {
        $user = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($user)->putJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files', [
            'path' => '/docs/guide.md',
            'content' => 'new',
        ])
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('write_file'))->toBeEmpty();
    });
});
