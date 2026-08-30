<?php

declare(strict_types=1);

use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Facades\URL;

beforeEach(function (): void {
    Storage::fake('local');
    Storage::fake('public');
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

    it('serves PNG artifact stored on the public disk', function (): void {
        $pngContent = base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');
        $path = 'generated/test-key/test-key_0.png';
        Storage::disk('public')->put($path, $pngContent);

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path], absolute: false);

        $response = $this->get($signedUrl);

        $response->assertSuccessful();
        $response->assertHeader('Content-Type', 'image/png');
        expect($response->headers->get('Content-Disposition'))->toContain('attachment');
        expect($response->content())->toBe($pngContent);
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
});
