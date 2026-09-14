<?php

declare(strict_types=1);

use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Data\Requests\ImageDimensionsData;
use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Responses\GeneratedImageData;
use App\Services\AI\Data\Responses\ImageGenerationResponseData;
use App\Services\AI\Enums\GenerationStatus;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Helpers\BinaryImageConverter;
use App\Services\AI\Helpers\ProviderEventRecorder;
use App\Services\AI\ModelCatalogService;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Providers\Recraft\Images\RecraftV2;
use App\Services\AI\Providers\Recraft\Images\RecraftV2Vector;
use App\Services\AI\Providers\Recraft\Images\RecraftV3;
use App\Services\AI\Providers\Recraft\Images\RecraftV3Vector;
use App\Services\AI\Providers\Recraft\Images\RecraftV4;
use App\Services\AI\Providers\Recraft\Images\RecraftV41;
use App\Services\AI\Providers\Recraft\Images\RecraftV41Pro;
use App\Services\AI\Providers\Recraft\Images\RecraftV41ProVector;
use App\Services\AI\Providers\Recraft\Images\RecraftV41Utility;
use App\Services\AI\Providers\Recraft\Images\RecraftV41UtilityPro;
use App\Services\AI\Providers\Recraft\Images\RecraftV41UtilityProVector;
use App\Services\AI\Providers\Recraft\Images\RecraftV41UtilityVector;
use App\Services\AI\Providers\Recraft\Images\RecraftV41Vector;
use App\Services\AI\Providers\Recraft\Images\RecraftV4Pro;
use App\Services\AI\Providers\Recraft\Images\RecraftV4ProVector;
use App\Services\AI\Providers\Recraft\Images\RecraftV4Vector;
use App\Services\AI\Providers\Recraft\RecraftProviderDriver;
use Illuminate\Http\Client\Factory;
use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Http;

function makeRecraftRequest(array $overrides = []): ImageGenerationRequestData
{
    return new ImageGenerationRequestData(
        model: $overrides['model'] ?? 'recraft-ai/recraft-v4.1',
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

function makeRecraftRecordWithPayload(string $model, array $effectivePayload, int $imageCount = 1): ImageGenerationRequestRecord
{
    $record = new ImageGenerationRequestRecord;
    $record->model = $model;
    $record->webhook_url = 'https://example.com/webhook';
    $record->callback_token = 'test-token';
    $record->effective_payload = $effectivePayload;
    $record->save();

    return $record;
}

function makeRecraftResponse(int $imageCount, bool $isVector = false): ImageGenerationResponseData
{
    $images = [];
    for ($i = 0; $i < $imageCount; $i++) {
        $images[] = new GeneratedImageData(
            providerAssetId: null,
            mimeType: $isVector ? 'image/svg+xml' : 'image/png',
            binaryPayload: $isVector ? '<svg></svg>' : null,
            sourceUrl: $isVector ? null : 'https://img.recraft.ai/generated/img.png',
            format: $isVector ? 'svg' : 'png',
        );
    }

    return new ImageGenerationResponseData(
        model: 'test/model',
        provider: 'recraft',
        prompt: 'test',
        images: $images,
    );
}

describe('RecraftProviderDriver registration', function (): void {
    it('registers recraft provider with correct key', function (): void {
        $registry = app(ProviderRegistry::class);
        $registry->boot();

        $provider = $registry->provider('recraft');

        expect($provider)->toBeInstanceOf(RecraftProviderDriver::class);
        expect($provider->key())->toBe('recraft');
    });

    it('registers all 16 model drivers', function (): void {
        $registry = app(ProviderRegistry::class);
        $registry->boot();

        $map = $registry->getModelMap();

        $expectedModels = [
            'recraft/recraft-ai/recraft-v4.1',
            'recraft/recraft-ai/recraft-v4.1-vector',
            'recraft/recraft-ai/recraft-v4.1-pro',
            'recraft/recraft-ai/recraft-v4.1-pro-vector',
            'recraft/recraft-ai/recraft-v4.1-utility',
            'recraft/recraft-ai/recraft-v4.1-utility-vector',
            'recraft/recraft-ai/recraft-v4.1-utility-pro',
            'recraft/recraft-ai/recraft-v4.1-utility-pro-vector',
            'recraft/recraft-ai/recraft-v4',
            'recraft/recraft-ai/recraft-v4-vector',
            'recraft/recraft-ai/recraft-v4-pro',
            'recraft/recraft-ai/recraft-v4-pro-vector',
            'recraft/recraft-ai/recraft-v3',
            'recraft/recraft-ai/recraft-v3-vector',
            'recraft/recraft-ai/recraft-v2',
            'recraft/recraft-ai/recraft-v2-vector',
        ];

        foreach ($expectedModels as $code) {
            expect($map)->toHaveKey($code);
            expect($map[$code]['provider'])->toBe('recraft');
        }
    });

    it('submits synchronously', function (): void {
        $provider = new RecraftProviderDriver(app(Factory::class));

        expect($provider->submitsSynchronously())->toBeTrue();
    });

    it('authorizes img.recraft.ai for downloads', function (): void {
        $provider = new RecraftProviderDriver(app(Factory::class));

        expect($provider->authorizedDownloadHosts())->toContain('img.recraft.ai');
    });

    it('persists raw provider error body in provider event DB row on Recraft submit failure', function (): void {
        Config::set('services.recraft.api_key', 'test-recraft-key');
        Config::set('services.recraft.base_url', 'https://external.api.recraft.ai');

        Http::fake([
            'external.api.recraft.ai/*' => Http::response([
                'code' => 'invalid_request_parameter',
                'message' => 'Recraft doesn\'t support this size',
            ], 400),
        ]);

        $record = new ImageGenerationRequestRecord;
        $record->model = 'recraft-ai/recraft-v4.1-pro-vector';
        $record->webhook_url = 'https://example.com/webhook';
        $record->provider = 'recraft';
        $record->provider_driver = RecraftProviderDriver::class;
        $record->model_driver = RecraftV41ProVector::class;
        $record->allowed_providers = ['recraft'];
        $record->callback_token = 'test-cb';
        $record->status = GenerationStatus::Accepted;
        $record->request_payload = ['prompt' => 'test', 'webhook_url' => 'https://example.com/webhook'];
        $record->effective_payload = ['prompt' => 'test', 'aspect_ratio' => '1:1'];
        $record->save();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = (string) $record->getKey();
        $attempt->attempt_number = 1;
        $attempt->provider = 'recraft';
        $attempt->status = GenerationStatus::Accepted;
        $attempt->save();

        $provider = new RecraftProviderDriver(app(Factory::class));
        $modelDriver = app(RecraftV41ProVector::class);

        $eventRecorder = app(ProviderEventRecorder::class);

        try {
            $provider->submit($record, $modelDriver, ['model' => 'recraftv4_1_pro_vector', 'prompt' => 'test', 'size' => '1024x1024']);
        } catch (ProviderResponseException $e) {
            $eventRecorder->recordSubmitError(
                requestId: (string) $record->getKey(),
                attemptId: (string) $attempt->getKey(),
                provider: 'recraft',
                providerRequestId: null,
                providerJobId: null,
                httpStatus: $e->statusCode,
                payload: $e->meta,
            );
        }

        $event = ImageGenerationProviderEvent::query()
            ->where('request_id', (string) $record->getKey())
            ->where('event_kind', 'submit-error')
            ->first();

        expect($event)->not->toBeNull();
        expect($event->payload)->toBeArray();
        expect($event->payload)->toHaveKey('raw_response');
        expect($event->payload['raw_response'])->toHaveKey('code', 'invalid_request_parameter');
        expect($event->payload['raw_response'])->toHaveKey('message', 'Recraft doesn\'t support this size');
        expect($event->payload)->toHaveKey('_http_status', 400);
    });
});

describe('Recraft canonical index', function (): void {
    it('lists recraft in canonical index for recraft-ai/recraft-v4-pro alongside replicate', function (): void {
        $registry = app(ProviderRegistry::class);
        $candidates = $registry->getCandidates('recraft-ai/recraft-v4-pro');

        expect($candidates)->toContain('replicate/recraft-ai/recraft-v4-pro');
        expect($candidates)->toContain('recraft/recraft-ai/recraft-v4-pro');
        expect($candidates)->toHaveCount(2);
    });

    it('lists recraft in canonical index for recraft-ai/recraft-v4.1', function (): void {
        $registry = app(ProviderRegistry::class);
        $candidates = $registry->getCandidates('recraft-ai/recraft-v4.1');

        expect($candidates)->toContain('recraft/recraft-ai/recraft-v4.1');
    });

    it('lists recraft in canonical index for recraft-ai/recraft-v2', function (): void {
        $registry = app(ProviderRegistry::class);
        $candidates = $registry->getCandidates('recraft-ai/recraft-v2');

        expect($candidates)->toContain('recraft/recraft-ai/recraft-v2');
    });
});

describe('Recraft model driver identity', function (): void {
    it('RecraftV41 has correct identity', function (): void {
        expect(RecraftV41::model())->toBe('recraft/recraft-ai/recraft-v4.1');
        expect(RecraftV41::canonicalModel())->toBe('recraft-ai/recraft-v4.1');
        expect(RecraftV41::provider())->toBe('recraft');
        expect(RecraftV41::upstreamModel())->toBe('recraftv4_1');
    });

    it('RecraftV41ProVector has correct identity', function (): void {
        expect(RecraftV41ProVector::model())->toBe('recraft/recraft-ai/recraft-v4.1-pro-vector');
        expect(RecraftV41ProVector::canonicalModel())->toBe('recraft-ai/recraft-v4.1-pro-vector');
        expect(RecraftV41ProVector::provider())->toBe('recraft');
        expect(RecraftV41ProVector::upstreamModel())->toBe('recraftv4_1_pro_vector');
    });

    it('all models return recraft as provider', function (string $driverClass): void {
        expect($driverClass::provider())->toBe('recraft');
    })->with([
        RecraftV41::class,
        RecraftV41Vector::class,
        RecraftV41Pro::class,
        RecraftV41ProVector::class,
        RecraftV41Utility::class,
        RecraftV41UtilityVector::class,
        RecraftV41UtilityPro::class,
        RecraftV41UtilityProVector::class,
        RecraftV4::class,
        RecraftV4Vector::class,
        RecraftV4Pro::class,
        RecraftV4ProVector::class,
        RecraftV3::class,
        RecraftV3Vector::class,
        RecraftV2::class,
        RecraftV2Vector::class,
    ]);
});

describe('Recraft raster model payload mapping', function (): void {
    beforeEach(function (): void {
        $this->driver = app(RecraftV41::class);
    });

    it('maps prompt into payload', function (): void {
        $request = makeRecraftRequest();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('prompt', 'Test prompt');
    });

    it('maps aspect_ratio 1:1 to size 1024x1024', function (): void {
        $request = makeRecraftRequest(['aspect_ratio' => '1:1']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '1024x1024');
    });

    it('maps aspect_ratio 3:2 to size 1536x1024', function (): void {
        $request = makeRecraftRequest(['aspect_ratio' => '3:2']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '1536x1024');
    });

    it('maps aspect_ratio 16:9 to size 1820x1024', function (): void {
        $request = makeRecraftRequest(['aspect_ratio' => '16:9']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '1820x1024');
    });

    it('maps dimensions to size WxH string', function (): void {
        $request = makeRecraftRequest(['dimensions' => new ImageDimensionsData(800, 600)]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '800x600');
    });

    it('includes model field in payload', function (): void {
        $request = makeRecraftRequest();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('model', 'recraftv4_1');
    });

    it('includes default model settings', function (): void {
        $request = makeRecraftRequest();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('n', 1);
        expect($payload)->not->toHaveKey('number_of_images');
        expect($payload)->not->toHaveKey('controls');
        expect($payload)->not->toHaveKey('creativity');
        expect($payload)->not->toHaveKey('block_nsfw');
        expect($payload)->not->toHaveKey('random_seed');
        expect($payload)->not->toHaveKey('upscale');
    });

    it('passes through explicit valid model settings', function (): void {
        $request = makeRecraftRequest([
            'model_settings' => [
                'number_of_images' => 3,
                'controls' => ['colors' => ['#FF0000'], 'style' => 'detailed'],
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('n', 3);
        expect($payload)->not->toHaveKey('number_of_images');
        expect($payload)->toHaveKey('controls');
        expect($payload['controls'])->toBe(['colors' => ['#FF0000'], 'style' => 'detailed']);
    });

    it('rejects controls when passed as empty list', function (): void {
        $request = makeRecraftRequest([
            'model_settings' => [
                'controls' => [],
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('rejects controls when passed as indexed list', function (): void {
        $request = makeRecraftRequest([
            'model_settings' => [
                'controls' => ['some', 'list', 'values'],
            ],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on input_images', function (): void {
        $request = makeRecraftRequest([
            'input_images' => [],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('adapts resolution to dimensions', function (): void {
        $request = makeRecraftRequest(['resolution' => '2k']);

        $normalized = $this->driver->normalizeRequest($request);

        expect($normalized->dimensions)->not->toBeNull();
        expect($normalized->dimensions->width)->toBe(2048);
        expect($normalized->dimensions->height)->toBe(2048);
    });

    it('throws on quality', function (): void {
        $request = makeRecraftRequest(['quality' => 80]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on unknown model_settings key', function (): void {
        $request = makeRecraftRequest([
            'model_settings' => ['unknown_key' => 'value'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws when creativity is used as a model_setting', function (): void {
        $request = makeRecraftRequest([
            'model_settings' => ['creativity' => 'eccentric'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on number_of_images out of range', function (): void {
        $request = makeRecraftRequest([
            'model_settings' => ['number_of_images' => 7],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });
});

describe('Recraft V4 raster model payload mapping', function (): void {
    beforeEach(function (): void {
        $this->driver = app(RecraftV4::class);
    });

    it('produces minimal payload without invalid default fields', function (): void {
        $request = makeRecraftRequest(['model' => 'recraft-ai/recraft-v4']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKeys(['model', 'prompt', 'size', 'n']);
        expect($payload['model'])->toBe('recraftv4');
        expect($payload['n'])->toBe(1);
        expect($payload)->not->toHaveKey('number_of_images');
        expect($payload)->not->toHaveKey('controls');
        expect($payload)->not->toHaveKey('creativity');
        expect($payload)->not->toHaveKey('block_nsfw');
        expect($payload)->not->toHaveKey('random_seed');
        expect($payload)->not->toHaveKey('upscale');
        expect($payload)->not->toHaveKey('style');
        expect($payload)->not->toHaveKey('style_id');
        expect($payload)->not->toHaveKey('text_layout');
    });

    it('passes through valid associative controls for V4', function (): void {
        $request = makeRecraftRequest([
            'model' => 'recraft-ai/recraft-v4',
            'model_settings' => [
                'controls' => ['colors' => ['#FF0000'], 'style' => 'detailed'],
                'number_of_images' => 2,
            ],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('controls');
        expect($payload['controls'])->toBe(['colors' => ['#FF0000'], 'style' => 'detailed']);
        expect($payload)->toHaveKey('n', 2);
    });

    it('RecraftV4 throws when format is svg', function (): void {
        $request = makeRecraftRequest(['model' => 'recraft-ai/recraft-v4', 'format' => 'svg']);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('RecraftV4 supportsSvgFormat returns false', function (): void {
        expect($this->driver->supportsSvgFormat())->toBeFalse();
    });
});

describe('Recraft Pro family size mapping', function (): void {
    it('RecraftV41ProVector maps 1:1 aspect to 2048x2048', function (): void {
        $driver = app(RecraftV41ProVector::class);
        $request = makeRecraftRequest(['model' => 'recraft-ai/recraft-v4.1-pro-vector', 'aspect_ratio' => '1:1']);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '2048x2048');
    });

    it('RecraftV41Pro maps 16:9 aspect to 2688x1536', function (): void {
        $driver = app(RecraftV41Pro::class);
        $request = makeRecraftRequest(['model' => 'recraft-ai/recraft-v4.1-pro', 'aspect_ratio' => '16:9']);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '2688x1536');
    });
});

describe('Recraft vector model payload mapping', function (): void {
    beforeEach(function (): void {
        $this->driver = app(RecraftV41Vector::class);
    });

    it('includes size for vector aspect_ratio payload', function (): void {
        $request = makeRecraftRequest(['aspect_ratio' => '1:1']);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '1024x1024');
    });

    it('includes model field in vector payload', function (): void {
        $request = makeRecraftRequest();
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('model', 'recraftv4_1_vector');
    });

    it('handles dimensions gracefully for vector model', function (): void {
        $request = makeRecraftRequest(['dimensions' => new ImageDimensionsData(1024, 1024)]);

        $normalized = $this->driver->normalizeRequest($request);

        expect($normalized->aspectRatio)->toBe('1:1');
    });

    it('throws on non-svg format for vector model', function (): void {
        $request = makeRecraftRequest(['format' => 'png']);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('accepts svg format for vector model', function (): void {
        $request = makeRecraftRequest(['format' => 'svg']);
        $normalized = $this->driver->normalizeRequest($request);

        expect($normalized->format)->toBe('svg');
        $array = $normalized->toArray();
        expect($array)->toHaveKey('format', 'svg');
    });

    it('accepts format for raster models', function (): void {
        $rasterDriver = app(RecraftV41::class);
        $request = makeRecraftRequest(['format' => 'webp']);
        $normalized = $rasterDriver->normalizeRequest($request);

        expect($normalized->format)->toBe('webp');
    });

    it('preserves format in normalized request for raster', function (): void {
        $rasterDriver = app(RecraftV41::class);
        $request = makeRecraftRequest(['format' => 'jpeg']);
        $normalized = $rasterDriver->normalizeRequest($request);

        expect($normalized->format)->toBe('jpeg');
        $array = $normalized->toArray();
        expect($array)->toHaveKey('format', 'jpeg');
    });

    it('throws when raster model receives svg format', function (): void {
        $rasterDriver = app(RecraftV41::class);
        $request = makeRecraftRequest(['format' => 'svg']);

        expect(fn () => $rasterDriver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('supportsSvgFormat returns true for vector models', function (): void {
        expect($this->driver->supportsSvgFormat())->toBeTrue();
    });

    it('supportsSvgFormat returns false for raster models', function (): void {
        $rasterDriver = app(RecraftV41::class);

        expect($rasterDriver->supportsSvgFormat())->toBeFalse();
    });

    it('does not include upscale in vector model settings', function (): void {
        $schema = $this->driver->modelSettingsSchema();

        expect($schema)->not->toHaveKey('upscale');
    });

    it('does not include upscale in raster model settings', function (): void {
        $rasterDriver = app(RecraftV41::class);
        $schema = $rasterDriver->modelSettingsSchema();

        expect($schema)->not->toHaveKey('upscale');
    });
});

describe('Recraft normalizeSuccess', function (): void {
    it('extracts raster image URLs from raw response', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

        $rawResponse = [
            'data' => [
                ['url' => 'https://img.recraft.ai/generated/img1.png'],
                ['url' => 'https://img.recraft.ai/generated/img2.png'],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(2);
        expect($response->images[0]->sourceUrl)->toBe('https://img.recraft.ai/generated/img1.png');
        expect($response->images[0]->binaryPayload)->toBeNull();
        expect($response->images[0]->mimeType)->toBe('image/png');
    });

    it('extracts vector SVG from b64_json in raw response', function (): void {
        $driver = app(RecraftV41Vector::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1-vector', []);

        $svgContent = '<svg xmlns="http://www.w3.org/2000/svg"><rect width="100" height="100"/></svg>';

        $rawResponse = [
            'data' => [
                [
                    'b64_json' => base64_encode($svgContent),
                    'url' => 'https://img.recraft.ai/generated/image.svg',
                ],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->binaryPayload)->toBe($svgContent);
        expect($response->images[0]->mimeType)->toBe('image/svg+xml');
        expect($response->images[0]->format)->toBe('svg');
    });

    it('extracts vector URL with SVG mime type from raw response', function (): void {
        $driver = app(RecraftV41Vector::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1-vector', []);

        $rawResponse = [
            'data' => [
                ['url' => 'https://img.recraft.ai/generated/preview.svg'],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->sourceUrl)->toBe('https://img.recraft.ai/generated/preview.svg');
        expect($response->images[0]->binaryPayload)->toBeNull();
        expect($response->images[0]->mimeType)->toBe('image/svg+xml');
        expect($response->images[0]->format)->toBe('svg');
    });

    it('extracts raster b64_json from raw response', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

        $pngBinary = base64_encode('fake-png-data');

        $rawResponse = [
            'data' => [
                ['b64_json' => $pngBinary],
            ],
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->binaryPayload)->toBe('fake-png-data');
        expect($response->images[0]->mimeType)->toBe('image/png');
        expect($response->images[0]->format)->toBe('png');
    });

    it('handles empty data gracefully', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

        $rawResponse = ['data' => []];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toBeEmpty();
    });

    it('handles missing data key gracefully', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

        $rawResponse = [];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toBeEmpty();
    });
});

describe('Recraft normalizeFailure', function (): void {
    it('sanitizes failure payload not leaking raw provider error text', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

        $payload = [
            'message' => 'Content policy violation: prompt contained "forbidden text here"',
        ];

        $failure = $driver->normalizeFailure($payload, $record);

        expect($failure->code)->toBe('recraft_error');
        expect($failure->message)->toBe('Image generation failed');
        expect($failure->message)->not->toContain('forbidden');
        expect($failure->message)->not->toContain('Content policy');
        expect($failure->meta)->toHaveKey('error_hash');
    });

    it('handles null error fields', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

        $failure = $driver->normalizeFailure([], $record);

        expect($failure->code)->toBe('recraft_error');
        expect($failure->message)->toBe('Image generation failed');
    });
});

describe('Recraft model catalog service', function (): void {
    it('lists recraft models in catalog', function (): void {
        $catalog = app(ModelCatalogService::class)->catalog();

        $recraftCanonicals = [
            'recraft-ai/recraft-v4.1',
            'recraft-ai/recraft-v4.1-vector',
            'recraft-ai/recraft-v4.1-pro',
            'recraft-ai/recraft-v4.1-pro-vector',
            'recraft-ai/recraft-v4.1-utility',
            'recraft-ai/recraft-v4.1-utility-vector',
            'recraft-ai/recraft-v4.1-utility-pro',
            'recraft-ai/recraft-v4.1-utility-pro-vector',
            'recraft-ai/recraft-v4',
            'recraft-ai/recraft-v4-vector',
            'recraft-ai/recraft-v4-pro',
            'recraft-ai/recraft-v4-pro-vector',
            'recraft-ai/recraft-v3',
            'recraft-ai/recraft-v3-vector',
            'recraft-ai/recraft-v2',
            'recraft-ai/recraft-v2-vector',
        ];

        $catalogModels = array_column($catalog, 'model');

        foreach ($recraftCanonicals as $canonical) {
            expect($catalogModels)->toContain($canonical);
        }
    });

    it('coexists recraft-ai/recraft-v4-pro with both recraft and replicate providers', function (): void {
        $catalog = app(ModelCatalogService::class)->catalog();

        $entry = collect($catalog)->first(fn (array $entry): bool => $entry['model'] === 'recraft-ai/recraft-v4-pro');

        expect($entry)->not->toBeNull();
        expect($entry['providers'])->toContain('recraft');
        expect($entry['providers'])->toContain('replicate');
    });
});

describe('Recraft pricing', function (): void {
    it('RecraftV41 raster standard charges 0.04 per image', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);
        $response = makeRecraftResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->not->toBeNull();
        expect($price->amountMicros)->toBe(40_000);
        expect($price->toDecimalString())->toBe('0.040000');
    });

    it('RecraftV41Pro raster pro charges 0.25 per image', function (): void {
        $driver = app(RecraftV41Pro::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1-pro', []);
        $response = makeRecraftResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(250_000);
    });

    it('RecraftV41Vector vector standard charges 0.08 per image', function (): void {
        $driver = app(RecraftV41Vector::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1-vector', []);
        $response = makeRecraftResponse(1, isVector: true);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(80_000);
    });

    it('RecraftV41ProVector vector pro charges 0.30 per image', function (): void {
        $driver = app(RecraftV41ProVector::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1-pro-vector', []);
        $response = makeRecraftResponse(1, isVector: true);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(300_000);
    });

    it('RecraftV2 raster v2 charges 0.022 per image', function (): void {
        $driver = app(RecraftV2::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v2', []);
        $response = makeRecraftResponse(1);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(22_000);
    });

    it('RecraftV2Vector vector v2 charges 0.044 per image', function (): void {
        $driver = app(RecraftV2Vector::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v2-vector', []);
        $response = makeRecraftResponse(1, isVector: true);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(44_000);
    });

    it('multiplies by image count', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);
        $response = makeRecraftResponse(3);

        $price = $driver->calculatePrice($record, $response);

        expect($price->amountMicros)->toBe(120_000);
        expect($price->breakdown['image_count'])->toBe(3);
    });

    it('returns null for zero images', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);
        $response = makeRecraftResponse(0);

        $price = $driver->calculatePrice($record, $response);

        expect($price)->toBeNull();
    });

    it('catalogPricingSchema returns flat rate for RecraftV4', function (): void {
        $schema = RecraftV4::catalogPricingSchema();

        expect($schema)->toHaveKey('flat');
        expect($schema['flat']['amount_micros'])->toBe(40_000);
        expect($schema['flat']['currency'])->toBe('USD');
    });

    it('catalogPricingSchema returns correct rate for RecraftV4Pro', function (): void {
        $schema = RecraftV4Pro::catalogPricingSchema();

        expect($schema['flat']['amount_micros'])->toBe(250_000);
    });
});

describe('Recraft V2/V3 style support', function (): void {
    it('V2 includes style in model settings schema', function (): void {
        $driver = app(RecraftV2::class);
        $schema = $driver->modelSettingsSchema();

        expect($schema)->toHaveKey('style');
        expect($schema)->toHaveKey('style_id');
        expect($schema)->toHaveKey('negative_prompt');
    });

    it('V3 includes style in model settings schema', function (): void {
        $driver = app(RecraftV3::class);
        $schema = $driver->modelSettingsSchema();

        expect($schema)->toHaveKey('style');
        expect($schema)->toHaveKey('style_id');
        expect($schema)->toHaveKey('negative_prompt');
    });

    it('V3 includes text_layout in model settings schema', function (): void {
        $driver = app(RecraftV3::class);
        $schema = $driver->modelSettingsSchema();

        expect($schema)->toHaveKey('text_layout');
        expect($schema['text_layout']['type'])->toBe('array');
        expect($schema['text_layout']['default'])->toBeNull();
    });

    it('V3Vector includes text_layout in model settings schema', function (): void {
        $driver = app(RecraftV3Vector::class);
        $schema = $driver->modelSettingsSchema();

        expect($schema)->toHaveKey('text_layout');
        expect($schema['text_layout']['type'])->toBe('array');
    });

    it('V4.1 does not include style or text_layout in model settings schema', function (): void {
        $driver = app(RecraftV41::class);
        $schema = $driver->modelSettingsSchema();

        expect($schema)->not->toHaveKey('style');
        expect($schema)->not->toHaveKey('text_layout');
    });

    it('throws when style and style_id are both set', function (): void {
        $driver = app(RecraftV2::class);
        $request = makeRecraftRequest([
            'model_settings' => [
                'style' => 'realistic_image',
                'style_id' => 'some-style-id',
            ],
        ]);

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });
});

describe('BinaryImageConverter SVG support', function (): void {
    it('detects SVG mime type', function (): void {
        $converter = app(BinaryImageConverter::class);
        $svg = '<svg xmlns="http://www.w3.org/2000/svg"></svg>';

        $format = $converter->detectFormat($svg);

        expect($format)->toBe('svg');
    });

    it('mimeTypeForFormat returns image/svg+xml for svg', function (): void {
        $converter = app(BinaryImageConverter::class);

        expect($converter->mimeTypeForFormat('svg'))->toBe('image/svg+xml');
    });

    it('formatFromMimeType returns svg for image/svg+xml', function (): void {
        $converter = app(BinaryImageConverter::class);

        expect($converter->formatFromMimeType('image/svg+xml'))->toBe('svg');
    });

    it('toFormat passes SVG through unchanged', function (): void {
        $converter = app(BinaryImageConverter::class);
        $svg = '<svg xmlns="http://www.w3.org/2000/svg"></svg>';

        $result = $converter->toFormat($svg, 'png', 'svg');

        expect($result)->toBe($svg);
    });
});

describe('Recraft inline b64_json size caps', function (): void {
    it('rejects oversized inline b64_json exceeding per-image limit', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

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

    it('rejects oversized inline vector b64_json exceeding per-image limit', function (): void {
        $driver = app(RecraftV41Vector::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1-vector', []);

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

    it('rejects aggregate overflow with six near-limit b64_json images', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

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
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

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

    it('accepts multiple inline images within aggregate limit', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

        $itemBinary = str_repeat('a', 1024);
        $itemB64 = base64_encode($itemBinary);

        $rawResponse = [
            'data' => array_fill(0, 4, ['b64_json' => $itemB64]),
        ];

        $response = $driver->normalizeSuccess($rawResponse, $record);

        expect($response->images)->toHaveCount(4);
    });

    it('reports recraft_inline_image_too_large failure code in interpretLifecyclePayload', function (): void {
        $driver = app(RecraftV41::class);
        $record = makeRecraftRecordWithPayload('recraft/recraft-ai/recraft-v4.1', []);

        $oversizedBinary = str_repeat('x', 26 * 1024 * 1024);
        $oversizedB64 = base64_encode($oversizedBinary);

        $rawResponse = [
            'data' => [
                ['b64_json' => $oversizedB64],
            ],
        ];

        $lifecycle = $driver->interpretLifecyclePayload($rawResponse, $record);

        expect($lifecycle->failure)->not->toBeNull();
        expect($lifecycle->failure->code)->toBe('recraft_inline_image_too_large');
        expect($lifecycle->failure->message)->toBe('Recraft inline image exceeds size limits.');
    });
});

describe('Recraft model_settings reserved keys rejection', function (): void {
    it('rejects input_image as model_setting key', function (): void {
        $driver = app(RecraftV41::class);

        $request = new ImageGenerationRequestData(
            model: 'recraft/recraft-ai/recraft-v4.1',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: ['input_image' => 'https://example.com/img.png'],
        );

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, "Canonical field 'input_image' cannot be used as a model_setting.");
    });

    it('rejects mask_image as model_setting key', function (): void {
        $driver = app(RecraftV41::class);

        $request = new ImageGenerationRequestData(
            model: 'recraft/recraft-ai/recraft-v4.1',
            prompt: 'Test',
            webhookUrl: 'https://example.com/webhook',
            modelSettings: ['mask_image' => 'https://example.com/mask.png'],
        );

        expect(fn () => $driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, "Canonical field 'mask_image' cannot be used as a model_setting.");
    });
});
