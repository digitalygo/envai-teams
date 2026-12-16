<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\ProviderConfigurationException;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\Helpers\AspectRatioNormalizer;
use App\Services\AI\Helpers\CanonicalResolutionTier;
use App\Services\AI\Helpers\ImageFormatConverter;
use App\Services\AI\Helpers\ImageInputNormalizer;
use App\Services\AI\Helpers\ResolutionNormalizer;
use App\Services\AI\Providers\Vertex\Images\NanoBanana2;
use App\Services\AI\Providers\Vertex\Images\NanoBananaPro;
use App\Services\AI\Providers\Vertex\VertexProviderDriver;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Http;

describe('Vertex payload mapping', function (): void {
    it('builds minimal payload with prompt for nano-banana-2', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'A sunset',
            webhookUrl: 'https://example.com/webhook',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['contents'][0]['role'])->toBe('user');
        expect($payload['contents'][0]['parts'][0])->toBe(['text' => 'A sunset']);
        expect($payload['generationConfig']['responseModalities'])->toBe(['IMAGE', 'TEXT']);
        expect($payload['generationConfig']['imageConfig']['aspectRatio'])->toBe('1:1');
        expect($payload['generationConfig']['imageConfig']['imageSize'])->toBe('1K');
        expect($payload['generationConfig']['imageConfig']['imageOutputOptions']['mimeType'])->toBe('image/png');
    });

    it('builds minimal payload with prompt for nano-banana-pro', function (): void {
        $driver = new NanoBananaPro(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-pro',
            prompt: 'A cityscape',
            webhookUrl: 'https://example.com/webhook',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['contents'][0]['role'])->toBe('user');
        expect($payload['contents'][0]['parts'][0])->toBe(['text' => 'A cityscape']);
        expect($payload['generationConfig']['imageConfig']['imageSize'])->toBe('2K');
        expect($payload['generationConfig']['imageConfig']['imageOutputOptions']['mimeType'])->toBe('image/png');
    });

    it('maps aspect_ratio to generationConfig.imageConfig.aspectRatio', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            aspectRatio: '16:9',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['generationConfig']['imageConfig']['aspectRatio'])->toBe('16:9');
    });

    it('falls back to 1:1 for unsupported aspect_ratio', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            aspectRatio: '2:1',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['generationConfig']['imageConfig']['aspectRatio'])->toBe('1:1');
    });

    it('maps format to generationConfig.imageConfig.imageOutputOptions.mimeType', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            format: 'jpeg',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['generationConfig']['imageConfig']['imageOutputOptions']['mimeType'])->toBe('image/jpeg');
    });

    it('sends image/png upstream when canonical format is webp for nano-banana-2', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test webp',
            webhookUrl: 'https://example.com/webhook',
            format: 'webp',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($normalized->format)->toBe('webp');
        expect($payload['generationConfig']['imageConfig']['imageOutputOptions']['mimeType'])->toBe('image/png');
    });

    it('sends image/png upstream when canonical format is webp for nano-banana-pro', function (): void {
        $driver = new NanoBananaPro(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-pro',
            prompt: 'Test webp',
            webhookUrl: 'https://example.com/webhook',
            format: 'webp',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($normalized->format)->toBe('webp');
        expect($payload['generationConfig']['imageConfig']['imageOutputOptions']['mimeType'])->toBe('image/png');
    });

    it('maps resolution to generationConfig.imageConfig.imageSize', function (): void {
        $driver = new NanoBananaPro(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-pro',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            resolution: '4k',
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['generationConfig']['imageConfig']['imageSize'])->toBe('4K');
    });

    it('includes base64 input images as inlineData parts', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $base64 = validPngBase64();

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Edit this',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: $base64,
                    mimeType: 'image/png',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['contents'][0]['parts'])->toHaveCount(2);
        expect($payload['contents'][0]['parts'][0])->toBe(['text' => 'Edit this']);
        expect($payload['contents'][0]['parts'][1]['inlineData']['mimeType'])->toBe('image/png');
        expect($payload['contents'][0]['parts'][1]['inlineData']['data'])->toBe($base64);
    });

    it('strips data: prefix from base64 input images', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $base64 = validPngBase64();

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: "data:image/png;base64,{$base64}",
                    mimeType: 'image/png',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['contents'][0]['parts'][1]['inlineData']['data'])->toBe($base64);
    });
});

describe('Vertex url input image rejection', function (): void {
    it('rejects url type input images for NanoBanana2', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/image.png',
                ),
            ],
        );

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, 'Vertex models do not support input_images of type url.');
    });

    it('rejects url type input images for NanoBananaPro', function (): void {
        $driver = new NanoBananaPro(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-pro',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/image.png',
                ),
            ],
        );

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, 'Vertex models do not support input_images of type url.');
    });

    it('rejects mixed url and base64 input images', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: 'aW1hZ2VieXRlcw==',
                    mimeType: 'image/png',
                ),
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/image.png',
                ),
            ],
        );

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, 'Vertex models do not support input_images of type url.');
    });
});

describe('Vertex AI REST surface and auth', function (): void {
    it('builds express-mode endpoint with API key as query parameter', function (): void {
        Config::set('services.vertex.api_key', 'test-key-123');

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);

        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [[
                    'content' => ['parts' => [[
                        'inlineData' => ['mimeType' => 'image/png', 'data' => base64_encode('x')],
                    ]]],
                ]],
            ], 200),
        ]);

        $provider->submit($record, $modelDriver, ['contents' => []]);

        Http::assertSent(function (Request $request): bool {
            return str_starts_with($request->url(), 'https://aiplatform.googleapis.com/v1/')
                && str_contains($request->url(), '/publishers/google/models/gemini-3.1-flash-image-preview:generateContent')
                && str_contains($request->url(), '?key=test-key-123')
                && ! $request->hasHeader('x-goog-api-key');
        });
    });

    it('sends API key as query parameter not as header', function (): void {
        Config::set('services.vertex.api_key', 'my-api-key');

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);

        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [[
                    'content' => ['parts' => [[
                        'inlineData' => ['mimeType' => 'image/png', 'data' => base64_encode('x')],
                    ]]],
                ]],
            ], 200),
        ]);

        $provider->submit($record, $modelDriver, ['contents' => []]);

        Http::assertSent(function (Request $request): bool {
            return ! $request->hasHeader('x-goog-api-key')
                && str_contains($request->url(), '?key=my-api-key');
        });
    });

    it('does not include project or location in express-mode URL', function (): void {
        Config::set('services.vertex.api_key', 'test-key');

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);

        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [[
                    'content' => ['parts' => [[
                        'inlineData' => ['mimeType' => 'image/png', 'data' => base64_encode('x')],
                    ]]],
                ]],
            ], 200),
        ]);

        $provider->submit($record, $modelDriver, ['contents' => []]);

        Http::assertSent(function (Request $request): bool {
            $url = $request->url();

            return ! str_contains($url, '/projects/')
                && ! str_contains($url, '/locations/');
        });
    });
});

describe('Vertex config validation', function (): void {
    it('throws when API key is missing', function (): void {
        Config::set('services.vertex.api_key', null);

        Http::fake();

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);

        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->save();

        expect(fn () => $provider->submit($record, $modelDriver, ['contents' => []]))
            ->toThrow(ProviderConfigurationException::class, 'Image generation is temporarily unavailable because its provider is not configured.');

        Http::assertNothingSent();
    });

    it('does not require project or location for API-key mode', function (): void {
        Config::set('services.vertex.api_key', 'valid-key');

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);

        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [[
                    'content' => ['parts' => [[
                        'inlineData' => ['mimeType' => 'image/png', 'data' => base64_encode('x')],
                    ]]],
                ]],
            ], 200),
        ]);

        $result = $provider->submit($record, $modelDriver, ['contents' => []]);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
    });
});

describe('Vertex API key leak prevention on transport failure', function (): void {
    it('does not leak API key in exception message or metadata on ConnectionException', function (): void {
        $secretKey = 'vertex-secret-key-abc123';
        Config::set('services.vertex.api_key', $secretKey);

        Http::fake([
            'aiplatform.googleapis.com/*' => function () use ($secretKey): never {
                throw new ConnectionException(
                    'cURL error 6: Could not resolve host: https://aiplatform.googleapis.com/v1/publishers/google/models/gemini-3.1-flash-image-preview:generateContent?key='.$secretKey,
                );
            },
        ]);

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $thrown = null;

        try {
            $provider->submit($record, $modelDriver, ['contents' => []]);
        } catch (ProviderTransportException $e) {
            $thrown = $e;
        }

        expect($thrown)->not->toBeNull();
        expect($thrown->getMessage())->not->toContain($secretKey);
        expect($thrown->getMessage())->toBe('Vertex generateContent request failed.');

        $metaJson = json_encode($thrown->meta, JSON_THROW_ON_ERROR);

        expect($metaJson)->not->toContain($secretKey);
        expect($thrown->meta['error_hash'] ?? null)->toBeString()->not->toBeEmpty();
    });

    it('does not leak API key on ConnectionException when key has special URL characters', function (): void {
        $secretKey = 'key/with+special=chars&stuff';
        Config::set('services.vertex.api_key', $secretKey);

        Http::fake([
            'aiplatform.googleapis.com/*' => function () use ($secretKey): never {
                throw new ConnectionException(
                    'Connection timed out to https://aiplatform.googleapis.com/v1/publishers/google/models/gemini-3.1-flash-image-preview:generateContent?key='.urlencode($secretKey),
                );
            },
        ]);

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $thrown = null;

        try {
            $provider->submit($record, $modelDriver, ['contents' => []]);
        } catch (ProviderTransportException $e) {
            $thrown = $e;
        }

        expect($thrown)->not->toBeNull();
        expect($thrown->getMessage())->not->toContain($secretKey);
        expect($thrown->getMessage())->toBe('Vertex generateContent request failed.');

        $metaJson = json_encode($thrown->meta, JSON_THROW_ON_ERROR);

        expect($metaJson)->not->toContain($secretKey);
    });
});

describe('Vertex empty response handling', function (): void {
    it('returns failure when response has no candidates', function (): void {
        $driver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $update = $driver->interpretLifecyclePayload(['candidates' => []], $record);

        expect($update->status)->toBe(GenerationStatus::Failed);
        expect($update->failure)->not->toBeNull();
        expect($update->failure->code)->toBe('vertex_no_candidates');
    });

    it('returns failure when response has no inline image parts', function (): void {
        $driver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $payload = [
            'candidates' => [
                [
                    'content' => [
                        'parts' => [
                            ['text' => 'Just text, no image.'],
                        ],
                    ],
                ],
            ],
        ];

        $update = $driver->interpretLifecyclePayload($payload, $record);

        expect($update->status)->toBe(GenerationStatus::Failed);
        expect($update->failure)->not->toBeNull();
        expect($update->failure->code)->toBe('vertex_no_image_parts');
    });
});

describe('Vertex model_settings rejection', function (): void {
    it('rejects non-empty model_settings for NanoBanana2', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: ['safety_tolerance' => 2],
        );

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, 'Vertex models do not support model_settings.');
    });

    it('rejects non-empty model_settings for NanoBananaPro', function (): void {
        $driver = new NanoBananaPro(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-pro',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: ['custom_param' => true],
        );

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, 'Vertex models do not support model_settings.');
    });

    it('accepts null model_settings', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: null,
        );

        $normalized = $driver->normalizeRequest($request);

        expect($normalized->modelSettings)->toBeNull();
    });

    it('accepts empty array model_settings', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: [],
        );

        $normalized = $driver->normalizeRequest($request);

        expect($normalized->modelSettings)->toBeNull();
    });
});

describe('Vertex webhook rejection', function (): void {
    it('verifyWebhook throws ProviderResponseException', function (): void {
        Config::set('services.vertex.api_key', 'test-key');

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);

        $request = Illuminate\Http\Request::create('/webhooks/providers/vertex', 'POST');

        expect(fn () => $provider->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'Vertex provider does not support webhooks.');
    });
});

describe('Vertex malformed 2xx response', function (): void {
    it('returns Failed when 2xx body is null', function (): void {
        Config::set('services.vertex.api_key', 'test-key');

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response(null, 200),
        ]);

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $result = $provider->submit($record, $modelDriver, ['contents' => []]);

        expect($result->status)->toBe(GenerationStatus::Failed);
        expect($result->meta['failure_code'])->toBe('vertex_unusable_response');
    });

    it('returns Failed when 2xx body is a scalar', function (): void {
        Config::set('services.vertex.api_key', 'test-key');

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response('"just a string"', 200, ['Content-Type' => 'application/json']),
        ]);

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $result = $provider->submit($record, $modelDriver, ['contents' => []]);

        expect($result->status)->toBe(GenerationStatus::Failed);
        expect($result->meta['failure_code'])->toBe('vertex_unusable_response');
    });

    it('returns Failed when 2xx body is an empty array', function (): void {
        Config::set('services.vertex.api_key', 'test-key');

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([], 200),
        ]);

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);
        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $result = $provider->submit($record, $modelDriver, ['contents' => []]);

        expect($result->status)->toBe(GenerationStatus::Failed);
        expect($result->meta['failure_code'])->toBe('vertex_unusable_response');
    });
});

describe('Vertex HTTP request options', function (): void {
    it('does not send Expect header on generateContent requests', function (): void {
        Config::set('services.vertex.api_key', 'test-key');

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);

        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [[
                    'content' => ['parts' => [[
                        'inlineData' => ['mimeType' => 'image/png', 'data' => base64_encode('x')],
                    ]]],
                ]],
            ], 200),
        ]);

        $provider->submit($record, $modelDriver, ['contents' => []]);

        Http::assertSent(function (Request $request): bool {
            return ! $request->hasHeader('Expect');
        });
    });

    it('sends large Vertex payload successfully without Expect header', function (): void {
        Config::set('services.vertex.api_key', 'test-key');

        $factory = app(Factory::class);
        $provider = new VertexProviderDriver($factory);

        $modelDriver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test with large image'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $largeB64 = base64_encode(str_repeat('a', 2 * 1024 * 1024));

        $largePayload = [
            'contents' => [[
                'role' => 'user',
                'parts' => [
                    ['text' => 'Edit this large image'],
                    ['inlineData' => ['mimeType' => 'image/png', 'data' => $largeB64]],
                ],
            ]],
            'generationConfig' => [
                'responseModalities' => ['IMAGE', 'TEXT'],
            ],
        ];

        Http::fake([
            'aiplatform.googleapis.com/v1/publishers/google/models/*' => Http::response([
                'candidates' => [[
                    'content' => ['parts' => [[
                        'inlineData' => ['mimeType' => 'image/png', 'data' => base64_encode('y')],
                    ]]],
                ]],
            ], 200),
        ]);

        $result = $provider->submit($record, $modelDriver, $largePayload);

        expect($result->status)->toBe(GenerationStatus::Succeeded);

        Http::assertSent(function (Request $request): bool {
            return ! $request->hasHeader('Expect');
        });
    });
});

describe('Vertex inline image byte-size guard', function (): void {
    it('skips inline image that exceeds the 50 MB limit', function (): void {
        $driver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $oversizedRaw = str_repeat('x', 51 * 1024 * 1024);
        $oversizedB64 = base64_encode($oversizedRaw);

        $payload = [
            'candidates' => [
                [
                    'content' => [
                        'parts' => [
                            ['text' => 'Here:'],
                            [
                                'inlineData' => [
                                    'mimeType' => 'image/png',
                                    'data' => $oversizedB64,
                                ],
                            ],
                        ],
                    ],
                ],
            ],
        ];

        $update = $driver->interpretLifecyclePayload($payload, $record);

        expect($update->status)->toBe(GenerationStatus::Failed);
        expect($update->failure)->not->toBeNull();
        expect($update->failure->code)->toBe('vertex_no_image_parts');
    });

    it('accepts inline image within the 50 MB limit', function (): void {
        $driver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $smallRaw = str_repeat('x', 1024);
        $smallB64 = base64_encode($smallRaw);

        $payload = [
            'candidates' => [
                [
                    'content' => [
                        'parts' => [
                            ['text' => 'Here:'],
                            [
                                'inlineData' => [
                                    'mimeType' => 'image/png',
                                    'data' => $smallB64,
                                ],
                            ],
                        ],
                    ],
                ],
            ],
        ];

        $update = $driver->interpretLifecyclePayload($payload, $record);

        expect($update->status)->toBe(GenerationStatus::Succeeded);
        expect($update->response)->not->toBeNull();
        expect($update->response->images)->toHaveCount(1);
    });
});

describe('Vertex input image binary validation', function (): void {
    it('accepts valid PNG base64', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $base64 = validPngBase64();

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: $base64,
                    mimeType: 'image/png',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        $inlineData = $payload['contents'][0]['parts'][1]['inlineData'];
        expect($inlineData['mimeType'])->toBe('image/png');
        expect($inlineData['data'])->toBe($base64);
    });

    it('rejects GIF base64 disguised as image/png before payload build', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $base64 = validGifBase64();

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: $base64,
                    mimeType: 'image/png',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class);
    });

    it('uses normalized actual MIME when declared mime_type mismatches but actual bytes are supported', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $base64 = validJpegBase64();

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: $base64,
                    mimeType: 'image/png',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        $inlineData = $payload['contents'][0]['parts'][1]['inlineData'];
        expect($inlineData['mimeType'])->toBe('image/jpeg');
        expect($inlineData['data'])->toBe($base64);
    });

    it('rejects GIF upload-backed input with overridden mime_type before provider dispatch', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $base64 = validGifBase64();

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: $base64,
                    mimeType: 'image/png',
                    uploadId: 'upload-123',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class);
    });

    it('validates actual bytes for data-URI prefixed base64 input', function (): void {
        $driver = new NanoBanana2(
            app(AspectRatioNormalizer::class),
            app(ResolutionNormalizer::class),
            app(ImageInputNormalizer::class),
            app(ImageFormatConverter::class),
            app(CanonicalResolutionTier::class),
        );

        $base64 = validGifBase64();

        $request = new ImageGenerationRequestData(
            model: 'vertex/google/nano-banana-2',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            inputImages: [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: "data:image/png;base64,{$base64}",
                    mimeType: 'image/png',
                ),
            ],
        );

        $normalized = $driver->normalizeRequest($request);

        expect(fn () => $driver->buildProviderPayload($normalized))
            ->toThrow(ProviderResponseException::class);
    });
});

describe('Vertex safety rating confirmation', function (): void {
    it('keeps local safety failure without provider confirmation when ratings are HIGH or MEDIUM with blocked false or missing and finishReason STOP', function (array $rating, ?string $finishReason): void {
        $driver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $payload = [
            'candidates' => [
                [
                    'finishReason' => $finishReason,
                    'safetyRatings' => [$rating],
                    'content' => [
                        'parts' => [
                            ['text' => 'Withheld locally.'],
                        ],
                    ],
                ],
            ],
        ];

        $update = $driver->interpretLifecyclePayload($payload, $record);

        expect($update->status)->toBe(GenerationStatus::Failed)
            ->and($update->failure)->not->toBeNull()
            ->and($update->failure->code)->toBe('vertex_safety_block')
            ->and($update->failure->message)->toBe('Image generation blocked by safety filters')
            ->and($update->providerConfirmedFailure)->toBeFalse();
    })->with([
        'high_blocked_false_stop' => [
            ['category' => 'HARM_CATEGORY_HATE_SPEECH', 'probability' => 'HIGH', 'blocked' => false],
            'STOP',
        ],
        'medium_missing_blocked_stop' => [
            ['category' => 'HARM_CATEGORY_SEXUALLY_EXPLICIT', 'probability' => 'MEDIUM'],
            'STOP',
        ],
        'high_string_true_not_bool_stop' => [
            ['category' => 'HARM_CATEGORY_DANGEROUS_CONTENT', 'probability' => 'HIGH', 'blocked' => 'true'],
            'STOP',
        ],
    ]);

    it('confirms provider failure only on explicit finishReason SAFETY or strict blocked true', function (array $safetyRatings, ?string $finishReason): void {
        $driver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $payload = [
            'candidates' => [
                [
                    'finishReason' => $finishReason,
                    'safetyRatings' => $safetyRatings,
                ],
            ],
        ];

        $update = $driver->interpretLifecyclePayload($payload, $record);

        expect($update->status)->toBe(GenerationStatus::Failed)
            ->and($update->failure)->not->toBeNull()
            ->and($update->failure->code)->toBe('vertex_safety_block')
            ->and($update->failure->message)->toBe('Image generation blocked by safety filters')
            ->and($update->providerConfirmedFailure)->toBeTrue();
    })->with([
        'finish_reason_safety' => [
            [['category' => 'HARM_CATEGORY_HATE_SPEECH', 'probability' => 'LOW', 'blocked' => false]],
            'SAFETY',
        ],
        'strict_blocked_true_with_stop' => [
            [
                ['category' => 'HARM_CATEGORY_HATE_SPEECH', 'probability' => 'HIGH', 'blocked' => false],
                ['category' => 'HARM_CATEGORY_DANGEROUS_CONTENT', 'probability' => 'LOW', 'blocked' => true],
            ],
            'STOP',
        ],
    ]);

    it('does not treat non-boolean blocked with LOW probability as safety block', function (): void {
        $driver = app(NanoBanana2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'vertex/google/nano-banana-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $payload = [
            'candidates' => [
                [
                    'finishReason' => 'STOP',
                    'safetyRatings' => [
                        ['category' => 'HARM_CATEGORY_HATE_SPEECH', 'probability' => 'LOW', 'blocked' => 'true'],
                    ],
                    'content' => [
                        'parts' => [
                            ['text' => 'No image.'],
                        ],
                    ],
                ],
            ],
        ];

        $update = $driver->interpretLifecyclePayload($payload, $record);

        expect($update->status)->toBe(GenerationStatus::Failed)
            ->and($update->failure?->code)->toBe('vertex_no_image_parts')
            ->and($update->providerConfirmedFailure)->toBeFalse();
    });
});
