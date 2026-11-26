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
use App\Services\AI\ModelCatalogService;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Providers\BytePlus\BytePlusProviderDriver;
use App\Services\AI\Providers\BytePlus\Images\Seedream40;
use App\Services\AI\Providers\BytePlus\Images\Seedream45;
use App\Services\AI\Providers\BytePlus\Images\Seedream50Lite;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Facades\Log;

function makeBytePlusRequest(array $overrides = []): ImageGenerationRequestData
{
    return new ImageGenerationRequestData(
        model: $overrides['model'] ?? 'seedream/seedream-5-0-lite',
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

function makeBytePlusRecordWithPayload(string $model, array $effectivePayload, int $imageCount = 1): ImageGenerationRequestRecord
{
    return ImageGenerationRequestRecord::factory()->create([
        'model' => $model,
        'webhook_url' => 'https://example.com/webhook',
        'callback_token' => 'test-token',
        'effective_payload' => $effectivePayload,
    ]);
}

function makeBytePlusResponse(int $imageCount): ImageGenerationResponseData
{
    $images = [];
    for ($i = 0; $i < $imageCount; $i++) {
        $images[] = new GeneratedImageData(
            providerAssetId: null,
            mimeType: 'image/png',
            binaryPayload: 'fake-png-data',
            sourceUrl: null,
            format: 'png',
        );
    }

    return new ImageGenerationResponseData(
        model: 'test/model',
        provider: 'byteplus',
        prompt: 'test',
        images: $images,
    );
}

describe('BytePlusProviderDriver registration', function (): void {
    it('registers byteplus provider with correct key', function (): void {
        $registry = app(ProviderRegistry::class);
        $registry->boot();

        $provider = $registry->provider('byteplus');

        expect($provider)->toBeInstanceOf(BytePlusProviderDriver::class);
        expect($provider->key())->toBe('byteplus');
    });

    it('registers all 3 model drivers', function (): void {
        $registry = app(ProviderRegistry::class);
        $registry->boot();

        $map = $registry->getModelMap();

        $expectedModels = [
            'byteplus/seedream/seedream-5-0-lite',
            'byteplus/seedream/seedream-4-5',
            'byteplus/seedream/seedream-4-0',
        ];

        foreach ($expectedModels as $code) {
            expect($map)->toHaveKey($code);
            expect($map[$code]['provider'])->toBe('byteplus');
        }
    });

    it('submits synchronously', function (): void {
        $provider = new BytePlusProviderDriver(app(Factory::class));

        expect($provider->submitsSynchronously())->toBeTrue();
    });

    it('sanitizes b64_json in submit meta for event recording', function (): void {
        $provider = new BytePlusProviderDriver(app(Factory::class));
        config()->set('services.byteplus.api_key', 'test-key');

        Http::fake([
            'ark.ap-southeast.bytepluses.com/*' => Http::response([
                'data' => [
                    ['b64_json' => base64_encode(str_repeat('a', 2000))],
                ],
            ], 200),
        ]);

        $record = ImageGenerationRequestRecord::factory()->create([
            'model' => 'seedream/seedream-5-0-lite',
            'webhook_url' => 'https://example.com/webhook',
            'callback_token' => 'test-token',
        ]);
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        $driver = app(Seedream50Lite::class);
        $result = $provider->submit($record, $driver, []);

        $sanitized = $result->meta['raw_response'] ?? null;
        $preserved = $result->meta['_raw_response_preserved'] ?? null;

        expect($sanitized)->toBeArray();
        expect($preserved)->toBeArray();

        $sanitizedItem = $sanitized['data'][0] ?? [];
        $preservedItem = $preserved['data'][0] ?? [];

        expect($sanitizedItem['b64_json'])->toBeArray();
        expect($sanitizedItem['b64_json']['_b64_omitted'])->toBeTrue();
        expect($sanitizedItem['b64_json']['_estimated_bytes'])->toBeInt()->toBeGreaterThan(0);
        expect($sanitizedItem['b64_json']['_b64_length'])->toBeInt()->toBeGreaterThan(0);
        expect($preservedItem['b64_json'])->toBeString()->toStartWith(base64_encode('aaa'));
    });

    it('logs only a static code and an error hash for upstream failures', function (): void {
        $provider = new BytePlusProviderDriver(app(Factory::class));
        config()->set('services.byteplus.api_key', 'test-key');

        Log::spy();

        Http::fake([
            'ark.ap-southeast.bytepluses.com/*' => Http::response([
                'error' => [
                    'code' => 'InvalidParameter',
                    'message' => 'MARKER-BYTEPLUS-UPSTREAM-MESSAGE',
                ],
            ], 400),
        ]);

        $record = ImageGenerationRequestRecord::factory()->create([
            'model' => 'seedream/seedream-5-0-lite',
            'webhook_url' => 'https://example.com/webhook',
            'callback_token' => 'test-token',
        ]);
        $record->webhook_url = 'https://example.com/webhook';
        $record->callback_token = 'test-token';
        $record->save();

        $driver = app(Seedream50Lite::class);

        expect(fn () => $provider->submit($record, $driver, []))->toThrow(ProviderResponseException::class);

        Log::shouldHaveReceived('warning', ['BytePlus image upstream error', Mockery::on(function (array $context): bool {
            $encoded = json_encode($context);

            return $encoded !== false
                && ! str_contains($encoded, 'MARKER-BYTEPLUS-UPSTREAM-MESSAGE')
                && array_keys($context) === ['http_status', 'error_hash'];
        })]);
    });
});

describe('BytePlus model driver identity', function (): void {
    it('Seedream50Lite has correct identity', function (): void {
        expect(Seedream50Lite::model())->toBe('byteplus/seedream/seedream-5-0-lite');
        expect(Seedream50Lite::canonicalModel())->toBe('seedream/seedream-5-0-lite');
        expect(Seedream50Lite::provider())->toBe('byteplus');
        expect(Seedream50Lite::upstreamModel())->toBe('seedream-5-0-260128');
    });

    it('Seedream45 has correct identity', function (): void {
        expect(Seedream45::model())->toBe('byteplus/seedream/seedream-4-5');
        expect(Seedream45::canonicalModel())->toBe('seedream/seedream-4-5');
        expect(Seedream45::provider())->toBe('byteplus');
        expect(Seedream45::upstreamModel())->toBe('seedream-4-5-251128');
    });

    it('Seedream40 has correct identity', function (): void {
        expect(Seedream40::model())->toBe('byteplus/seedream/seedream-4-0');
        expect(Seedream40::canonicalModel())->toBe('seedream/seedream-4-0');
        expect(Seedream40::provider())->toBe('byteplus');
        expect(Seedream40::upstreamModel())->toBe('seedream-4-0-250828');
    });

    it('all models return byteplus as provider', function (string $driverClass): void {
        expect($driverClass::provider())->toBe('byteplus');
    })->with([
        Seedream50Lite::class,
        Seedream45::class,
        Seedream40::class,
    ]);
});

describe('BytePlus payload mapping for Seedream 5.0 Lite', function (): void {
    beforeEach(function (): void {
        $this->driver = app(Seedream50Lite::class);
    });

    it('maps prompt into payload with model and response_format', function (): void {
        $request = makeBytePlusRequest();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('prompt', 'Test prompt');
        expect($payload)->toHaveKey('model', 'seedream-5-0-260128');
        expect($payload)->toHaveKey('response_format', 'b64_json');
    });

    it('maps dimensions to size WxH string', function (): void {
        $request = makeBytePlusRequest(['dimensions' => new ImageDimensionsData(1024, 768)]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '1024x768');
    });

    it('maps resolution 2k to size 2K', function (): void {
        $request = makeBytePlusRequest(['resolution' => '2k']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '2K');
    });

    it('dimensions takes precedence over resolution', function (): void {
        $request = makeBytePlusRequest([
            'resolution' => '2k',
            'dimensions' => new ImageDimensionsData(2048, 2048),
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '2048x2048');
    });

    it('defaults to lowest resolution tier 2K for Seedream 5.0 Lite', function (): void {
        $request = makeBytePlusRequest();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '2K');
    });

    it('formats output_format for jpeg when explicitly requested', function (): void {
        $request = makeBytePlusRequest(['format' => 'jpeg']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpeg');
    });

    it('clamps output_format to jpeg when canonical format is webp', function (): void {
        $request = makeBytePlusRequest(['format' => 'webp']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpeg');
    });

    it('sends output_format as png when explicitly requested', function (): void {
        $request = makeBytePlusRequest(['format' => 'png']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
    });

    it('defaults watermark to false in payload', function (): void {
        $request = makeBytePlusRequest();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('watermark', false);
    });

    it('respects explicit watermark=false', function (): void {
        $request = makeBytePlusRequest([
            'model_settings' => ['watermark' => false],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('watermark', false);
    });

    it('includes sequential_image_generation when set to auto', function (): void {
        $request = makeBytePlusRequest([
            'model_settings' => [
                'sequential_image_generation' => 'auto',
                'max_images' => 4,
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('sequential_image_generation', 'auto');
        expect($payload)->toHaveKey('sequential_image_generation_options');
        expect($payload['sequential_image_generation_options'])->toHaveKey('max_images', 4);
    });

    it('omits sequential_image_generation when disabled', function (): void {
        $request = makeBytePlusRequest();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->not->toHaveKey('sequential_image_generation');
        expect($payload)->not->toHaveKey('sequential_image_generation_options');
    });

    it('includes optimize_prompt_options with mode', function (): void {
        $request = makeBytePlusRequest([
            'model_settings' => ['optimize_prompt_mode' => 'standard'],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('optimize_prompt_options');
        expect($payload['optimize_prompt_options'])->toHaveKey('mode', 'standard');
        expect($payload)->not->toHaveKey('optimize_prompt');
    });

    it('throws on max_images out of range', function (): void {
        $request = makeBytePlusRequest([
            'model_settings' => ['max_images' => 16],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on unknown model_settings key', function (): void {
        $request = makeBytePlusRequest([
            'model_settings' => ['unknown_key' => 'value'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on invalid sequential_image_generation enum value', function (): void {
        $request = makeBytePlusRequest([
            'model_settings' => ['sequential_image_generation' => 'on'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on aspect_ratio for all BytePlus models', function (): void {
        $request = makeBytePlusRequest(['aspect_ratio' => '1:1']);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on quality for all BytePlus models', function (): void {
        $request = makeBytePlusRequest(['quality' => 80]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws when reference images exceed max of 14', function (): void {
        $driver = app(Seedream50Lite::class);
        $validPngBase64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==';
        $images = array_fill(0, 15, [
            'type' => 'base64',
            'payload' => $validPngBase64,
        ]);
        $inputImages = array_map(
            fn (array $i): InputImageData => new InputImageData(
                type: InputImageType::Base64,
                payload: $i['payload'],
                mimeType: 'image/png',
            ),
            $images,
        );
        $request = makeBytePlusRequest(['input_images' => $inputImages]);

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws when batch ref+generated exceeds 15', function (): void {
        $driver = app(Seedream50Lite::class);
        $validPngBase64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==';
        $images = array_fill(0, 10, [
            'type' => 'base64',
            'payload' => $validPngBase64,
        ]);
        $inputImages = array_map(
            fn (array $i): InputImageData => new InputImageData(
                type: InputImageType::Base64,
                payload: $i['payload'],
                mimeType: 'image/png',
            ),
            $images,
        );
        $request = makeBytePlusRequest([
            'input_images' => $inputImages,
            'model_settings' => [
                'sequential_image_generation' => 'auto',
                'max_images' => 10,
            ],
        ]);

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('accepts batch when ref+generated equals 15', function (): void {
        $driver = app(Seedream50Lite::class);
        $validPngBase64 = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAADElEQVQI12Ng+M8AAAACAUEBizaJKwAAAABJRU5ErkJggg==';
        $images = array_fill(0, 10, [
            'type' => 'base64',
            'payload' => $validPngBase64,
        ]);
        $inputImages = array_map(
            fn (array $i): InputImageData => new InputImageData(
                type: InputImageType::Base64,
                payload: $i['payload'],
                mimeType: 'image/png',
            ),
            $images,
        );
        $request = makeBytePlusRequest([
            'input_images' => $inputImages,
            'model_settings' => [
                'sequential_image_generation' => 'auto',
                'max_images' => 5,
            ],
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('sequential_image_generation', 'auto');
        expect($payload['sequential_image_generation_options'])->toHaveKey('max_images', 5);
    });
});

describe('BytePlus payload mapping for Seedream 4.5', function (): void {
    beforeEach(function (): void {
        $this->driver = app(Seedream45::class);
    });

    it('accepts explicit supported raster format for Seedream 4.5', function (): void {
        $request = makeBytePlusRequest([
            'model' => 'seedream/seedream-4-5',
            'format' => 'png',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($normalized->format)->toBe('png');
        expect($payload)->not->toHaveKey('output_format');
    });

    it('maps resolution 4k to size 4K', function (): void {
        $request = makeBytePlusRequest([
            'model' => 'seedream/seedream-4-5',
            'resolution' => '4k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '4K');
    });

    it('falls back to highest resolution when requested beyond available', function (): void {
        $request = makeBytePlusRequest([
            'model' => 'seedream/seedream-4-5',
            'resolution' => '3k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '4K');
    });
});

describe('BytePlus payload mapping for Seedream 4.0', function (): void {
    beforeEach(function (): void {
        $this->driver = app(Seedream40::class);
    });

    it('accepts explicit supported raster format for Seedream 4.0', function (): void {
        $request = makeBytePlusRequest([
            'model' => 'seedream/seedream-4-0',
            'format' => 'png',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($normalized->format)->toBe('png');
        expect($payload)->not->toHaveKey('output_format');
    });

    it('maps resolution 1k to size 1K', function (): void {
        $request = makeBytePlusRequest([
            'model' => 'seedream/seedream-4-0',
            'resolution' => '1k',
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '1K');
    });

    it('has optimize_prompt_mode with standard and fast', function (): void {
        $schema = $this->driver->modelSettingsSchema();

        expect($schema)->toHaveKey('optimize_prompt_mode');
        expect($schema['optimize_prompt_mode']['enum'])->toBe(['standard', 'fast']);
    });

    it('accepts optimize_prompt_mode fast', function (): void {
        $request = makeBytePlusRequest([
            'model' => 'seedream/seedream-4-0',
            'model_settings' => ['optimize_prompt_mode' => 'fast'],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('optimize_prompt_options');
        expect($payload['optimize_prompt_options'])->toHaveKey('mode', 'fast');
        expect($payload)->not->toHaveKey('optimize_prompt');
    });
});

describe('BytePlus model_settings schema', function (): void {
    it('Seedream50Lite includes all expected settings', function (): void {
        $driver = app(Seedream50Lite::class);
        $schema = $driver->modelSettingsSchema();

        expect($schema)->toHaveKey('watermark');
        expect($schema)->toHaveKey('sequential_image_generation');
        expect($schema)->toHaveKey('max_images');
        expect($schema)->toHaveKey('optimize_prompt_mode');
        expect($schema['optimize_prompt_mode']['enum'])->toBe(['standard']);
    });

    it('Seedream45 has standard-only optimize_prompt_mode', function (): void {
        $driver = app(Seedream45::class);
        $schema = $driver->modelSettingsSchema();

        expect($schema['optimize_prompt_mode']['enum'])->toBe(['standard']);
    });

    it('Seedream40 has standard and fast optimize_prompt_mode', function (): void {
        $driver = app(Seedream40::class);
        $schema = $driver->modelSettingsSchema();

        expect($schema['optimize_prompt_mode']['enum'])->toBe(['standard', 'fast']);
    });
});

describe('BytePlus normalizeSuccess', function (): void {
    it('extracts b64_json from raw response as jpeg by default', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $jpegBase64 = validJpegBase64();
        $jpegBinary = base64_decode($jpegBase64, true);

        $rawResponse = [
            'data' => [
                ['b64_json' => $jpegBase64],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->binaryPayload)->toBe($jpegBinary);
        expect($response->images[0]->mimeType)->toBe('image/jpeg');
        expect($response->images[0]->format)->toBe('jpeg');
    });

    it('rejects url-only output producing no images', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $rawResponse = [
            'data' => [
                ['url' => 'https://ark.example.com/output/img.png'],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toBeEmpty();
    });

    it('extracts b64_json when both b64_json and url present', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $pngBinary = base64_encode('preferred-binary');

        $rawResponse = [
            'data' => [
                [
                    'b64_json' => $pngBinary,
                    'url' => 'https://ark.example.com/output/img.png',
                ],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->binaryPayload)->toBe('preferred-binary');
        expect($response->images[0]->sourceUrl)->toBeNull();
    });

    it('handles empty data gracefully', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $rawResponse = ['data' => []];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toBeEmpty();
    });

    it('handles missing data key gracefully', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $rawResponse = [];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toBeEmpty();
    });

    it('normalizes 5.0 Lite with png format and mime when explicit png', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', [
            'format' => 'png',
        ]);

        $rawResponse = [
            'data' => [
                ['b64_json' => base64_encode('test')],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->mimeType)->toBe('image/png');
        expect($response->images[0]->format)->toBe('png');
    });

    it('normalizes 5.0 Lite with webp canonical format using jpeg mime', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', [
            'format' => 'webp',
        ]);

        $rawResponse = [
            'data' => [
                ['b64_json' => base64_encode('test')],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->mimeType)->toBe('image/jpeg');
        expect($response->images[0]->format)->toBe('jpeg');
    });

    it('normalizes 5.0 Lite with jpeg format and mime when explicit', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', [
            'format' => 'jpeg',
        ]);

        $rawResponse = [
            'data' => [
                ['b64_json' => base64_encode('test')],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->mimeType)->toBe('image/jpeg');
        expect($response->images[0]->format)->toBe('jpeg');
    });

    it('normalizes 4.5 with jpeg format by default', function (): void {
        $driver = app(Seedream45::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-4-5', []);

        $rawResponse = [
            'data' => [
                ['b64_json' => base64_encode('test')],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->mimeType)->toBe('image/jpeg');
        expect($response->images[0]->format)->toBe('jpeg');
    });

    it('normalizes 4.0 with jpeg format by default', function (): void {
        $driver = app(Seedream40::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-4-0', []);

        $rawResponse = [
            'data' => [
                ['b64_json' => base64_encode('test')],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->mimeType)->toBe('image/jpeg');
        expect($response->images[0]->format)->toBe('jpeg');
    });
});

describe('BytePlus inline b64_json size caps', function (): void {
    it('rejects oversized inline b64_json exceeding per-image limit', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $oversizedBinary = str_repeat('x', 26 * 1024 * 1024);
        $oversizedB64 = base64_encode($oversizedBinary);

        $rawResponse = [
            'data' => [
                ['b64_json' => $oversizedB64],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toBeEmpty();
    });

    it('rejects aggregate overflow with multiple near-limit b64_json images', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $itemSize = 18 * 1024 * 1024;
        $itemBinary = str_repeat('y', $itemSize);
        $itemB64 = base64_encode($itemBinary);

        $rawResponse = [
            'data' => array_fill(0, 6, ['b64_json' => $itemB64]),
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toBeEmpty();
    });

    it('accepts valid inline b64_json within limits', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $validBinary = str_repeat('z', 1024);
        $validB64 = base64_encode($validBinary);

        $rawResponse = [
            'data' => [
                ['b64_json' => $validB64],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->binaryPayload)->toBe($validBinary);
    });

    it('reports byteplus_inline_image_too_large failure code in interpretLifecyclePayload', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $oversizedBinary = str_repeat('x', 26 * 1024 * 1024);
        $oversizedB64 = base64_encode($oversizedBinary);

        $rawResponse = [
            'data' => [
                ['b64_json' => $oversizedB64],
            ],
        ];

        $lifecycle = $driver->interpretLifecyclePayload($rawResponse, $record);

        expect($lifecycle->failure)->not->toBeNull();
        expect($lifecycle->failure->code)->toBe('byteplus_inline_image_too_large');
        expect($lifecycle->failure->message)->toBe('BytePlus inline image exceeds size limits.');
    });
});

describe('BytePlus normalizeFailure', function (): void {
    it('sanitizes failure payload not leaking raw provider error text', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $payload = [
            'message' => 'Content policy violation: prompt contained "forbidden text here"',
        ];

        $failure = $driver->normalizeFailure($payload, $record);

        expect($failure->code)->toBe('byteplus_error');
        expect($failure->message)->toBe('Image generation failed');
        expect($failure->message)->not->toContain('forbidden');
        expect($failure->message)->not->toContain('Content policy');
        expect($failure->meta)->toHaveKey('error_hash');
    });

    it('handles null error fields', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);

        $failure = $driver->normalizeFailure([], $record);

        expect($failure->code)->toBe('byteplus_error');
        expect($failure->message)->toBe('Image generation failed');
    });
});

describe('BytePlus pricing', function (): void {
    it('Seedream 5.0 Lite charges 0.035 per image', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);
        $response = makeBytePlusResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->amountMicros)->toBe(35_000);
        expect($price->toDecimalString())->toBe('0.035000');
    });

    it('Seedream 4.5 charges 0.04 per image', function (): void {
        $driver = app(Seedream45::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-4-5', []);
        $response = makeBytePlusResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(40_000);
        expect($price->toDecimalString())->toBe('0.040000');
    });

    it('Seedream 4.0 charges 0.03 per image', function (): void {
        $driver = app(Seedream40::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-4-0', []);
        $response = makeBytePlusResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(30_000);
        expect($price->toDecimalString())->toBe('0.030000');
    });

    it('multiplies by image count', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);
        $response = makeBytePlusResponse(3);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(105_000);
        expect($price->breakdown['image_count'])->toBe(3);
    });

    it('returns null for zero images', function (): void {
        $driver = app(Seedream50Lite::class);
        $record = makeBytePlusRecordWithPayload('byteplus/seedream/seedream-5-0-lite', []);
        $response = makeBytePlusResponse(0);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->toBeNull();
    });

    it('catalogPricingSchema returns flat rate for Seedream50Lite', function (): void {
        $schema = Seedream50Lite::catalogPricingSchema();

        expect($schema)->toHaveKey('flat');
        expect($schema['flat']['amount_micros'])->toBe(35_000);
        expect($schema['flat']['currency'])->toBe('USD');
        expect($schema['flat']['label'])->toBe('Flat rate');
    });

    it('catalogPricingSchema returns correct rates per model', function (): void {
        expect(Seedream45::catalogPricingSchema()['flat']['amount_micros'])->toBe(40_000);
        expect(Seedream40::catalogPricingSchema()['flat']['amount_micros'])->toBe(30_000);
    });
});

describe('BytePlus model catalog service', function (): void {
    it('lists byteplus seedream models in catalog', function (): void {
        $catalog = app(ModelCatalogService::class)->catalog();

        $bytePlusCanonicals = [
            'seedream/seedream-5-0-lite',
            'seedream/seedream-4-5',
            'seedream/seedream-4-0',
        ];

        $catalogModels = array_column($catalog, 'model');

        foreach ($bytePlusCanonicals as $canonical) {
            expect($catalogModels)->toContain($canonical);
        }
    });

    it('seedream/seedream-5-0-lite has byteplus as provider', function (): void {
        $catalog = app(ModelCatalogService::class)->catalog();

        $entry = collect($catalog)->first(fn (array $entry): bool => $entry['model'] === 'seedream/seedream-5-0-lite');

        expect($entry)->not->toBeNull();
        expect($entry['providers'])->toContain('byteplus');
    });

    it('seedream models include flat price class', function (): void {
        $catalog = app(ModelCatalogService::class)->catalog();

        $entry = collect($catalog)->first(fn (array $entry): bool => $entry['model'] === 'seedream/seedream-5-0-lite');

        $flatClass = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => $pc['key'] === 'flat');

        expect($flatClass)->not->toBeNull();
        expect($flatClass['label'])->toBe('Flat rate');
        expect($flatClass['average_price']['currency'])->toBe('USD');
    });

    it('seedream models include model_settings', function (): void {
        $catalog = app(ModelCatalogService::class)->catalog();

        $entry = collect($catalog)->first(fn (array $entry): bool => $entry['model'] === 'seedream/seedream-5-0-lite');

        expect($entry['model_settings'])->toBeArray()->not->toBeEmpty();

        $settings = collect($entry['model_settings'])->keyBy('key');

        expect($settings->has('watermark'))->toBeTrue();
        expect($settings->has('sequential_image_generation'))->toBeTrue();
        expect($settings->has('max_images'))->toBeTrue();
        expect($settings->has('optimize_prompt_mode'))->toBeTrue();
    });

    it('seedream/seedream-4-0 includes optimize_prompt_mode with standard and fast in catalog', function (): void {
        $catalog = app(ModelCatalogService::class)->catalog();

        $entry = collect($catalog)->first(fn (array $entry): bool => $entry['model'] === 'seedream/seedream-4-0');

        $settings = collect($entry['model_settings'])->keyBy('key');
        $optimizePrompt = $settings->get('optimize_prompt_mode');

        expect($optimizePrompt)->not->toBeNull();
        expect($optimizePrompt['enum'])->toBe(['fast', 'standard']);
    });
});

describe('BytePlus canonical index', function (): void {
    it('lists byteplus in canonical index for seedream/seedream-5-0-lite', function (): void {
        $registry = app(ProviderRegistry::class);
        $candidates = $registry->getCandidates('seedream/seedream-5-0-lite');

        expect($candidates)->toContain('byteplus/seedream/seedream-5-0-lite');
    });

    it('lists byteplus in canonical index for seedream/seedream-4-5', function (): void {
        $registry = app(ProviderRegistry::class);
        $candidates = $registry->getCandidates('seedream/seedream-4-5');

        expect($candidates)->toContain('byteplus/seedream/seedream-4-5');
    });

    it('lists byteplus in canonical index for seedream/seedream-4-0', function (): void {
        $registry = app(ProviderRegistry::class);
        $candidates = $registry->getCandidates('seedream/seedream-4-0');

        expect($candidates)->toContain('byteplus/seedream/seedream-4-0');
    });
});
