<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Providers\Replicate\Images\Flux2Max;
use App\Services\AI\Providers\Replicate\Images\FluxKontextMax;
use App\Services\AI\Providers\Replicate\Images\GptImage15;
use App\Services\AI\Providers\Replicate\Images\GptImage2;
use App\Services\AI\Providers\Replicate\Images\NanoBanana2;
use App\Services\AI\Providers\Replicate\Images\NanoBananaPro;
use App\Services\AI\Providers\Replicate\Images\PImage;
use App\Services\AI\Providers\Replicate\Images\PImageEdit;
use App\Services\AI\Providers\Replicate\Images\QwenImage;
use App\Services\AI\Providers\Replicate\Images\RecraftV4Pro;
use App\Services\AI\Providers\Replicate\Images\Seedream5Lite;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Log;

function makeRequestData(array $overrides = []): ImageGenerationRequestData
{
    return new ImageGenerationRequestData(
        model: $overrides['model'] ?? 'google/nano-banana-2',
        prompt: $overrides['prompt'] ?? 'Test prompt',
        webhookUrl: $overrides['webhook_url'] ?? 'https://example.com/webhook',
        inputImages: $overrides['input_images'] ?? null,
        resolution: $overrides['resolution'] ?? null,
        dimensions: $overrides['dimensions'] ?? null,
        aspectRatio: $overrides['aspect_ratio'] ?? null,
        format: $overrides['format'] ?? null,
        quality: $overrides['quality'] ?? null,
        modelSettings: $overrides['model_settings'] ?? null,
    );
}

function makeMinimalPng(int $width, int $height): string
{
    $img = imagecreatetruecolor($width, $height);
    imagefill($img, 0, 0, imagecolorallocate($img, 0, 0, 0));
    ob_start();
    imagepng($img);
    $binary = ob_get_clean();
    imagedestroy($img);

    return $binary;
}

describe('NanoBanana2', function (): void {
    beforeEach(function (): void {
        $this->driver = app(NanoBanana2::class);
    });

    it('sanitizes failure payload not leaking raw provider error text', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        $payload = [
            'status' => 'failed',
            'error' => 'NSFW content detected: prompt contained "forbidden terms here"',
        ];

        Log::spy();

        $failure = $this->driver->normalizeFailure($payload, $record);

        Log::shouldHaveReceived('warning', ['Replicate prediction failure', Mockery::on(function (array $context): bool {
            $encoded = json_encode($context);

            return $encoded !== false
                && ! str_contains($encoded, 'NSFW')
                && ! str_contains($encoded, 'forbidden terms here')
                && ! array_key_exists('replicate_error', $context)
                && ! array_key_exists('message', $context)
                && ($context['error_hash'] ?? null) === hash('sha256', 'NSFW content detected: prompt contained "forbidden terms here"');
        })]);

        expect($failure->code)->toBe('replicate_error');
        expect($failure->message)->toBe('Image generation failed');
        expect($failure->message)->not->toContain('NSFW');
        expect($failure->message)->not->toContain('forbidden');
        expect($failure->meta)->toHaveKey('error_hash');
        expect($failure->meta)->toHaveKey('replicate_status', 'failed');
        expect($failure->meta)->not->toHaveKey('error');
    });

    it('sanitizes failure with null error field', function (): void {
        $record = new ImageGenerationRequestRecord;
        $record->model = 'google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        $payload = ['status' => 'canceled'];

        $failure = $this->driver->normalizeFailure($payload, $record);

        expect($failure->code)->toBe('replicate_error');
        expect($failure->message)->toBe('Image generation failed');
        expect($failure->meta['error_hash'])->toBe(hash('sha256', 'canceled'));
    });

    it('maps prompt and default values into payload', function (): void {
        $request = makeRequestData();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('prompt', 'Test prompt');
        expect($payload)->toHaveKey('output_format', 'jpg');
        expect($payload)->toHaveKey('resolution', '1K');
        expect($payload)->toHaveKey('aspect_ratio', '1:1');
    });

    it('maps resolution with nearest-higher fallback', function (): void {
        $request = makeRequestData(['resolution' => '3k']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['resolution'])->toBe('4K');
        expect($normalized->toArray()['resolution'])->toBe('4k');
    });

    it('maps as_input_image to match_input_image', function (): void {
        $request = makeRequestData(['aspect_ratio' => 'as_input_image']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['aspect_ratio'])->toBe('match_input_image');
    });

    it('throws on unknown model_settings key', function (): void {
        $request = makeRequestData([
            'model_settings' => ['unknown_key' => 'value'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('clamps webp to jpg upstream while preserving canonical webp', function (): void {
        $request = makeRequestData(['format' => 'webp']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpg');
        expect($normalized->toArray()['format'])->toBe('webp');
    });

    it('passes png through unchanged upstream and canonical', function (): void {
        $request = makeRequestData(['format' => 'png']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
        expect($normalized->toArray()['format'])->toBe('png');
    });

    it('passes jpeg through as jpg upstream and jpeg canonical', function (): void {
        $request = makeRequestData(['format' => 'jpeg']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpg');
        expect($normalized->toArray()['format'])->toBe('jpeg');
    });

    it('defaults to jpg when no format requested', function (): void {
        $request = makeRequestData();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpg');
        expect($normalized->toArray()['format'])->toBe('jpeg');
    });
});

describe('Flux2Max', function (): void {
    beforeEach(function (): void {
        $this->driver = app(Flux2Max::class);
    });

    it('maps quality and format with defaults', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'webp');
        expect($payload)->toHaveKey('output_quality', 80);
    });

    it('maps resolution to MP format', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'resolution' => '4k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['resolution'])->toBe('4 MP');
    });

    it('throws on unsupported dimensions', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'dimensions' => new ImageDimensionsData(1024, 1024),
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('maps resolution with nearest-higher fallback', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'resolution' => '3k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['resolution'])->toBe('4 MP');
        expect($normalized->toArray()['resolution'])->toBe('4k');
    });

    it('rejects unmeasurable URL input targeting loopback during normalization', function (): void {
        Http::fake();

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'http://127.0.0.1/photo.jpg'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);

        Http::assertNothingSent();
    });

    it('rejects unmeasurable URL input targeting link-local during normalization', function (): void {
        Http::fake();

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'http://169.254.1.1/photo.jpg'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);

        Http::assertNothingSent();
    });

    it('rejects unmeasurable URL input targeting private network during normalization', function (): void {
        Http::fake();

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'http://10.0.0.1/photo.jpg'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);

        Http::assertNothingSent();
    });

    it('rejects URL with non-image content type during normalization', function (): void {
        Http::fake([
            'https://example.com/not-an-image' => Http::response(
                'plain text',
                200,
                ['Content-Type' => 'text/plain'],
            ),
        ]);

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://safe.example.com/not-an-image'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('rejects URL returning HTTP error during normalization', function (): void {
        Http::fake([
            'https://example.com/photo.jpg' => Http::response('', 500),
        ]);

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/photo.jpg'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('rejects URL with redirect during normalization', function (): void {
        Http::fake([
            'https://example.com/redirect' => Http::response('', 302, ['Location' => 'https://example.com/photo.jpg']),
            'https://example.com/photo.jpg' => Http::response(
                makeMinimalPng(100, 100),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/redirect'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('rejects URL exceeding byte budget during normalization', function (): void {
        $largeBody = str_repeat('x', 3 * 1024 * 1024);

        Http::fake([
            'https://example.com/large' => Http::response(
                $largeBody,
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/large'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('rejects invalid base64 data during normalization', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Base64, 'not-valid-base64!!!', mimeType: 'image/png'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('measures and stores input megapixels for safe URL input during normalization', function (): void {
        Http::fake([
            'https://example.com/photo.jpg' => Http::response(
                makeMinimalPng(200, 100),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/photo.jpg'),
            ],
        ]);

        $normalized = $this->driver->normalizeRequest($request);

        $expectedMp = (200 * 100) / 1_000_000.0;
        expect($normalized->inputMegapixels)->toBe($expectedMp);
        expect($normalized->toArray()['input_megapixels'])->toBe($expectedMp);
    });

    it('measures and stores input megapixels for safe mixed base64 + URL during normalization', function (): void {
        Http::fake([
            'https://example.com/photo.jpg' => Http::response(
                makeMinimalPng(50, 50),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $binary = makeMinimalPng(100, 100);
        $base64 = base64_encode($binary);

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Base64, $base64, mimeType: 'image/png'),
                new InputImageData(InputImageType::Url, 'https://example.com/photo.jpg'),
            ],
        ]);

        $normalized = $this->driver->normalizeRequest($request);

        $expectedMp = ((100 * 100) + (50 * 50)) / 1_000_000.0;
        expect($normalized->inputMegapixels)->toBe($expectedMp);
    });

    it('stores 0.0 input megapixels when no input images during normalization', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
        ]);

        $normalized = $this->driver->normalizeRequest($request);

        expect($normalized->inputMegapixels)->toBe(0.0);
    });

    it('measures and stores input megapixels for base64 input during normalization', function (): void {
        $binary = makeMinimalPng(200, 100);
        $base64 = base64_encode($binary);

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Base64, $base64, mimeType: 'image/png'),
            ],
        ]);

        $normalized = $this->driver->normalizeRequest($request);

        $expectedMp = (200 * 100) / 1_000_000.0;
        expect($normalized->inputMegapixels)->toBe($expectedMp);
    });

    it('measures and stores input megapixels for data-URI base64 input during normalization', function (): void {
        $binary = makeMinimalPng(200, 100);
        $base64 = base64_encode($binary);
        $dataUri = "data:image/png;base64,{$base64}";

        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-2-max',
            'input_images' => [
                new InputImageData(InputImageType::Base64, $dataUri, mimeType: 'image/png'),
            ],
        ]);

        $normalized = $this->driver->normalizeRequest($request);

        $expectedMp = (200 * 100) / 1_000_000.0;
        expect($normalized->inputMegapixels)->toBe($expectedMp);
    });
});

describe('PImage', function (): void {
    beforeEach(function (): void {
        $this->driver = app(PImage::class);
    });

    it('does not include format or quality keys', function (): void {
        $request = makeRequestData([
            'model' => 'prunaai/p-image',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->not->toHaveKey('output_format');
        expect($payload)->not->toHaveKey('output_quality');
        expect($payload)->toHaveKey('prompt', 'Test prompt');
    });

    it('maps dimensions to width/height', function (): void {
        $request = makeRequestData([
            'model' => 'prunaai/p-image',
            'dimensions' => new ImageDimensionsData(1024, 768),
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('width', 1024);
        expect($payload)->toHaveKey('height', 768);
    });

    it('throws on unsupported input_images', function (): void {
        $request = makeRequestData([
            'model' => 'prunaai/p-image',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });
});

describe('GptImage15', function (): void {
    beforeEach(function (): void {
        $this->driver = app(GptImage15::class);
    });

    it('maps model settings into payload', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => [
                'quality_mode' => 'high',
                'moderation' => 'low',
                'number_of_images' => 2,
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'high');
        expect($payload)->toHaveKey('moderation', 'low');
        expect($payload)->toHaveKey('number_of_images', 2);
    });

    it('maps resolution 2k to quality_mode medium for gpt-image-1.5', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-1.5',
            'resolution' => '2k',
        ]);

        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'medium');
        expect($normalized->toArray()['model_settings'])->toHaveKey('quality_mode', 'medium');
    });

    it('sends jpeg as jpeg upstream and jpeg canonical', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-1.5',
            'format' => 'jpeg',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpeg');
        expect($normalized->toArray()['format'])->toBe('jpeg');
    });

    it('passes png through unchanged upstream and canonical', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-1.5',
            'format' => 'png',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
        expect($normalized->toArray()['format'])->toBe('png');
    });

    it('passes webp through unchanged upstream and canonical', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-1.5',
            'format' => 'webp',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'webp');
        expect($normalized->toArray()['format'])->toBe('webp');
    });

    it('defaults to webp when no format requested', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-1.5',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'webp');
        expect($normalized->toArray()['format'])->toBe('webp');
    });

    it('maps resolution 0.5k to low quality for gpt-image-1.5', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-1.5',
            'resolution' => '0.5k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'low');
    });

    it('maps resolution 4k to high quality for gpt-image-1.5', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-1.5',
            'resolution' => '4k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'high');
    });

    it('rejects explicit dimensions for gpt-image-1.5', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-1.5',
            'dimensions' => new ImageDimensionsData(1536, 1024),
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });
});

describe('GptImage2', function (): void {
    beforeEach(function (): void {
        $this->driver = app(GptImage2::class);
    });

    it('maps model settings into payload', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => [
                'quality_mode' => 'high',
                'moderation' => 'auto',
                'number_of_images' => 3,
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'high');
        expect($payload)->toHaveKey('moderation', 'auto');
        expect($payload)->toHaveKey('number_of_images', 3);
    });

    it('defaults quality_mode to auto', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'auto');
    });

    it('maps input_images into payload as data URIs', function (): void {
        Http::fake([
            'https://example.com/img.jpg' => Http::response(
                makeMinimalPng(50, 50),
                200,
                ['Content-Type' => 'image/png'],
            ),
        ]);

        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('input_images');
        expect($payload['input_images'])->toBeArray()->toHaveCount(1);
        expect($payload['input_images'][0])->toStartWith('data:image/png;base64,');
    });

    it('passes through valid aspect_ratio 3:2', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'aspect_ratio' => '3:2',
            'format' => 'png',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('aspect_ratio', '3:2');
        expect($payload)->toHaveKey('output_format', 'png');
    });

    it('passes through valid aspect_ratio 2:3', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'aspect_ratio' => '2:3',
            'format' => 'webp',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('aspect_ratio', '2:3');
    });

    it('falls back 16:9 to 1:1', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'aspect_ratio' => '16:9',
            'format' => 'webp',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('aspect_ratio', '1:1');
    });

    it('falls back to 1:1 for as_input_image', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'aspect_ratio' => 'as_input_image',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('aspect_ratio', '1:1');
    });

    it('maps resolution 2k to quality_mode medium for gpt-image-2', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'resolution' => '2k',
        ]);

        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'medium');
        expect($normalized->toArray()['model_settings'])->toHaveKey('quality_mode', 'medium');
    });

    it('rejects explicit dimensions for gpt-image-2', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'dimensions' => new ImageDimensionsData(1536, 1024),
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on unknown model_settings key', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['unknown_key' => 'value'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });
    it('throws on invalid quality_mode', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['quality_mode' => 'ultra'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on invalid background', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['background' => 'transparent'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on invalid moderation', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['moderation' => 'strict'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on number_of_images out of range too high', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['number_of_images' => 11],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on number_of_images out of range too low', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['number_of_images' => 0],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('falls back unsupported aspect_ratio 21:9 to 1:1', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'aspect_ratio' => '21:9',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('aspect_ratio', '1:1');
    });

    it('sends jpeg as jpeg upstream and jpeg canonical', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'format' => 'jpeg',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpeg');
        expect($normalized->toArray()['format'])->toBe('jpeg');
    });

    it('defaults to webp when no format requested', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'webp');
        expect($normalized->toArray()['format'])->toBe('webp');
    });

    it('maps resolution 0.5k to low quality for gpt-image-2', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'resolution' => '0.5k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'low');
    });

    it('maps resolution 4k to high quality for gpt-image-2', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'resolution' => '4k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'high');
    });

    it('resolution-derived quality_mode wins over explicit model_settings for gpt-image-2', function (): void {
        $request = makeRequestData([
            'model' => 'openai/gpt-image-2',
            'resolution' => '2k',
            'model_settings' => ['quality_mode' => 'high'],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'medium');
        expect($normalized->toArray()['model_settings'])->toHaveKey('quality_mode', 'medium');
    });
});

describe('Seedream5Lite', function (): void {
    beforeEach(function (): void {
        $this->driver = app(Seedream5Lite::class);
    });

    it('defaults resolution to 3K when omitted', function (): void {
        $request = makeRequestData([
            'model' => 'bytedance/seedream-5-lite',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['size'])->toBe('3K');
    });

    it('maps resolution to size field with nearest-higher fallback', function (): void {
        $request = makeRequestData([
            'model' => 'bytedance/seedream-5-lite',
            'resolution' => '1k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['size'])->toBe('2K');
    });

    it('maps explicit 3k resolution correctly', function (): void {
        $request = makeRequestData([
            'model' => 'bytedance/seedream-5-lite',
            'resolution' => '3k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['size'])->toBe('3K');
    });

    it('uses highest fallback for 4k which exceeds available tiers', function (): void {
        $request = makeRequestData([
            'model' => 'bytedance/seedream-5-lite',
            'resolution' => '4k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['size'])->toBe('3K');
    });

    it('maps as_input_image to match_input_image', function (): void {
        $request = makeRequestData([
            'model' => 'bytedance/seedream-5-lite',
            'aspect_ratio' => 'as_input_image',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['aspect_ratio'])->toBe('match_input_image');
    });

    it('clamps webp to png upstream while preserving canonical webp', function (): void {
        $request = makeRequestData([
            'model' => 'bytedance/seedream-5-lite',
            'format' => 'webp',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
        expect($normalized->toArray()['format'])->toBe('webp');
    });

    it('passes png through unchanged upstream and canonical', function (): void {
        $request = makeRequestData([
            'model' => 'bytedance/seedream-5-lite',
            'format' => 'png',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
        expect($normalized->toArray()['format'])->toBe('png');
    });

    it('sends jpeg as jpeg upstream and jpeg canonical', function (): void {
        $request = makeRequestData([
            'model' => 'bytedance/seedream-5-lite',
            'format' => 'jpeg',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpeg');
        expect($normalized->toArray()['format'])->toBe('jpeg');
    });

    it('defaults to png when no format requested', function (): void {
        $request = makeRequestData([
            'model' => 'bytedance/seedream-5-lite',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
        expect($normalized->toArray()['format'])->toBe('png');
    });
});

describe('NanoBananaPro', function (): void {
    beforeEach(function (): void {
        $this->driver = app(NanoBananaPro::class);
    });

    it('maps as_input_image to match_input_image', function (): void {
        $request = makeRequestData([
            'model' => 'google/nano-banana-pro',
            'aspect_ratio' => 'as_input_image',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['aspect_ratio'])->toBe('match_input_image');
    });

    it('defaults resolution to 2K', function (): void {
        $request = makeRequestData([
            'model' => 'google/nano-banana-pro',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['resolution'])->toBe('2K');
    });

    it('clamps webp to jpg upstream while preserving canonical webp', function (): void {
        $request = makeRequestData([
            'model' => 'google/nano-banana-pro',
            'format' => 'webp',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpg');
        expect($normalized->toArray()['format'])->toBe('webp');
    });

    it('passes png through unchanged upstream and canonical', function (): void {
        $request = makeRequestData([
            'model' => 'google/nano-banana-pro',
            'format' => 'png',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
        expect($normalized->toArray()['format'])->toBe('png');
    });

    it('defaults to jpg when no format requested', function (): void {
        $request = makeRequestData([
            'model' => 'google/nano-banana-pro',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpg');
        expect($normalized->toArray()['format'])->toBe('jpeg');
    });
});

describe('QwenImage', function (): void {
    beforeEach(function (): void {
        $this->driver = app(QwenImage::class);
    });

    it('falls back to 1:1 for as_input_image', function (): void {
        $request = makeRequestData([
            'model' => 'qwen/qwen-image',
            'aspect_ratio' => 'as_input_image',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['aspect_ratio'])->toBe('1:1');
    });

    it('rejects resolution 2k for qwen-image aspect-only model', function (): void {
        $request = makeRequestData([
            'model' => 'qwen/qwen-image',
            'resolution' => '2k',
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, "Field 'resolution' is not supported");
    });
});

describe('FluxKontextMax', function (): void {
    beforeEach(function (): void {
        $this->driver = app(FluxKontextMax::class);
    });

    it('rejects resolution 2k for flux-kontext-max aspect-only model', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-kontext-max',
            'resolution' => '2k',
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, "Field 'resolution' is not supported");
    });

    it('defaults to png when no format requested', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-kontext-max',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
        expect($normalized->toArray()['format'])->toBe('png');
    });

    it('passes png through unchanged upstream and canonical', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-kontext-max',
            'format' => 'png',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
        expect($normalized->toArray()['format'])->toBe('png');
    });

    it('sends jpeg as jpeg upstream and jpeg canonical', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-kontext-max',
            'format' => 'jpeg',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpeg');
        expect($normalized->toArray()['format'])->toBe('jpeg');
    });

    it('clamps webp to png upstream while preserving canonical webp', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-kontext-max',
            'format' => 'webp',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
        expect($normalized->toArray()['format'])->toBe('webp');
    });

    it('maps as_input_image to match_input_image', function (): void {
        $request = makeRequestData([
            'model' => 'black-forest-labs/flux-kontext-max',
            'aspect_ratio' => 'as_input_image',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['aspect_ratio'])->toBe('match_input_image');
    });
});

describe('PImageEdit', function (): void {
    beforeEach(function (): void {
        $this->driver = app(PImageEdit::class);
    });

    it('rejects resolution 2k for p-image-edit aspect-only model', function (): void {
        $request = makeRequestData([
            'model' => 'prunaai/p-image-edit',
            'resolution' => '2k',
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, "Field 'resolution' is not supported");
    });

    it('maps as_input_image to match_input_image', function (): void {
        $request = makeRequestData([
            'model' => 'prunaai/p-image-edit',
            'aspect_ratio' => 'as_input_image',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['aspect_ratio'])->toBe('match_input_image');
    });
});

describe('RecraftV4Pro', function (): void {
    beforeEach(function (): void {
        $this->driver = app(RecraftV4Pro::class);
    });

    it('rejects resolution 2k for recraft-v4-pro aspect-only model', function (): void {
        $request = makeRequestData([
            'model' => 'recraft-ai/recraft-v4-pro',
            'resolution' => '2k',
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, "Field 'resolution' is not supported");
    });
});

describe('Pricing', function (): void {
    function makeRecordWithPayload(string $model, array $effectivePayload, int $imageCount = 1): ImageGenerationRequestRecord
    {
        $record = new ImageGenerationRequestRecord;
        $record->model = $model;
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->effective_payload = $effectivePayload;
        $record->save();

        return $record;
    }

    function makeResponse(int $imageCount): ImageGenerationResponseData
    {
        $images = [];
        for ($i = 0; $i < $imageCount; $i++) {
            $images[] = new GeneratedImageData(
                providerAssetId: null,
                mimeType: 'image/jpeg',
                binaryPayload: null,
                sourceUrl: 'https://example.com/img.jpg',
            );
        }

        return new ImageGenerationResponseData(
            model: 'test/model',
            provider: 'replicate',
            prompt: 'test',
            images: $images,
        );
    }

    it('PImage charges 0.005 USD per image', function (): void {
        $driver = app(PImage::class);
        $record = makeRecordWithPayload('prunaai/p-image', []);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->amountMicros)->toBe(5_000);
        expect($price->currency)->toBe('USD');
        expect($price->source)->toBe('calculated');
        expect($price->toDecimalString())->toBe('0.005000');
    });

    it('PImage multiplies by output image count', function (): void {
        $driver = app(PImage::class);
        $record = makeRecordWithPayload('prunaai/p-image', []);
        $response = makeResponse(3);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(15_000);
        expect($price->breakdown['image_count'])->toBe(3);
    });

    it('PImage returns null for zero images', function (): void {
        $driver = app(PImage::class);
        $record = makeRecordWithPayload('prunaai/p-image', []);
        $response = makeResponse(0);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->toBeNull();
    });

    it('PImageEdit charges 0.01 USD per image', function (): void {
        $driver = app(PImageEdit::class);
        $record = makeRecordWithPayload('prunaai/p-image-edit', []);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(10_000);
        expect($price->toDecimalString())->toBe('0.010000');
    });

    it('NanoBanana2 charges 0.067 for 1K', function (): void {
        $driver = app(NanoBanana2::class);
        $record = makeRecordWithPayload('google/nano-banana-2', ['resolution' => '1k']);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(67_000);
        expect($price->toDecimalString())->toBe('0.067000');
    });

    it('NanoBanana2 charges 0.151 for 4K', function (): void {
        $driver = app(NanoBanana2::class);
        $record = makeRecordWithPayload('google/nano-banana-2', ['resolution' => '4k']);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(151_000);
    });

    it('NanoBanana2 charges 0.101 for 2K', function (): void {
        $driver = app(NanoBanana2::class);
        $record = makeRecordWithPayload('google/nano-banana-2', ['resolution' => '2k']);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(101_000);
    });

    it('NanoBananaPro charges 0.150 for 1K', function (): void {
        $driver = app(NanoBananaPro::class);
        $record = makeRecordWithPayload('google/nano-banana-pro', ['resolution' => '1k']);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(150_000);
    });

    it('NanoBananaPro charges 0.150 for 2K', function (): void {
        $driver = app(NanoBananaPro::class);
        $record = makeRecordWithPayload('google/nano-banana-pro', ['resolution' => '2k']);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(150_000);
    });

    it('NanoBananaPro charges 0.300 for 4K', function (): void {
        $driver = app(NanoBananaPro::class);
        $record = makeRecordWithPayload('google/nano-banana-pro', ['resolution' => '4k']);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(300_000);
    });

    it('Flux2Max charges 0.07 for 1MP with run_cost breakdown', function (): void {
        $driver = app(Flux2Max::class);
        $record = makeRecordWithPayload('black-forest-labs/flux-2-max', ['resolution' => '1k', 'input_megapixels' => 0.0]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(70_000);
        expect($price->breakdown['run_cost_micros'])->toBe(40_000);
        expect($price->breakdown['output_megapixel_cost_micros'])->toBe(30_000);
        expect($price->breakdown['output_megapixel_micros'])->toBe(30_000);
        expect($price->breakdown['megapixels'])->toBe(1);
    });

    it('Flux2Max charges 0.10 for 2MP with run_cost breakdown', function (): void {
        $driver = app(Flux2Max::class);
        $record = makeRecordWithPayload('black-forest-labs/flux-2-max', ['resolution' => '2k', 'input_megapixels' => 0.0]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(100_000);
        expect($price->breakdown['run_cost_micros'])->toBe(40_000);
        expect($price->breakdown['output_megapixel_cost_micros'])->toBe(60_000);
        expect($price->breakdown['megapixels'])->toBe(2);
    });

    it('Flux2Max charges 0.16 for 4MP with run_cost breakdown', function (): void {
        $driver = app(Flux2Max::class);
        $record = makeRecordWithPayload('black-forest-labs/flux-2-max', ['resolution' => '4k', 'input_megapixels' => 0.0]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(160_000);
        expect($price->breakdown['run_cost_micros'])->toBe(40_000);
        expect($price->breakdown['output_megapixel_cost_micros'])->toBe(120_000);
        expect($price->breakdown['megapixels'])->toBe(4);
    });

    it('GptImage15 high quality charges 0.136 regardless of aspect ratio', function (): void {
        $driver = app(GptImage15::class);
        $record = makeRecordWithPayload('openai/gpt-image-1.5', [
            'aspect_ratio' => '1:1',
            'model_settings' => ['quality_mode' => 'high'],
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(136_000);
        expect($price->toDecimalString())->toBe('0.136000');
        expect($price->breakdown['quality_mode'])->toBe('high');
    });

    it('GptImage15 low quality charges 0.013 regardless of aspect ratio', function (): void {
        $driver = app(GptImage15::class);
        $record = makeRecordWithPayload('openai/gpt-image-1.5', [
            'aspect_ratio' => '1:1',
            'model_settings' => ['quality_mode' => 'low'],
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(13_000);
        expect($price->toDecimalString())->toBe('0.013000');
    });

    it('GptImage15 medium quality charges 0.050 regardless of aspect ratio', function (): void {
        $driver = app(GptImage15::class);
        $record = makeRecordWithPayload('openai/gpt-image-1.5', [
            'aspect_ratio' => '16:9',
            'model_settings' => ['quality_mode' => 'medium'],
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(50_000);
        expect($price->toDecimalString())->toBe('0.050000');
    });

    it('GptImage15 auto quality charges 0.136', function (): void {
        $driver = app(GptImage15::class);
        $record = makeRecordWithPayload('openai/gpt-image-1.5', [
            'model_settings' => ['quality_mode' => 'auto'],
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(136_000);
    });

    it('GptImage15 multiplies total by image count', function (): void {
        $driver = app(GptImage15::class);
        $record = makeRecordWithPayload('openai/gpt-image-1.5', [
            'aspect_ratio' => '1:1',
            'model_settings' => ['quality_mode' => 'low'],
        ]);
        $response = makeResponse(3);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(39_000);
        expect($price->breakdown['image_count'])->toBe(3);
    });

    it('GptImage15 defaults quality_mode to high when not set', function (): void {
        $driver = app(GptImage15::class);
        $record = makeRecordWithPayload('openai/gpt-image-1.5', [
            'aspect_ratio' => '1:1',
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(136_000);
    });

    it('GptImage2 auto quality charges 0.128', function (): void {
        $driver = app(GptImage2::class);
        $record = makeRecordWithPayload('openai/gpt-image-2', [
            'model_settings' => ['quality_mode' => 'auto'],
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(128_000);
        expect($price->toDecimalString())->toBe('0.128000');
    });

    it('GptImage2 low quality charges 0.012', function (): void {
        $driver = app(GptImage2::class);
        $record = makeRecordWithPayload('openai/gpt-image-2', [
            'model_settings' => ['quality_mode' => 'low'],
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(12_000);
        expect($price->toDecimalString())->toBe('0.012000');
    });

    it('GptImage2 medium quality charges 0.047', function (): void {
        $driver = app(GptImage2::class);
        $record = makeRecordWithPayload('openai/gpt-image-2', [
            'model_settings' => ['quality_mode' => 'medium'],
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(47_000);
        expect($price->toDecimalString())->toBe('0.047000');
    });

    it('GptImage2 high quality charges 0.128', function (): void {
        $driver = app(GptImage2::class);
        $record = makeRecordWithPayload('openai/gpt-image-2', [
            'model_settings' => ['quality_mode' => 'high'],
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(128_000);
    });

    it('GptImage2 defaults quality_mode to auto when not set', function (): void {
        $driver = app(GptImage2::class);
        $record = makeRecordWithPayload('openai/gpt-image-2', []);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(128_000);
    });

    it('GptImage2 multiplies total by image count', function (): void {
        $driver = app(GptImage2::class);
        $record = makeRecordWithPayload('openai/gpt-image-2', [
            'model_settings' => ['quality_mode' => 'low'],
        ]);
        $response = makeResponse(3);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(36_000);
        expect($price->breakdown['image_count'])->toBe(3);
    });

    it('GptImage2 returns null for zero images', function (): void {
        $driver = app(GptImage2::class);
        $record = makeRecordWithPayload('openai/gpt-image-2', []);
        $response = makeResponse(0);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->toBeNull();
    });

    it('FluxKontextMax charges 0.08 per image', function (): void {
        $driver = app(FluxKontextMax::class);
        $record = makeRecordWithPayload('black-forest-labs/flux-kontext-max', []);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(80_000);
    });

    it('Seedream5Lite charges 0.035 per image', function (): void {
        $driver = app(Seedream5Lite::class);
        $record = makeRecordWithPayload('bytedance/seedream-5-lite', []);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(35_000);
        expect($price->toDecimalString())->toBe('0.035000');
    });

    it('RecraftV4Pro charges 0.25 per image', function (): void {
        $driver = app(RecraftV4Pro::class);
        $record = makeRecordWithPayload('recraft-ai/recraft-v4-pro', []);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(250_000);
        expect($price->toDecimalString())->toBe('0.250000');
    });

    it('QwenImage charges 0.025 per image', function (): void {
        $driver = app(QwenImage::class);
        $record = makeRecordWithPayload('qwen/qwen-image', []);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(25_000);
        expect($price->toDecimalString())->toBe('0.025000');
    });

    it('NanoBanana2 prices 3k fallback as 4k', function (): void {
        $driver = app(NanoBanana2::class);
        $record = makeRecordWithPayload('google/nano-banana-2', ['resolution' => '4k']);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(151_000);
        expect($price->breakdown['resolution'])->toBe('4k');
    });

    it('NanoBanana2 prices above-highest fallback as 4k', function (): void {
        $driver = app(NanoBanana2::class);
        $record = makeRecordWithPayload('google/nano-banana-2', ['resolution' => '4k']);
        $response = makeResponse(2);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(302_000);
    });

    it('Flux2Max prices 3k fallback as 4k', function (): void {
        $driver = app(Flux2Max::class);
        $record = makeRecordWithPayload('black-forest-labs/flux-2-max', ['resolution' => '4k', 'input_megapixels' => 0.0]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(160_000);
        expect($price->breakdown['resolution'])->toBe('4k');
    });

    it('NanoBananaPro prices 3k fallback as 4k', function (): void {
        $driver = app(NanoBananaPro::class);
        $record = makeRecordWithPayload('google/nano-banana-pro', ['resolution' => '4k']);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(300_000);
        expect($price->breakdown['resolution'])->toBe('4k');
    });

    it('Flux2Max no input images is priced with run + output MP only', function (): void {
        $driver = app(Flux2Max::class);
        $record = makeRecordWithPayload('black-forest-labs/flux-2-max', ['resolution' => '1k', 'input_megapixels' => 0.0]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->amountMicros)->toBe(70_000);
        expect($price->breakdown['input_megapixels'])->toEqual(0.0);
        expect($price->breakdown['input_megapixel_cost_micros'])->toBe(0);
    });

    it('prices URL input image when remote image is safe and parseable', function (): void {
        $expectedMp = (200 * 100) / 1_000_000.0;

        $driver = app(Flux2Max::class);
        $record = makeRecordWithPayload('black-forest-labs/flux-2-max', [
            'resolution' => '1k',
            'input_megapixels' => $expectedMp,
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->breakdown['input_megapixels'])->toBe($expectedMp);
        $expectedInputCost = (int) ($expectedMp * 30_000);
        expect($price->breakdown['input_megapixel_cost_micros'])->toBe($expectedInputCost);
        expect($price->amountMicros)->toBe(40_000 + 30_000 + $expectedInputCost);
    });

    it('prices mixed base64 and URL input images', function (): void {
        $expectedMp = ((100 * 100) + (50 * 50)) / 1_000_000.0;

        $driver = app(Flux2Max::class);
        $record = makeRecordWithPayload('black-forest-labs/flux-2-max', [
            'resolution' => '1k',
            'input_megapixels' => $expectedMp,
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->breakdown['input_megapixels'])->toBe($expectedMp);
        $expectedInputCost = (int) ($expectedMp * 30_000);
        expect($price->breakdown['input_megapixel_cost_micros'])->toBe($expectedInputCost);
        expect($price->amountMicros)->toBe(40_000 + 30_000 + $expectedInputCost);
    });

    it('Flux2Max includes input MP surcharge for base64 input images', function (): void {
        $driver = app(Flux2Max::class);

        $expectedMp = (100 * 100) / 1_000_000.0;

        $record = makeRecordWithPayload('black-forest-labs/flux-2-max', [
            'resolution' => '1k',
            'input_megapixels' => $expectedMp,
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->breakdown['input_megapixels'])->toBe($expectedMp);
        expect($price->breakdown['input_megapixel_micros'])->toBe(30_000);
        $expectedInputCost = (int) ($expectedMp * 30_000);
        expect($price->breakdown['input_megapixel_cost_micros'])->toBe($expectedInputCost);
        expect($price->amountMicros)->toBe(40_000 + 30_000 + $expectedInputCost);
    });

    it('Flux2Max prices multiple base64 input images with cumulative MP', function (): void {
        $driver = app(Flux2Max::class);

        $expectedMp = ((200 * 100) + (50 * 50)) / 1_000_000.0;

        $record = makeRecordWithPayload('black-forest-labs/flux-2-max', [
            'resolution' => '1k',
            'input_megapixels' => $expectedMp,
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->breakdown['input_megapixels'])->toBe($expectedMp);
        $expectedInputCost = (int) ($expectedMp * 30_000);
        expect($price->breakdown['input_megapixel_cost_micros'])->toBe($expectedInputCost);
        expect($price->amountMicros)->toBe(40_000 + 30_000 + $expectedInputCost);
    });

    it('Flux2Max includes input MP surcharge for data-URI base64 input images', function (): void {
        $driver = app(Flux2Max::class);

        $expectedMp = (200 * 100) / 1_000_000.0;

        $record = makeRecordWithPayload('black-forest-labs/flux-2-max', [
            'resolution' => '1k',
            'input_megapixels' => $expectedMp,
        ]);
        $response = makeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->breakdown['input_megapixels'])->toBe($expectedMp);
        $expectedInputCost = (int) ($expectedMp * 30_000);
        expect($price->breakdown['input_megapixel_cost_micros'])->toBe($expectedInputCost);
        expect($price->amountMicros)->toBe(40_000 + 30_000 + $expectedInputCost);
    });

});
