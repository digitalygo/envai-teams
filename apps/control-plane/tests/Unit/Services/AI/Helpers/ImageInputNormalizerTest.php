<?php

declare(strict_types=1);

use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Helpers\DnsPinner;
use App\Services\AI\Helpers\ImageInputNormalizer;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\Facades\Http;

beforeEach(function (): void {
    $this->normalizer = new ImageInputNormalizer(new Factory);
    $this->ref = new ReflectionClass(ImageInputNormalizer::class);
    $this->buildHttpOptions = $this->ref->getMethod('buildHttpOptions');
    $this->hostIsLiteralIp = $this->ref->getMethod('hostIsLiteralIp');
    $this->validPngBase64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==';
    $this->validGifBase64 = 'R0lGODlhAQABAIAAAP///wAAACH5BAAAAAAALAAAAAABAAEAAAICRAEAOw==';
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

describe('ImageInputNormalizer validateBase64ImageContent', function (): void {
    it('returns image/png for a valid PNG base64 payload', function (): void {
        $mime = $this->normalizer->validateBase64ImageContent($this->validPngBase64);

        expect($mime)->toBe('image/png');
    });

    it('throws ProviderResponseException for a GIF base64 payload', function (): void {
        $this->normalizer->validateBase64ImageContent($this->validGifBase64);
    })->throws(ProviderResponseException::class, 'unsupported format');

    it('throws ProviderResponseException for invalid base64 payload', function (): void {
        $this->normalizer->validateBase64ImageContent('!!!not-valid-base64!!!');
    })->throws(ProviderResponseException::class, 'could not be decoded');
});

describe('ImageInputNormalizer toDataUriArray base64 validation', function (): void {
    it('throws for base64 input with unsupported binary format', function (): void {
        $images = [
            new InputImageData(
                type: InputImageType::Base64,
                payload: $this->validGifBase64,
                mimeType: 'image/png',
            ),
        ];

        $this->normalizer->toDataUriArray($images);
    })->throws(ProviderResponseException::class, 'unsupported format');

    it('produces a data URI with actual detected MIME for valid PNG', function (): void {
        $images = [
            new InputImageData(
                type: InputImageType::Base64,
                payload: $this->validPngBase64,
                mimeType: 'image/jpeg',
            ),
        ];

        $result = $this->normalizer->toDataUriArray($images);

        expect($result)->toHaveCount(1);
        expect($result[0])->toStartWith('data:image/png;base64,');
    });

    it('throws for prefixed data URI with unsupported actual binary (GIF disguised as PNG)', function (): void {
        $prefixedGifAsPng = 'data:image/png;base64,'.$this->validGifBase64;

        $images = [
            new InputImageData(
                type: InputImageType::Base64,
                payload: $prefixedGifAsPng,
                mimeType: 'image/png',
            ),
        ];

        $this->normalizer->toDataUriArray($images);
    })->throws(ProviderResponseException::class, 'unsupported format');

    it('normalizes prefixed data URI from declared JPEG to actual PNG MIME', function (): void {
        $prefixedPngAsJpeg = 'data:image/jpeg;base64,'.$this->validPngBase64;

        $images = [
            new InputImageData(
                type: InputImageType::Base64,
                payload: $prefixedPngAsJpeg,
                mimeType: 'image/jpeg',
            ),
        ];

        $result = $this->normalizer->toDataUriArray($images);

        expect($result)->toHaveCount(1);
        expect($result[0])->toStartWith('data:image/png;base64,');
        expect($result[0])->not->toStartWith('data:image/jpeg;base64,');
    });
});

describe('ImageInputNormalizer toUriArray base64 validation', function (): void {
    it('throws for prefixed data URI with unsupported actual binary (GIF disguised as PNG)', function (): void {
        $prefixedGifAsPng = 'data:image/png;base64,'.$this->validGifBase64;

        $images = [
            new InputImageData(
                type: InputImageType::Base64,
                payload: $prefixedGifAsPng,
                mimeType: 'image/png',
            ),
        ];

        $this->normalizer->toUriArray($images);
    })->throws(ProviderResponseException::class, 'unsupported format');

    it('passes through prefixed data URI when actual binary is valid PNG', function (): void {
        $prefixedPng = 'data:image/png;base64,'.$this->validPngBase64;

        $images = [
            new InputImageData(
                type: InputImageType::Base64,
                payload: $prefixedPng,
                mimeType: 'image/png',
            ),
        ];

        $result = $this->normalizer->toUriArray($images);

        expect($result)->toHaveCount(1);
        expect($result[0])->toBe($prefixedPng);
    });

    it('normalizes prefixed data URI from declared JPEG to actual PNG MIME', function (): void {
        $prefixedPngAsJpeg = 'data:image/jpeg;base64,'.$this->validPngBase64;

        $images = [
            new InputImageData(
                type: InputImageType::Base64,
                payload: $prefixedPngAsJpeg,
                mimeType: 'image/jpeg',
            ),
        ];

        $result = $this->normalizer->toUriArray($images);

        expect($result)->toHaveCount(1);
        expect($result[0])->toStartWith('data:image/png;base64,');
        expect($result[0])->not->toStartWith('data:image/jpeg;base64,');
    });
});

describe('ImageInputNormalizer firstDataUri', function (): void {
    it('returns data URI when given a single URL image', function (): void {
        $pngBinary = base64_decode($this->validPngBase64);
        Http::fake([
            'https://93.184.216.34/*' => Http::response(
                $pngBinary,
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $normalizer = new ImageInputNormalizer(app(Factory::class));

        $images = [
            new InputImageData(
                type: InputImageType::Url,
                payload: 'https://93.184.216.34/photo.jpg',
            ),
        ];

        $result = $normalizer->firstDataUri($images);

        expect($result)->toStartWith('data:image/png;base64,');
        expect($result)->not->toContain('93.184.216.34');
    });

    it('returns null for empty array', function (): void {
        $result = $this->normalizer->firstDataUri([]);

        expect($result)->toBeNull();
    });

    it('returns data URI for base64 input', function (): void {
        $images = [
            new InputImageData(
                type: InputImageType::Base64,
                payload: $this->validPngBase64,
                mimeType: 'image/png',
            ),
        ];

        $result = $this->normalizer->firstDataUri($images);

        expect($result)->toStartWith('data:image/png;base64,');
    });

    it('rejects URL input targeting loopback', function (): void {
        $images = [
            new InputImageData(
                type: InputImageType::Url,
                payload: 'http://127.0.0.1/photo.jpg',
            ),
        ];

        expect(fn () => $this->normalizer->firstDataUri($images))
            ->toThrow(ProviderResponseException::class);
    });
});

describe('ImageInputNormalizer URL disguised header mismatch', function (): void {
    it('throws when URL Content-Type header is image/png but actual bytes are GIF', function (): void {
        $validGifBase64 = 'R0lGODlhAQABAIAAAP///wAAACH5BAAAAAAALAAAAAABAAEAAAICRAEAOw==';
        $gifBinary = base64_decode($validGifBase64, true);

        Http::fake([
            'https://93.184.216.34/*' => Http::response($gifBinary, 200, ['Content-Type' => 'image/png']),
        ]);

        $normalizer = new ImageInputNormalizer(app(Factory::class));
        $normalizer->validateUrlImageContent('https://93.184.216.34/image.png');
    })->throws(ProviderResponseException::class, 'unsupported binary format');
});
