<?php

declare(strict_types=1);

use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Helpers\DnsPinner;
use App\Services\AI\Helpers\ImageInputNormalizer;
use Illuminate\Http\Client\Factory;

beforeEach(function (): void {
    $this->normalizer = new ImageInputNormalizer(new Factory);
    $this->ref = new ReflectionClass(ImageInputNormalizer::class);
    $this->buildHttpOptions = $this->ref->getMethod('buildHttpOptions');
    $this->hostIsLiteralIp = $this->ref->getMethod('hostIsLiteralIp');
});

describe('ImageInputNormalizer hostIsLiteralIp', function (): void {
    it('returns true for literal IPv4 URL', function (): void {
        $result = $this->hostIsLiteralIp->invoke($this->normalizer, 'https://8.8.8.8/image.jpg');
        expect($result)->toBeTrue();
    });

    it('returns true for literal IPv6 URL with brackets', function (): void {
        $result = $this->hostIsLiteralIp->invoke($this->normalizer, 'https://[2001:db8::1]/image.jpg');
        expect($result)->toBeTrue();
    });

    it('returns false for hostname URL', function (): void {
        $result = $this->hostIsLiteralIp->invoke($this->normalizer, 'https://example.com/image.jpg');
        expect($result)->toBeFalse();
    });

    it('returns false for empty host', function (): void {
        $result = $this->hostIsLiteralIp->invoke($this->normalizer, 'https:///path');
        expect($result)->toBeFalse();
    });
});

describe('ImageInputNormalizer buildHttpOptions', function (): void {
    it('does not include curl resolve for literal IPv4 URL', function (): void {
        $options = $this->buildHttpOptions->invoke($this->normalizer, 'https://8.8.8.8/image.jpg');

        expect($options)->toHaveKey('timeout');
        expect($options)->toHaveKey('allow_redirects');
        expect($options['allow_redirects'])->toBeFalse();
        expect($options)->not->toHaveKey('curl');
    });

    it('does not include curl resolve for literal denied IPv4 URL', function (): void {
        $options = $this->buildHttpOptions->invoke($this->normalizer, 'https://127.0.0.1/image.jpg');

        expect($options)->not->toHaveKey('curl');
    });

    it('includes CURLOPT_RESOLVE for hostname URL with safe resolved IP', function (): void {
        $dnsPinner = Mockery::mock(DnsPinner::class);
        $dnsPinner->shouldReceive('resolveSafeIp')
            ->once()
            ->with('https://example.com/image.jpg')
            ->andReturn('93.184.216.34');

        $normalizer = new ImageInputNormalizer(new Factory, $dnsPinner);

        $options = $this->buildHttpOptions->invoke($normalizer, 'https://example.com/image.jpg');

        expect($options)->toHaveKey('curl');
        expect($options['curl'])->toHaveKey(CURLOPT_RESOLVE);
        $entries = $options['curl'][CURLOPT_RESOLVE];
        expect($entries)->toBeArray();
        expect($entries[0])->toMatch('/^example\.com:443:93\.184\.216\.34$/');
    });

    it('includes explicit port in resolve entry', function (): void {
        $dnsPinner = Mockery::mock(DnsPinner::class);
        $dnsPinner->shouldReceive('resolveSafeIp')
            ->once()
            ->with('https://example.com:8443/image.jpg')
            ->andReturn('93.184.216.34');

        $normalizer = new ImageInputNormalizer(new Factory, $dnsPinner);

        $options = $this->buildHttpOptions->invoke($normalizer, 'https://example.com:8443/image.jpg');

        expect($options['curl'][CURLOPT_RESOLVE][0])->toContain(':8443:');
    });

    it('uses default port 80 for HTTP URLs in resolve entry', function (): void {
        $dnsPinner = Mockery::mock(DnsPinner::class);
        $dnsPinner->shouldReceive('resolveSafeIp')
            ->once()
            ->with('http://example.com/image.jpg')
            ->andReturn('93.184.216.34');

        $normalizer = new ImageInputNormalizer(new Factory, $dnsPinner);

        $options = $this->buildHttpOptions->invoke($normalizer, 'http://example.com/image.jpg');

        expect($options['curl'][CURLOPT_RESOLVE][0])->toContain(':80:');
    });

    it('throws when hostname URL cannot establish DNS pin', function (): void {
        $dnsPinner = Mockery::mock(DnsPinner::class);
        $dnsPinner->shouldReceive('resolveSafeIp')
            ->once()
            ->with('https://unresolvable.local/image.jpg')
            ->andReturn(null);

        $normalizer = new ImageInputNormalizer(new Factory, $dnsPinner);

        $this->buildHttpOptions->invoke($normalizer, 'https://unresolvable.local/image.jpg');
    })->throws(ProviderResponseException::class, 'DNS pinning validation');

    it('throws when hostname URL resolves to denied IP and pin fails', function (): void {
        $dnsPinner = Mockery::mock(DnsPinner::class);
        $dnsPinner->shouldReceive('resolveSafeIp')
            ->once()
            ->with('https://private.internal/image.jpg')
            ->andReturn(null);

        $normalizer = new ImageInputNormalizer(new Factory, $dnsPinner);

        $this->buildHttpOptions->invoke($normalizer, 'https://private.internal/image.jpg');
    })->throws(ProviderResponseException::class);
});
