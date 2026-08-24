<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Services\Auth\ApiKeyService;
use App\Services\Pdf\Contracts\PdfConverter;
use App\Services\Pdf\Exceptions\PdfConversionException;
use Illuminate\Support\Str;
use Tests\Support\FakeFilesystemHttpFake;

beforeEach(function (): void {
    config()->set('envai.fake_filesystem.api_url', 'http://vfs.test');

    $this->pdfFixture = "%PDF-1.7\n% fixture bytes";

    app()->instance(PdfConverter::class, new class($this->pdfFixture) implements PdfConverter
    {
        public function __construct(private readonly string $pdf) {}

        public function convert(string $content, string $filename): string
        {
            return $this->pdf;
        }
    });
});

describe('Convert workspace file to pdf endpoint', function (): void {
    it('converts supported extensions to a pdf attachment without vfs writes', function (string $path, string $expectedFilename): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake(
            [$prefix.$path => "# Guide\n\nBody."],
            [$prefix, $prefix.'/wiki', $prefix.'/docs', $prefix.'/notes'],
        );

        $response = $this->actingAs($user)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => $path],
        );

        $response
            ->assertOk()
            ->assertHeader('Content-Type', 'application/pdf')
            ->assertHeader('Content-Disposition', 'attachment; filename="'.$expectedFilename.'"')
            ->assertHeader('Content-Length', (string) strlen($this->pdfFixture))
            ->assertHeader('X-Content-Type-Options', 'nosniff');

        expect($response->content())->toBe($this->pdfFixture);

        $fake->assertCommandNotSent('write_file');
        $fake->assertCommandNotSent('mkdir');
        $fake->assertCommandNotSent('rm');
    })->with([
        ['/wiki/page.md', 'page.pdf'],
        ['/docs/guide.markdown', 'guide.pdf'],
        ['/notes/readme.txt', 'readme.pdf'],
    ]);

    it('sanitizes unsafe characters from the pdf attachment filename', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/wiki/we"ird.md' => '# Weird'], [$prefix, $prefix.'/wiki']);

        $this->actingAs($user)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => '/wiki/we"ird.md'],
        )
            ->assertOk()
            ->assertHeader('Content-Disposition', 'attachment; filename="weird.pdf"');
    });

    it('accepts uppercase source extensions', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/README.MD' => '# Readme'], [$prefix]);

        $this->actingAs($user)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => '/README.MD'],
        )
            ->assertOk()
            ->assertHeader('Content-Disposition', 'attachment; filename="README.pdf"');
    });

    it('rejects unsupported extensions without vfs calls', function (string $path): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($user)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => $path],
        )
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');

        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    })->with(['/image.png', '/page.html', '/doc.docx']);

    it('maps a missing file to 404', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => '/absent.md'],
        )
            ->assertStatus(404)
            ->assertJsonPath('error.type', 'file_not_found');
    });

    it('maps a directory to 409 without reading content', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $fake = new FakeFilesystemHttpFake([], [$prefix, $prefix.'/docs.md']);

        $this->actingAs($user)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => '/docs.md'],
        )
            ->assertStatus(409)
            ->assertJsonPath('error.type', 'file_conflict');

        $fake->assertCommandNotSent('read_file');
    });

    it('maps a truncated file to 422', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        $content = implode("\n", range(1, 1001));
        new FakeFilesystemHttpFake([$prefix.'/big.md' => $content], [$prefix]);

        $this->actingAs($user)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => '/big.md'],
        )
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'file_too_large');
    });

    it('rejects traversal, malformed and root paths', function (string $path): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => $path],
        )
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    })->with(['../wiki', '/wiki/../a.md', '/wiki/', '/wiki//a.md', 'wiki', '/']);

    it('requires the path field', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        new FakeFilesystemHttpFake([], ['/workspaces/'.$workspace->getKey()]);

        $this->actingAs($user)->postJson("/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf")
            ->assertStatus(422)
            ->assertJsonPath('error.type', 'validation_error');
    });

    it('maps a converter failure to 503 pdf_conversion_unavailable', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/wiki/page.md' => '# Guide'], [$prefix, $prefix.'/wiki']);

        app()->instance(PdfConverter::class, new class implements PdfConverter
        {
            public function convert(string $content, string $filename): string
            {
                throw PdfConversionException::executionFailure();
            }
        });

        $this->actingAs($user)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => '/wiki/page.md'],
        )
            ->assertStatus(503)
            ->assertJsonPath('error.type', 'pdf_conversion_unavailable')
            ->assertJsonPath('error.message', 'PDF conversion is temporarily unavailable.');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        new FakeFilesystemHttpFake;

        $this->postJson('/api/v1/workspaces/wsp_'.Str::ulid().'/files/convert-to-pdf', ['path' => '/wiki/page.md'])
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });

    it('is accessible with a bearer api key', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/wiki/page.md' => '# Guide'], [$prefix, $prefix.'/wiki']);
        [, $token] = app(ApiKeyService::class)->create($user, 'CI token');

        $response = $this->withToken($token)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => '/wiki/page.md'],
        );

        $response
            ->assertOk()
            ->assertHeader('Content-Type', 'application/pdf');

        expect($response->content())->toBe($this->pdfFixture);
    });

    it('returns 403 for a foreign workspace without vfs calls', function (): void {
        $owner = User::factory()->create();
        $intruder = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $owner->getKey()]);
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($intruder)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => '/wiki/page.md'],
        )
            ->assertForbidden()
            ->assertJsonPath('error.type', 'access_denied');

        expect($fake->payloads('read_file'))->toBeEmpty();
        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });

    it('returns 404 for a non-existent workspace without vfs calls', function (): void {
        $user = User::factory()->create();
        $fake = new FakeFilesystemHttpFake;

        $this->actingAs($user)->postJson(
            '/api/v1/workspaces/wsp_'.Str::ulid().'/files/convert-to-pdf',
            ['path' => '/wiki/page.md'],
        )
            ->assertNotFound()
            ->assertJsonPath('error.type', 'not_found');

        expect($fake->payloads('get_file_metadata'))->toBeEmpty();
    });
});

describe('Convert to pdf rate limiting', function (): void {
    it('returns 429 after the convert-to-pdf rate limit is exhausted', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $prefix = '/workspaces/'.$workspace->getKey();
        new FakeFilesystemHttpFake([$prefix.'/wiki/page.md' => '# Guide'], [$prefix, $prefix.'/wiki']);

        for ($i = 0; $i < 10; $i++) {
            $response = $this->actingAs($user)->postJson(
                "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
                ['path' => '/wiki/page.md'],
            );
        }

        $response->assertOk();

        $limited = $this->actingAs($user)->postJson(
            "/api/v1/workspaces/{$workspace->getKey()}/files/convert-to-pdf",
            ['path' => '/wiki/page.md'],
        );

        $limited
            ->assertStatus(429)
            ->assertJsonPath('error.type', 'too_many_requests');
    });
});
