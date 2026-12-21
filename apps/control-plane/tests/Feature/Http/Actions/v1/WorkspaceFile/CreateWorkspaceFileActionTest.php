<?php

declare(strict_types=1);

use App\Models\User;
use Illuminate\Support\Str;
use Tests\Support\FakeFilesystemHttpFake;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    config()->set('envai.fake_filesystem.api_url', 'http://vfs.test');
});

describe('Create workspace file endpoint', function (): void {
    it('creates a workspace file and returns the descriptor without content', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix]);

        $response = $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
            'content' => '# Guide',
        ]);

        $response
            ->assertStatus(201)
            ->assertJsonPath('data.path', 'docs/guide.md')
            ->assertJsonPath('data.name', 'guide.md')
            ->assertJsonPath('data.type', 'file')
            ->assertJsonPath('data.size', strlen('# Guide'))
            ->assertJsonPath('data.mime_type', 'text/markdown')
            ->assertJsonMissingPath('data.content')
            ->assertJsonMissingPath('data.entries');

        $fake->assertCommandSent('write_file', [
            'path' => $prefix.'/docs/guide.md',
            'content_text' => '# Guide',
            'overwrite' => false,
        ]);
        $fake->assertCommandSent('mkdir', ['path' => $prefix.'/docs', 'parents' => true]);
    });

    it('round-trips a created file through index', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
            'content' => '# Guide',
        ])->assertStatus(201);

        $this->actingAs($user)->getJson("/api/v1/workspaces/{$workspace->getKey()}/files?path=/docs/guide.md")
            ->assertOk()
            ->assertJsonPath('data.content', '# Guide');
    });

    it('creates a nested file under skills with parent mkdir', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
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

    it('requires a non-blank YAML string description when creating a skill file', function (): void {
        [$user, $workspace] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix]);
        $url = "/api/v1/workspaces/{$workspace->getKey()}/files";

        foreach ([
            '# No frontmatter',
            "---\ndescription: incomplete",
            "---\nname: no-description\n---",
            "---\ndescription: \"\u{00a0}\u{200B}\u{2003}\"\n---",
            "---\ndescription: 123\n---",
            "---\ndescription: [one, two]\n---",
            "---\ndescription: first\ndescription: second\n---",
            "---\nname: &label Example\ndescription: *label\n---",
            "---\ndescription: !custom example\n---",
            "---\ndescription: ".str_repeat('x', 8192)."\n---",
        ] as $invalid) {
            $this->actingAs($user)->postJson($url, ['path' => '/skills/new/SKILL.md', 'content' => $invalid])
                ->assertUnprocessable()->assertJsonStructure(['error' => ['details' => ['content']]]);
        }
        $fake->assertCommandNotSent('write_file');

        $valid = "\xef\xbb\xbf---\r\nname: review\r\ndescription: |-\r\n  Verify releases\r\n  ---\r\n  after building\r\n---\r\n# Review";
        $this->actingAs($user)->postJson($url, ['path' => '/skills/new/SKILL.md', 'content' => $valid])->assertCreated();
        $fake->assertCommandSent('write_file', [
            'path' => $prefix.'/skills/new/SKILL.md',
            'content_text' => $valid,
            'overwrite' => false,
        ]);

        $this->actingAs($user)->postJson($url, ['path' => '/skills/old-layout.md', 'content' => '# Missing'])->assertUnprocessable();
        $this->actingAs($user)->postJson($url, ['path' => '/skills/old-layout.md', 'content' => "---\ndescription: Helps with checkout.\n---\n# Save"])->assertCreated();
    });

    it('creates MEMORY.md without a parent mkdir', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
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

    it('enforces the MEMORY.md 24000 character cap', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $fake = new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => str_repeat('a', 24001),
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect($fake->payloads('write_file'))->toBeEmpty();
    });

    it('accepts MEMORY.md content at the cap boundary', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => str_repeat('a', 24000),
        ])->assertStatus(201);
    });

    it('does not apply the memory cap to other files', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/long.md',
            'content' => str_repeat('a', 24001),
        ])->assertStatus(201);
    });

    it('maps a duplicate create to 409', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([$prefix.'/docs/guide.md' => 'old'], [$prefix, $prefix.'/docs']);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
            'content' => 'new',
        ])
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'file_conflict');

        expect($fake->payloads('write_file'))->toBeEmpty();
    });

    it('rejects a missing or empty content', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
            'content' => '',
        ])
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('rejects a missing path and the filesystem root', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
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
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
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
            'path' => '/docs/guide.md',
            'content' => '# Guide',
        ])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key', function (): void {
        [$user, $workspace, $token] = WikiFixtures::humanTenant();
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->withToken($token)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/MEMORY.md',
            'content' => 'facts',
        ])
            ->assertStatus(201)
            ->assertJsonPath('data.name', 'MEMORY.md');
    });

    it('returns 403 for a foreign workspace without vfs calls', function (): void {
        $owner = User::factory()->create();
        $workspace = WikiFixtures::humanTenant($owner)[1];
        $intruder = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($intruder)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files", [
            'path' => '/docs/guide.md',
            'content' => '# Guide',
        ])
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('write_file'))->toBeEmpty();
        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });

    it('returns 404 for a non-existent workspace without vfs calls', function (): void {
        $user = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($user)->postJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files', [
            'path' => '/docs/guide.md',
            'content' => '# Guide',
        ])
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('write_file'))->toBeEmpty();
    });
});
