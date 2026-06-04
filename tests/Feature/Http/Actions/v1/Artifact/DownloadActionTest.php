<?php

declare(strict_types=1);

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

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path]);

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
        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path]);
        $tamperedUrl = $signedUrl.'&signature=tampered-hash';

        $response = $this->get($tamperedUrl);

        $response->assertStatus(403);
    });

    it('rejects path traversal attempts via signed URL', function (): void {
        $path = '../.env';
        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path]);

        $response = $this->get($signedUrl);

        $response->assertStatus(400);
    });

    it('rejects path not under generated/ prefix', function (): void {
        $path = 'other/secret.txt';
        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path]);

        $response = $this->get($signedUrl);

        $response->assertStatus(400);
    });

    it('returns 404 for non-existent file with valid signature', function (): void {
        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => 'generated/missing/file.svg']);

        $response = $this->get($signedUrl);

        $response->assertNotFound();
    });

    it('sets restrictive CSP header on SVG responses', function (): void {
        $svgContent = '<svg xmlns="http://www.w3.org/2000/svg"><circle cx="50" cy="50" r="40"/></svg>';
        $path = 'generated/csp-test/csp-test_0.svg';
        Storage::disk('local')->put($path, $svgContent);

        $signedUrl = URL::temporarySignedRoute('artifacts.download', now()->addHour(), ['path' => $path]);

        $response = $this->get($signedUrl);

        $response->assertSuccessful();
        $csp = $response->headers->get('Content-Security-Policy');
        expect($csp)->toContain("default-src 'none'");
    });
});
