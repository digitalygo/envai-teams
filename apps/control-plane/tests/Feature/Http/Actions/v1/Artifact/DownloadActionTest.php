<?php

declare(strict_types=1);

use Illuminate\Contracts\Filesystem\Filesystem;
use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;

beforeEach(function (): void {
    Storage::fake('local');
});

describe('Artifact Download signed route', function (): void {
    it('serves SVG artifact with Content-Disposition attachment', function (): void {
        $svgContent = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="100" height="100"/></svg>';
        $path = 'generated/test-key/test-key_0.svg';
        Storage::disk('local')->put($path, $svgContent);

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertSuccessful();
        $response->assertHeader('Content-Type', 'image/svg+xml');
        $response->assertHeader('Content-Disposition');
        $response->assertHeader('X-Content-Type-Options', 'nosniff');
        expect($response->headers->get('Content-Disposition'))->toContain('attachment');
        expect($response->content())->toBe($svgContent);
    });

    it('rejects unsigned requests with 403', function (): void {
        $response = $this->get('/api/v1/artifacts/download?path=generated/test/test_0.svg');

        $response->assertStatus(403);
    });

    it('rejects tampered signature', function (): void {
        $path = 'generated/test-key/test-key_0.svg';
        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path], absolute: false);
        $tamperedUrl = $signedUrl.'&signature=tampered-hash';

        $response = $this->get($tamperedUrl);

        $response->assertStatus(403);
    });

    it('rejects path traversal attempts via signed URL', function (): void {
        $path = '../.env';
        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertStatus(400);
    });

    it('rejects a generated path that still contains traversal segments', function (): void {
        $path = 'generated/../secret.svg';
        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertStatus(400);
    });

    it('rejects a signed request without a path parameter', function (): void {
        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), [], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertStatus(400);
    });

    it('rejects path not under generated/ prefix', function (): void {
        $path = 'other/secret.txt';
        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertStatus(400);
    });

    it('returns 404 for non-existent file with valid signature', function (): void {
        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => 'generated/missing/file.svg'], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertNotFound();
    });

    it('sets restrictive CSP header on SVG responses', function (): void {
        $svgContent = '<svg xmlns="http://www.w3.org/2000/svg"><circle cx="50" cy="50" r="40"/></svg>';
        $path = 'generated/csp-test/csp-test_0.svg';
        Storage::disk('local')->put($path, $svgContent);

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertSuccessful();
        $csp = $response->headers->get('Content-Security-Policy');
        expect($csp)->toContain("default-src 'none'");
    });

    it('relative signed URL validates when requested through a different host', function (): void {
        Config::set('app.url', 'https://original.example.com');

        $svgContent = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>';
        $path = 'generated/proxy-test/proxy-test_0.svg';
        Storage::disk('local')->put($path, $svgContent);

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path], absolute: false);

        expect($signedUrl)->not->toContain('http');
        expect($signedUrl)->toStartWith('/');

        $response = $this->get($signedUrl, ['Host' => 'ngrok-proxy.example.com']);

        $response->assertSuccessful();
        expect($response->content())->toBe($svgContent);
    });

    it('generated relative signed URL does not embed host or scheme', function (): void {
        Config::set('app.url', 'https://original.example.com');

        $signedUrl = URL::temporarySignedRoute(
            'artifacts.download',
            now()->addHour(),
            ['path' => 'generated/test/test_0.svg'],
            absolute: false,
        );

        expect($signedUrl)->not->toContain('http');
        expect($signedUrl)->not->toContain('original.example.com');
        expect($signedUrl)->toContain('signature=');
        expect($signedUrl)->toContain('expires=');
        expect($signedUrl)->toContain('path=');
    });

    it('sets a no-store cache control header on download responses', function (): void {
        $path = 'generated/no-store/no-store_0.svg';
        Storage::disk('local')->put($path, '<svg xmlns="http://www.w3.org/2000/svg"/>');

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path], absolute: false);

        $response = $this->get($signedUrl);
        $response->assertSuccessful();
        expect($response->headers->get('Cache-Control'))->toContain('no-store');
    });
});

describe('Artifact Download disk resolution', function (): void {
    it('serves a legacy public disk artifact when the signed url carries disk public', function (): void {
        Storage::fake('public');

        $content = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="5" height="5"/></svg>';
        $path = 'generated/legacy/legacy_0.svg';
        Storage::disk('public')->put($path, $content);

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['disk' => 'public', 'path' => $path], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertSuccessful();
        expect($response->content())->toBe($content);
    });

    it('serves the configured artifact disk when the signed url carries its name', function (): void {
        Storage::fake('s3');
        config()->set('envai.images.artifact_disk', 's3');

        $content = '<svg xmlns="http://www.w3.org/2000/svg"><circle r="5"/></svg>';
        $path = 'generated/s3-artifact/s3-artifact_0.svg';
        Storage::disk('s3')->put($path, $content);

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['disk' => 's3', 'path' => $path], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertSuccessful();
        expect($response->content())->toBe($content);
    });

    it('rejects a signed url whose disk is outside the allowlist', function (): void {
        $path = 'generated/not-allowed/not-allowed_0.svg';

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['disk' => 'attacker', 'path' => $path], absolute: false);

        $this->get($signedUrl)->assertStatus(400);
    });

    it('falls back to the legacy local disk when the signed url omits disk', function (): void {
        $content = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="4" height="4"/></svg>';
        $path = 'generated/default-disk/default-disk_0.svg';
        Storage::disk('local')->put($path, $content);

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertSuccessful();
        expect($response->content())->toBe($content);
    });

    it('rejects an array disk parameter with 400', function (): void {
        $path = 'generated/array-disk/array-disk_0.svg';

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['disk' => ['local'], 'path' => $path], absolute: false);

        $this->get($signedUrl)->assertStatus(400);
    });

    it('rejects a tampered disk parameter with 403', function (): void {
        $path = 'generated/tampered-disk/tampered-disk_0.svg';

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['disk' => 'local', 'path' => $path], absolute: false);
        $tamperedUrl = str_replace('disk=local', 'disk=public', $signedUrl);

        $this->get($tamperedUrl)->assertStatus(403);
    });

    it('returns 404 when the artifact is missing on the signed disk', function (): void {
        Storage::fake('s3');
        config()->set('envai.images.artifact_disk', 's3');

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['disk' => 's3', 'path' => 'generated/missing-on-s3/missing_0.svg'], absolute: false);

        $this->get($signedUrl)->assertNotFound();
    });

    it('serves the configured private artifact disk when the signed url carries its name', function (): void {
        config()->set('envai.images.private_artifact_disk', 'private-artifacts');
        Storage::fake('private-artifacts');

        $content = '<svg xmlns="http://www.w3.org/2000/svg"><circle r="5"/></svg>';
        $path = 'generated/private-artifact/private-artifact_0.svg';
        Storage::disk('private-artifacts')->put($path, $content);

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['disk' => 'private-artifacts', 'path' => $path], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertSuccessful();
        expect($response->content())->toBe($content);
    });

    it('returns 404 without exposing storage read errors', function (): void {
        Storage::fake('s3');
        config()->set('envai.images.artifact_disk', 's3');

        $mockDisk = Mockery::mock(Filesystem::class);
        $mockDisk->shouldReceive('get')->once()->andThrow(new RuntimeException('s3 read failed'));

        Storage::shouldReceive('disk')->with('s3')->andReturn($mockDisk);

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['disk' => 's3', 'path' => 'generated/throwing/throwing_0.svg'], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertNotFound();
        expect($response->json('error.message'))->toBe('Artifact not found.');
        expect($response->json('error'))->not->toHaveKey('exception');
    });
});
