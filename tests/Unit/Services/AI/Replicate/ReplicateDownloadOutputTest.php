<?php

declare(strict_types=1);

use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Providers\Replicate\ReplicateProviderDriver;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;

describe('Replicate download output', function (): void {
    beforeEach(function (): void {
        config()->set('services.replicate.api_token', 'test-token-abc');
        config()->set('services.replicate.base_url', 'https://api.replicate.com/v1');

        $this->driver = app(ReplicateProviderDriver::class);
    });

    it('sends Authorization Bearer header for allowed replicate.delivery URL', function (): void {
        Http::fake([
            'https://replicate.delivery/*' => Http::response(
                'fake-image-bytes',
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $result = $this->driver->downloadOutput('https://replicate.delivery/output.png');

        expect($result)->toBe('fake-image-bytes');

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://replicate.delivery/output.png'
                && $request->hasHeader('Authorization', 'Bearer test-token-abc');
        });
    });

    it('sends Authorization Bearer header for subdomain of replicate.delivery', function (): void {
        Http::fake([
            'https://cdn-123.replicate.delivery/*' => Http::response(
                'subdomain-image-bytes',
                200,
                ['Content-Type' => 'image/jpeg'],
            ),
        ]);

        $result = $this->driver->downloadOutput('https://cdn-123.replicate.delivery/result.jpg');

        expect($result)->toBe('subdomain-image-bytes');

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://cdn-123.replicate.delivery/result.jpg'
                && $request->hasHeader('Authorization', 'Bearer test-token-abc');
        });
    });

    it('accepts deep subdomain of replicate.delivery', function (): void {
        Http::fake([
            'https://a.b.c.replicate.delivery/*' => Http::response(
                'deep-subdomain-bytes',
                200,
                ['Content-Type' => 'image/webp'],
            ),
        ]);

        $result = $this->driver->downloadOutput('https://a.b.c.replicate.delivery/img.webp');

        expect($result)->toBe('deep-subdomain-bytes');

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://a.b.c.replicate.delivery/img.webp'
                && $request->hasHeader('Authorization', 'Bearer test-token-abc');
        });
    });

    it('rejects unapproved external host', function (): void {
        Http::fake();

        expect(fn () => $this->driver->downloadOutput('https://evil.example.com/hack.jpg'))
            ->toThrow(ProviderTransportException::class, 'Artifact download host not authorized: evil.example.com');

        Http::assertNothingSent();
    });

    it('rejects non-HTTPS URL', function (): void {
        Http::fake();

        expect(fn () => $this->driver->downloadOutput('http://replicate.delivery/output.png'))
            ->toThrow(ProviderTransportException::class, 'Artifact download URL must use HTTPS');
    });

    it('rejects URL with no host', function (): void {
        Http::fake();

        expect(fn () => $this->driver->downloadOutput('not-a-url'))
            ->toThrow(ProviderTransportException::class);
    });

    it('rejects hostname containing replicate.delivery in the middle but not matching as subdomain', function (): void {
        Http::fake();

        expect(fn () => $this->driver->downloadOutput('https://notreplicate.delivery.evil.com/img.png'))
            ->toThrow(ProviderTransportException::class, 'Artifact download host not authorized');
    });

    it('allows api base host for artifact downloads', function (): void {
        Http::fake([
            'https://api.replicate.com/*' => Http::response(
                'api-host-bytes',
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $result = $this->driver->downloadOutput('https://api.replicate.com/v1/files/output.png');

        expect($result)->toBe('api-host-bytes');

        Http::assertSent(function (Request $request): bool {
            return str_starts_with($request->url(), 'https://api.replicate.com/')
                && $request->hasHeader('Authorization', 'Bearer test-token-abc');
        });
    });
});
