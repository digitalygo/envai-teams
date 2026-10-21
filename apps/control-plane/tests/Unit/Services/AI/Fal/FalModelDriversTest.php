<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Providers\Fal\Images\Flux2Pro;
use App\Services\AI\Providers\Fal\Images\FluxSchnell;
use App\Services\AI\Providers\Fal\Images\NanoBanana2;
use App\Services\AI\Providers\Fal\Images\NanoBanana2Edit;
use App\Services\AI\Providers\Fal\Images\NanoBananaPro;
use Illuminate\Support\Facades\Http;

function fakePngBytes(): string
{
    return base64_decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', true);
}

function falMakeRequestData(array $overrides = []): ImageGenerationRequestData
{
    return new ImageGenerationRequestData(
        model: $overrides['model'] ?? 'fal/google/nano-banana-2',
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

describe('FalNanoBanana2', function (): void {
    beforeEach(function (): void {
        $this->driver = app(NanoBanana2::class);
    });

    it('has correct model code', function (): void {
        expect(NanoBanana2::model())->toBe('fal/google/nano-banana-2');
        expect(NanoBanana2::canonicalModel())->toBe('google/nano-banana-2');
        expect(NanoBanana2::provider())->toBe('fal');
        expect(NanoBanana2::upstreamModel())->toBe('fal-ai/nano-banana-2');
    });

    it('maps prompt and default values into payload', function (): void {
        $request = falMakeRequestData();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('prompt', 'Test prompt');
        expect($payload)->toHaveKey('output_format', 'png');
        expect($payload)->toHaveKey('resolution', '1K');
        expect($payload)->toHaveKey('aspect_ratio', '1:1');
    });

    it('maps resolution with nearest-higher fallback', function (): void {
        $request = falMakeRequestData(['resolution' => '3k']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['resolution'])->toBe('4K');
        expect($normalized->toArray()['resolution'])->toBe('4k');
    });

    it('fallback to 1:1 when as_input_image is passed', function (): void {
        $request = falMakeRequestData(['aspect_ratio' => 'as_input_image']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['aspect_ratio'])->toBe('1:1');
    });

    it('throws on unknown model_settings key', function (): void {
        $request = falMakeRequestData([
            'model_settings' => ['unknown_key' => 'value'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('rejects input_images on base text-to-image endpoint', function (): void {
        $request = falMakeRequestData([
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('sanitizes failure payload', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        $payload = [
            'status' => 'ERROR',
            'error' => 'NSFW content detected: prompt contained "forbidden terms here"',
        ];

        $failure = $this->driver->normalizeFailure($payload, $record);

        expect($failure->code)->toBe('fal_error');
        expect($failure->message)->toBe('Image generation failed');
        expect($failure->message)->not->toContain('NSFW');
        expect($failure->message)->not->toContain('forbidden');
        expect($failure->meta)->toHaveKey('error_hash');
        expect($failure->meta)->toHaveKey('fal_status', 'ERROR');
    });

    it('supports documented model settings', function (): void {
        $request = falMakeRequestData([
            'model_settings' => [
                'num_images' => 2,
                'seed' => 42,
                'safety_tolerance' => '5',
                'enable_web_search' => true,
                'limit_generations' => false,
                'thinking_level' => 'high',
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('num_images', 2);
        expect($payload)->toHaveKey('seed', 42);
        expect($payload)->toHaveKey('safety_tolerance', '5');
        expect($payload)->toHaveKey('enable_web_search', true);
        expect($payload)->toHaveKey('limit_generations', false);
        expect($payload)->toHaveKey('thinking_level', 'high');
    });

    it('normalizes webhook payload shape', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        $payload = [
            'request_id' => 'req-wh-1',
            'status' => 'OK',
            'payload' => [
                'images' => [
                    ['url' => 'https://fal.media/files/out.png'],
                ],
            ],
        ];

        $update = $this->driver->interpretLifecyclePayload($payload, $record);

        expect($update->status)->toBe(GenerationStatus::Succeeded);
        expect($update->response)->not->toBeNull();
        expect($update->response->images)->toHaveCount(1);
    });

    it('normalizes queue result shape', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        $payload = [
            'request_id' => 'req-q-1',
            'status' => 'COMPLETED',
            'images' => [
                ['url' => 'https://fal.media/files/out2.png'],
            ],
        ];

        $update = $this->driver->interpretLifecyclePayload($payload, $record);

        expect($update->status)->toBe(GenerationStatus::Succeeded);
        expect($update->response->images)->toHaveCount(1);
    });

    it('uses documented jpeg token not jpg alias', function (): void {
        $request = falMakeRequestData(['format' => 'jpeg']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('jpeg');
    });

    it('passes webp through to NanoBanana2', function (): void {
        $request = falMakeRequestData(['format' => 'webp']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('webp');
        expect($normalized->toArray()['format'])->toBe('webp');
    });

    it('passes png through to NanoBanana2', function (): void {
        $request = falMakeRequestData(['format' => 'png']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('png');
    });
});

describe('FalNanoBanana2Edit', function (): void {
    beforeEach(function (): void {
        $this->driver = app(NanoBanana2Edit::class);
    });

    it('has correct model code', function (): void {
        expect(NanoBanana2Edit::model())->toBe('fal/google/nano-banana-2-edit');
        expect(NanoBanana2Edit::canonicalModel())->toBe('google/nano-banana-2');
        expect(NanoBanana2Edit::provider())->toBe('fal');
        expect(NanoBanana2Edit::upstreamModel())->toBe('fal-ai/nano-banana-2/edit');
    });

    it('converts URL input_images to data URIs before Fal dispatch', function (): void {
        $png = fakePngBytes();
        Http::fake([
            'example.com/img.jpg' => Http::response($png, 200, ['Content-Type' => 'image/png']),
        ]);

        $request = falMakeRequestData([
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('prompt', 'Test prompt');
        expect($payload)->toHaveKey('output_format', 'png');
        expect($payload)->toHaveKey('resolution', '1K');
        expect($payload)->toHaveKey('aspect_ratio', '1:1');
        expect($payload)->toHaveKey('image_urls');
        expect($payload['image_urls'])->toBeArray()->toHaveCount(1);
        expect($payload['image_urls'][0])->toStartWith('data:image/png;base64,');
        expect($payload['image_urls'][0])->not->toContain('example.com');
    });

    it('converts base64 images to data URIs in image_urls', function (): void {
        $request = falMakeRequestData([
            'input_images' => [
                new InputImageData(InputImageType::Base64, validPngBase64(), mimeType: 'image/png'),
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['image_urls'])->toBeArray()->toHaveCount(1);
        expect($payload['image_urls'][0])->toStartWith('data:image/png;base64,');
    });

    it('converts multiple URL input_images to data URIs', function (): void {
        $png = fakePngBytes();
        Http::fake([
            'example.com/a.jpg' => Http::response($png, 200, ['Content-Type' => 'image/jpeg']),
            'example.com/b.jpg' => Http::response($png, 200, ['Content-Type' => 'image/jpeg']),
        ]);

        $request = falMakeRequestData([
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/a.jpg'),
                new InputImageData(InputImageType::Url, 'https://example.com/b.jpg'),
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['image_urls'])->toBeArray()->toHaveCount(2);
        expect($payload['image_urls'][0])->toStartWith('data:');
        expect($payload['image_urls'][0])->not->toContain('example.com');
        expect($payload['image_urls'][1])->toStartWith('data:');
        expect($payload['image_urls'][1])->not->toContain('example.com');
    });

    it('throws when URL fetch fails', function (): void {
        Http::fake([
            'example.com/img.jpg' => Http::response('', 500),
        ]);

        $request = falMakeRequestData([
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);

        expect(fn () => $this->driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws when URL returns non-image MIME type', function (): void {
        Http::fake([
            'example.com/img.jpg' => Http::response('fake-body', 200, ['Content-Type' => 'text/html']),
        ]);

        $request = falMakeRequestData([
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);

        expect(fn () => $this->driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws when URL returns empty body', function (): void {
        Http::fake([
            'example.com/img.jpg' => Http::response('', 200, ['Content-Type' => 'image/png']),
        ]);

        $request = falMakeRequestData([
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);

        expect(fn () => $this->driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws when URL resolves to private host', function (): void {
        Http::fake();

        $request = falMakeRequestData([
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://127.0.0.1/img.jpg'),
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);

        expect(fn () => $this->driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class);

        Http::assertNothingSent();
    });

    it('allows request without input_images at normalize layer (router validates required fields)', function (): void {
        $request = falMakeRequestData();

        expect(fn () => $this->driver->normalizeRequest($request))
            ->not->toThrow(ProviderResponseException::class);
    });

    it('maps resolution with nearest-higher fallback', function (): void {
        $png = fakePngBytes();
        Http::fake([
            'example.com/img.jpg' => Http::response($png, 200, ['Content-Type' => 'image/png']),
        ]);

        $request = falMakeRequestData([
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
            'resolution' => '3k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['resolution'])->toBe('4K');
    });

    it('supports documented model settings', function (): void {
        $png = fakePngBytes();
        Http::fake([
            'example.com/img.jpg' => Http::response($png, 200, ['Content-Type' => 'image/png']),
        ]);

        $request = falMakeRequestData([
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
            'model_settings' => [
                'num_images' => 2,
                'seed' => 42,
                'safety_tolerance' => '5',
                'enable_web_search' => true,
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('num_images', 2);
        expect($payload)->toHaveKey('seed', 42);
        expect($payload)->toHaveKey('safety_tolerance', '5');
        expect($payload)->toHaveKey('enable_web_search', true);
    });

    it('normalizes webhook success payload with images', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2-edit';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        $payload = [
            'request_id' => 'req-edit-wh-1',
            'status' => 'OK',
            'payload' => [
                'images' => [
                    ['url' => 'https://fal.media/files/edit-out.png'],
                ],
            ],
        ];

        $update = $this->driver->interpretLifecyclePayload($payload, $record);

        expect($update->status)->toBe(GenerationStatus::Succeeded);
        expect($update->response)->not->toBeNull();
        expect($update->response->images)->toHaveCount(1);
    });

    it('calculates price same as base nano-banana-2', function (): void {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'fal/google/nano-banana-2-edit';
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->effective_payload = ['resolution' => '1k'];
        $record->save();

        $response = new ImageGenerationResponseData(
            model: 'fal/google/nano-banana-2-edit',
            provider: 'fal',
            prompt: 'test',
            images: [
                new GeneratedImageData(
                    providerAssetId: null,
                    mimeType: 'image/png',
                    binaryPayload: null,
                    sourceUrl: 'https://example.com/img.jpg',
                ),
            ],
        );

        $price = $this->driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->amountMicros)->toBe(39_000);
    });
});

describe('FalNanoBananaPro', function (): void {
    beforeEach(function (): void {
        $this->driver = app(NanoBananaPro::class);
    });

    it('has correct model code', function (): void {
        expect(NanoBananaPro::model())->toBe('fal/google/nano-banana-pro');
        expect(NanoBananaPro::canonicalModel())->toBe('google/nano-banana-pro');
        expect(NanoBananaPro::provider())->toBe('fal');
        expect(NanoBananaPro::upstreamModel())->toBe('fal-ai/nano-banana-pro');
    });

    it('defaults resolution to 1K and aspect_ratio to 1:1', function (): void {
        $request = falMakeRequestData(['model' => 'fal/google/nano-banana-pro']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['resolution'])->toBe('1K');
        expect($payload['aspect_ratio'])->toBe('1:1');
    });

    it('rejects input_images on base endpoint', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/google/nano-banana-pro',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('supports documented model settings', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/google/nano-banana-pro',
            'model_settings' => [
                'num_images' => 3,
                'enable_web_search' => true,
                'limit_generations' => true,
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('num_images', 3);
        expect($payload)->toHaveKey('enable_web_search', true);
        expect($payload)->toHaveKey('limit_generations', true);
    });
});

describe('FalFlux2Pro', function (): void {
    beforeEach(function (): void {
        $this->driver = app(Flux2Pro::class);
    });

    it('has correct model code', function (): void {
        expect(Flux2Pro::model())->toBe('fal/flux/flux-2-pro');
        expect(Flux2Pro::canonicalModel())->toBe('flux/flux-2-pro');
        expect(Flux2Pro::provider())->toBe('fal');
        expect(Flux2Pro::upstreamModel())->toBe('fal-ai/flux-2-pro');
    });

    it('maps dimensions to image_size object', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-2-pro',
            'dimensions' => new ImageDimensionsData(1024, 768),
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['image_size'])->toBe(['width' => 1024, 'height' => 768]);
    });

    it('defaults image_size to square_hd', function (): void {
        $request = falMakeRequestData(['model' => 'fal/flux/flux-2-pro']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['image_size'])->toBe('square_hd');
    });

    it('maps aspect_ratio to image_size preset', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-2-pro',
            'aspect_ratio' => '1:1',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['image_size'])->toBe('square_hd');
    });

    it('adapts resolution to dimensions for Flux2Pro', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-2-pro',
            'resolution' => '2k',
        ]);

        $normalized = $this->driver->normalizeRequest($request);

        expect($normalized->dimensions)->not->toBeNull();
        expect($normalized->dimensions->width)->toBe(2048);
        expect($normalized->dimensions->height)->toBe(2048);
    });

    it('rejects input_images on base endpoint', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-2-pro',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('supports seed model setting', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-2-pro',
            'model_settings' => ['seed' => 42],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('seed', 42);
    });

    it('uses documented jpeg token not jpg alias', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-2-pro',
            'format' => 'jpeg',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('jpeg');
    });

    it('passes png through to Flux2Pro', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-2-pro',
            'format' => 'png',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('png');
    });

    it('clamps webp to documented default jpeg', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-2-pro',
            'format' => 'webp',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('jpeg');
        expect($normalized->toArray()['format'])->toBe('webp');
    });
});

describe('FalFluxSchnell', function (): void {
    beforeEach(function (): void {
        $this->driver = app(FluxSchnell::class);
    });

    it('has correct model code', function (): void {
        expect(FluxSchnell::model())->toBe('fal/flux/flux-schnell');
        expect(FluxSchnell::canonicalModel())->toBe('flux/flux-schnell');
        expect(FluxSchnell::provider())->toBe('fal');
        expect(FluxSchnell::upstreamModel())->toBe('fal-ai/flux/schnell');
    });

    it('maps dimensions to image_size object', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-schnell',
            'dimensions' => new ImageDimensionsData(512, 512),
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['image_size'])->toBe(['width' => 512, 'height' => 512]);
    });

    it('adapts resolution to dimensions for FluxSchnell', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-schnell',
            'resolution' => '2k',
        ]);

        $normalized = $this->driver->normalizeRequest($request);

        expect($normalized->dimensions)->not->toBeNull();
        expect($normalized->dimensions->width)->toBe(2048);
        expect($normalized->dimensions->height)->toBe(2048);
    });

    it('defaults format to jpeg', function (): void {
        $request = falMakeRequestData(['model' => 'fal/flux/flux-schnell']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpeg');
    });

    it('rejects input_images on base endpoint', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-schnell',
            'input_images' => [
                new InputImageData(InputImageType::Url, 'https://example.com/img.jpg'),
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('supports num_inference_steps and guidance_scale model settings', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-schnell',
            'model_settings' => [
                'num_inference_steps' => 8,
                'guidance_scale' => 7.0,
                'num_images' => 2,
                'acceleration' => 'high',
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('num_inference_steps', 8);
        expect($payload)->toHaveKey('guidance_scale', 7.0);
        expect($payload)->toHaveKey('num_images', 2);
        expect($payload)->toHaveKey('acceleration', 'high');
    });

    it('uses documented jpeg token not jpg alias', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-schnell',
            'format' => 'jpeg',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('jpeg');
    });

    it('passes png through to FluxSchnell', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-schnell',
            'format' => 'png',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('png');
    });

    it('clamps webp to documented default jpeg', function (): void {
        $request = falMakeRequestData([
            'model' => 'fal/flux/flux-schnell',
            'format' => 'webp',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload['output_format'])->toBe('jpeg');
        expect($normalized->toArray()['format'])->toBe('webp');
    });
});

describe('Fal Pricing', function (): void {
    function falMakeRecord(string $model, array $effectivePayload, int $imageCount = 1): ImageGenerationRequestRecord
    {
        return ImageGenerationRequestRecord::factory()->create([
            'model' => $model,
            'webhook_url' => 'https://example.com/webhook',
            'callback_token' => 'test-token',
            'effective_payload' => $effectivePayload,
        ]);
    }

    function falMakeResponse(int $imageCount): ImageGenerationResponseData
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
            provider: 'fal',
            prompt: 'test',
            images: $images,
        );
    }

    it('NanoBanana2 charges 0.082 USD per 1K image', function (): void {
        $driver = app(NanoBanana2::class);
        $record = falMakeRecord('fal/google/nano-banana-2', ['resolution' => '1k']);
        $response = falMakeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->amountMicros)->toBe(82_000);
        expect($price->currency)->toBe('USD');
        expect($price->toDecimalString())->toBe('0.082000');
    });

    it('NanoBanana2 charges 0.162 USD for 4K', function (): void {
        $driver = app(NanoBanana2::class);
        $record = falMakeRecord('fal/google/nano-banana-2', ['resolution' => '4k']);
        $response = falMakeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(162_000);
    });

    it('NanoBananaPro charges 0.150 USD per 1K image', function (): void {
        $driver = app(NanoBananaPro::class);
        $record = falMakeRecord('fal/google/nano-banana-pro', ['resolution' => '1k']);
        $response = falMakeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->amountMicros)->toBe(150_000);
        expect($price->toDecimalString())->toBe('0.150000');
    });

    it('NanoBananaPro charges 0.300 USD for 4K', function (): void {
        $driver = app(NanoBananaPro::class);
        $record = falMakeRecord('fal/google/nano-banana-pro', ['resolution' => '4k']);
        $response = falMakeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(300_000);
    });

    it('Flux2Pro charges 0.030 USD per image', function (): void {
        $driver = app(Flux2Pro::class);
        $record = falMakeRecord('fal/flux/flux-2-pro', []);
        $response = falMakeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->amountMicros)->toBe(30_000);
        expect($price->toDecimalString())->toBe('0.030000');
    });

    it('FluxSchnell charges 0.005 USD per image', function (): void {
        $driver = app(FluxSchnell::class);
        $record = falMakeRecord('fal/flux/flux-schnell', []);
        $response = falMakeResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->amountMicros)->toBe(5_000);
        expect($price->toDecimalString())->toBe('0.005000');
    });

    it('NanoBanana2 charges 0.246 USD for 3 1K images', function (): void {
        $driver = app(NanoBanana2::class);
        $record = falMakeRecord('fal/google/nano-banana-2', ['resolution' => '1k']);
        $response = falMakeResponse(3);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(246_000);
        expect($price->breakdown['image_count'])->toBe(3);
    });

    it('returns null for zero images', function (): void {
        $driver = app(NanoBanana2::class);
        $record = falMakeRecord('fal/google/nano-banana-2', ['resolution' => '1k']);
        $response = falMakeResponse(0);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->toBeNull();
    });
});
