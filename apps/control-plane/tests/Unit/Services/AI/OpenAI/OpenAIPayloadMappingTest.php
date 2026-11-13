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
use App\Services\AI\Exceptions\ProviderConfigurationException;
use App\Services\AI\Exceptions\ProviderResponseException;
use App\Services\AI\Exceptions\ProviderTransportException;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Providers\OpenAI\Images\GptImage15;
use App\Services\AI\Providers\OpenAI\Images\GptImage2;
use App\Services\AI\Providers\OpenAI\OpenAIProviderDriver;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Factory;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Config;
use Illuminate\Support\Facades\Http;

function makeOpenAIRequestData(array $overrides = []): ImageGenerationRequestData
{
    return new ImageGenerationRequestData(
        model: $overrides['model'] ?? 'openai/gpt-image-2',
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

describe('OpenAI gpt-image-2 payload mapping', function (): void {
    it('maps prompt and default values into payload', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('model', 'gpt-image-2');
        expect($payload)->toHaveKey('prompt', 'Test prompt');
        expect($payload)->not->toHaveKey('response_format');
        expect($payload)->toHaveKey('output_format', 'png');
        expect($payload)->not->toHaveKey('output_compression');
        expect($payload)->toHaveKey('quality', 'auto');
        expect($payload)->toHaveKey('n', 1);
        expect($payload)->not->toHaveKey('aspect_ratio');
        expect($payload)->not->toHaveKey('input_fidelity');
    });

    it('maps format png to output_format png without jpeg->jpg conversion', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'format' => 'png',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'png');
        expect($payload['output_format'])->not->toBe('jpg');
        expect($normalized->format)->toBe('png');
        expect($payload)->not->toHaveKey('output_compression');
    });

    it('maps canonical jpeg to output_format jpeg not jpg', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'format' => 'jpeg',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpeg');
        expect($payload['output_format'])->not->toBe('jpg');
        expect($normalized->format)->toBe('jpeg');
    });

    it('maps format webp to output_format webp', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'format' => 'webp',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'webp');
        expect($normalized->format)->toBe('webp');
        expect($payload)->toHaveKey('output_compression', 80);
    });

    it('maps canonical jpeg format keeps output_compression', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'format' => 'jpeg',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_format', 'jpeg');
        expect($payload)->toHaveKey('output_compression', 80);
    });

    it('maps canonical quality numeric to output_compression', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'quality' => 50,
            'format' => 'webp',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('output_compression', 50);
        expect($normalized->quality)->toBe(50);
    });

    it('maps quality_mode to OpenAI quality field', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['quality_mode' => 'high'],
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'high');
    });

    it('maps model settings into payload', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => [
                'quality_mode' => 'high',
                'moderation' => 'auto',
                'number_of_images' => 3,
            ],
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'high');
        expect($payload)->toHaveKey('moderation', 'auto');
        expect($payload)->toHaveKey('n', 3);
    });

    it('defaults quality_mode to auto', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'auto');
    });

    it('passes valid aspect_ratio 1:1 mapped to size', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'aspect_ratio' => '1:1',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '1024x1024');
        expect($payload)->not->toHaveKey('aspect_ratio');
    });

    it('passes valid aspect_ratio 3:2 mapped to size', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'aspect_ratio' => '3:2',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('size', '1536x1024');
        expect($payload)->not->toHaveKey('aspect_ratio');
    });

    it('omits unsupported aspect_ratio 16:9', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'aspect_ratio' => '16:9',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->not->toHaveKey('size');
        expect($payload)->not->toHaveKey('aspect_ratio');
    });

    it('omits size for as_input_image', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'aspect_ratio' => 'as_input_image',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->not->toHaveKey('size');
        expect($payload)->not->toHaveKey('aspect_ratio');
    });
});

describe('OpenAI gpt-image-2 model settings validation', function (): void {
    beforeEach(function (): void {
        $this->driver = app(GptImage2::class);
    });

    it('does not send input_fidelity for gpt-image-2', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['input_fidelity' => 'high'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class, 'Unknown model_setting');
    });

    it('rejects background=transparent for gpt-image-2', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['background' => 'transparent'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('accepts background=opaque for gpt-image-2', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['background' => 'opaque'],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('background', 'opaque');
    });

    it('maps resolution 2k to quality_mode medium for gpt-image-2', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'resolution' => '2k',
        ]);

        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'medium');
        expect($normalized->modelSettings)->toHaveKey('quality_mode', 'medium');
        expect($normalized->resolution)->toBeNull();
    });

    it('resolution 2k overrides explicit model_settings quality_mode for gpt-image-2', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'resolution' => '2k',
            'aspect_ratio' => '3:2',
            'model_settings' => ['quality_mode' => 'high'],
        ]);

        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'medium');
        expect($normalized->modelSettings)->toHaveKey('quality_mode', 'medium');
    });

    it('rejects explicit dimensions for gpt-image-2', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'dimensions' => new ImageDimensionsData(1024, 768),
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on unknown model_settings key', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['unknown_key' => 'value'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on invalid quality_mode', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['quality_mode' => 'ultra'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on number_of_images out of range too high', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['number_of_images' => 11],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on number_of_images out of range too low', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'model_settings' => ['number_of_images' => 0],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });
});

describe('OpenAI GPT Image resolution to quality_mode mapping', function (): void {
    it('maps 0.5k to low for gpt-image-2', function (): void {
        $driver = app(GptImage2::class);
        $request = makeOpenAIRequestData(['model' => 'openai/gpt-image-2', 'resolution' => '0.5k']);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'low');
        expect($normalized->modelSettings)->toHaveKey('quality_mode', 'low');
    });

    it('maps 1k to low for gpt-image-2', function (): void {
        $driver = app(GptImage2::class);
        $request = makeOpenAIRequestData(['model' => 'openai/gpt-image-2', 'resolution' => '1k']);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'low');
    });

    it('maps 2k to medium for gpt-image-2', function (): void {
        $driver = app(GptImage2::class);
        $request = makeOpenAIRequestData(['model' => 'openai/gpt-image-2', 'resolution' => '2k']);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'medium');
    });

    it('maps 3k to high for gpt-image-2', function (): void {
        $driver = app(GptImage2::class);
        $request = makeOpenAIRequestData(['model' => 'openai/gpt-image-2', 'resolution' => '3k']);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'high');
    });

    it('maps 4k to high for gpt-image-2', function (): void {
        $driver = app(GptImage2::class);
        $request = makeOpenAIRequestData(['model' => 'openai/gpt-image-2', 'resolution' => '4k']);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'high');
    });

    it('resolution-derived quality_mode wins over explicit model_settings for gpt-image-2', function (): void {
        $driver = app(GptImage2::class);
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'resolution' => '2k',
            'model_settings' => ['quality_mode' => 'high'],
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'medium');
        expect($normalized->modelSettings)->toHaveKey('quality_mode', 'medium');
    });

    it('canonical quality compression unchanged when resolution sets quality_mode for gpt-image-2', function (): void {
        $driver = app(GptImage2::class);
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'resolution' => '2k',
            'quality' => 50,
            'format' => 'webp',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'medium');
        expect($payload)->toHaveKey('output_compression', 50);
        expect($normalized->quality)->toBe(50);
        expect($normalized->modelSettings)->toHaveKey('quality_mode', 'medium');
    });
});

describe('OpenAI gpt-image-1.5 payload mapping', function (): void {
    it('maps model settings excluding input_fidelity on generation', function (): void {
        $driver = app(GptImage15::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => [
                'quality_mode' => 'high',
                'moderation' => 'low',
                'input_fidelity' => 'high',
                'number_of_images' => 2,
            ],
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'high');
        expect($payload)->toHaveKey('moderation', 'low');
        expect($payload)->not->toHaveKey('input_fidelity');
        expect($payload)->toHaveKey('n', 2);
    });

    it('includes input_fidelity for edit payloads', function (): void {
        $driver = app(GptImage15::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => [
                'input_fidelity' => 'high',
            ],
            'input_images' => [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: validPngBase64(),
                    mimeType: 'image/png',
                ),
            ],
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('input_fidelity', 'high');
    });

    it('defaults quality_mode to auto', function (): void {
        $driver = app(GptImage15::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'auto');
    });

    it('does not emit input_fidelity on generation even with default', function (): void {
        $driver = app(GptImage15::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->not->toHaveKey('input_fidelity');
    });

    it('defaults moderation to auto', function (): void {
        $driver = app(GptImage15::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('moderation', 'auto');
    });
});

describe('OpenAI gpt-image-1.5 model settings validation', function (): void {
    beforeEach(function (): void {
        $this->driver = app(GptImage15::class);
    });

    it('throws on invalid quality_mode', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['quality_mode' => 'ultra'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on invalid input_fidelity', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['input_fidelity' => 'medium'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('accepts input_fidelity high but omits on generation', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['input_fidelity' => 'high'],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->not->toHaveKey('input_fidelity');
    });

    it('accepts input_fidelity low but omits on generation', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['input_fidelity' => 'low'],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->not->toHaveKey('input_fidelity');
    });

    it('throws on invalid background value for gpt-image-1.5', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['background' => 'invalid_bg'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('accepts background transparent for gpt-image-1.5', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['background' => 'transparent'],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('background', 'transparent');
    });

    it('accepts background opaque for gpt-image-1.5', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['background' => 'opaque'],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('background', 'opaque');
    });

    it('accepts background auto for gpt-image-1.5', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['background' => 'auto'],
        ]);
        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('background', 'auto');
    });

    it('throws on number_of_images out of range too high for gpt-image-1.5', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['number_of_images' => 11],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on number_of_images out of range too low for gpt-image-1.5', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['number_of_images' => 0],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on unknown model_settings key for gpt-image-1.5', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'model_settings' => ['unknown_key' => 'value'],
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });

    it('maps resolution 2k to quality_mode medium for gpt-image-1.5', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'resolution' => '2k',
        ]);

        $normalized = $this->driver->normalizeRequest($request);
        $payload = $this->driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('quality', 'medium');
        expect($normalized->modelSettings)->toHaveKey('quality_mode', 'medium');
    });

    it('rejects explicit dimensions for gpt-image-1.5', function (): void {
        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-1.5',
            'dimensions' => new ImageDimensionsData(1536, 1024),
        ]);

        expect(fn () => $this->driver->normalizeRequest($request))
            ->toThrow(ProviderResponseException::class);
    });
});

describe('OpenAI endpoint selection', function (): void {
    it('selects generations endpoint when no input_images', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
        ]);
        $endpoint = $driver->resolveOpenAiEndpoint($request);

        expect($endpoint)->toBe('generations');
    });

    it('selects edits endpoint when input_images present', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'input_images' => [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: base64_encode('fake-image-bytes'),
                    mimeType: 'image/png',
                ),
            ],
        ]);
        $endpoint = $driver->resolveOpenAiEndpoint($request);

        expect($endpoint)->toBe('edits');
    });
});

describe('OpenAI input image handling', function (): void {
    it('converts base64 input images to images array with image_url for edits', function (): void {
        $driver = app(GptImage2::class);

        $pngBase64 = validPngBase64();

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'input_images' => [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: $pngBase64,
                    mimeType: 'image/png',
                ),
            ],
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload)->toHaveKey('images');
        expect($payload['images'])->toBeArray()->toHaveCount(1);
        expect($payload['images'][0])->toHaveKey('image_url');
        expect($payload['images'][0]['image_url'])->toBe("data:image/png;base64,{$pngBase64}");
        expect($payload)->not->toHaveKey('image');
    });

    it('includes multiple input images in images array preserving order', function (): void {
        $driver = app(GptImage2::class);

        $img1 = validPngBase64();
        $img2 = '/9j/4AAQSkZJRgABAQEAYABgAAD//gA7Q1JFQVRPUjogZ2QtanBlZyB2MS4wICh1c2luZyBJSkcgSlBFRyB2ODApLCBxdWFsaXR5ID0gOTAK/9sAQwADAgIDAgIDAwMDBAMDBAUIBQUEBAUKBwcGCAwKDAwLCgsLDQ4SEA0OEQ4LCxAWEBETFBUVFQwPFxgWFBgSFBUU/9sAQwEDBAQFBAUJBQUJFA0LDRQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQU/8AAEQgAAQABAwERAAIRAQMRAf/EAB8AAAEFAQEBAQEBAAAAAAAAAAABAgMEBQYHCAkKC//EALUQAAIBAwMCBAMFBQQEAAABfQECAwAEEQUSITFBBhNRYQcicRQygZGhCCNCscEVUtHwJDNicoIJChYXGBkaJSYnKCkqNDU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6g4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2drh4uPk5ebn6Onq8fLz9PX29/j5+v/EAB8BAAMBAQEBAQEBAQEAAAAAAAABAgMEBQYHCAkKC//EALURAAIBAgQEAwQHBQQEAAECdwABAgMRBAUhMQYSQVEHYXETIjKBCBRCkaGxwQkjM1LwFWJy0QoWJDThJfEXGBkaJicoKSo1Njc4OTpDREVGR0hJSlNUVVZXWFlaY2RlZmdoaWpzdHV2d3h5eoKDhIWGh4iJipKTlJWWl5iZmqKjpKWmp6ipqrKztLW2t7i5usLDxMXGx8jJytLT1NXW19jZ2uLj5OXm5+jp6vLz9PX29/j5+v/aAAwDAQACEQMRAD8A/VOgD//Z';

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'input_images' => [
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: $img1,
                    mimeType: 'image/png',
                    reference: 'ref1',
                ),
                new InputImageData(
                    type: InputImageType::Base64,
                    payload: $img2,
                    mimeType: 'image/jpeg',
                    reference: 'ref2',
                ),
            ],
        ]);
        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($payload['images'])->toHaveCount(2);
        expect($payload['images'][0]['image_url'])->toBe("data:image/png;base64,{$img1}");
        expect($payload['images'][1]['image_url'])->toBe("data:image/jpeg;base64,{$img2}");
        expect($payload)->not->toHaveKey('image');
    });
});

describe('OpenAI provider registration', function (): void {
    it('registers openai provider key', function (): void {
        $registry = app(ProviderRegistry::class);
        $registry->boot();
        $providers = $registry->all();

        expect($providers)->toHaveKey('openai');
        expect($providers['openai']->key())->toBe('openai');
    });

    it('resolves openai concrete model codes', function (): void {
        $registry = app(ProviderRegistry::class);
        $registry->boot();

        $pair2 = $registry->resolveConcrete('openai/openai/gpt-image-2');
        expect($pair2->modelDriver)->toBeInstanceOf(GptImage2::class);
        expect($pair2->modelDriver::canonicalModel())->toBe('openai/gpt-image-2');

        $pair15 = $registry->resolveConcrete('openai/openai/gpt-image-1.5');
        expect($pair15->modelDriver)->toBeInstanceOf(GptImage15::class);
        expect($pair15->modelDriver::canonicalModel())->toBe('openai/gpt-image-1.5');
    });

    it('reports synchronous submission', function (): void {
        $registry = app(ProviderRegistry::class);
        $registry->boot();
        $provider = $registry->provider('openai');

        expect($provider->submitsSynchronously())->toBeTrue();
    });
});

describe('OpenAI synchronous submit with inline base64 success', function (): void {
    it('sends generations request and normalizes b64_json response', function (): void {
        Config::set('services.openai.api_key', 'test-key-123');

        $fakeImageBase64 = base64_encode('fake-png-image-content');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'created' => 1234567890,
                'data' => [
                    ['b64_json' => $fakeImageBase64],
                ],
            ], 200),
        ]);

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);
        $modelDriver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'Test image'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $payload = [
            'model' => 'gpt-image-2',
            'prompt' => 'Test image',
            'output_format' => 'webp',
            'output_compression' => 80,
            'quality' => 'auto',
            'n' => 1,
        ];

        $result = $provider->submit($record, $modelDriver, $payload);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
        expect($result->meta['raw_response'])->toHaveKey('data');
        expect($result->meta['raw_response']['data'])->toHaveCount(1);
        expect($result->meta['raw_response']['data'][0]['b64_json'])->toBe($fakeImageBase64);

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/generations'
                && $request->hasHeader('Authorization', 'Bearer test-key-123')
                && $request['prompt'] === 'Test image';
        });
    });

    it('sends edits request with images array', function (): void {
        Config::set('services.openai.api_key', 'test-key-123');

        $fakeImageBase64 = base64_encode('fake-edited-png');

        Http::fake([
            'api.openai.com/v1/images/edits' => Http::response([
                'created' => 1234567890,
                'data' => [
                    ['b64_json' => $fakeImageBase64],
                ],
            ], 200),
        ]);

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);
        $modelDriver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'Edit this image'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $payload = [
            'model' => 'gpt-image-2',
            'prompt' => 'Edit this image',
            'output_format' => 'webp',
            'output_compression' => 80,
            'quality' => 'auto',
            'n' => 1,
            'images' => [
                ['image_url' => 'data:image/png;base64,aW1hZ2VieXRlcw=='],
            ],
        ];

        $result = $provider->submit($record, $modelDriver, $payload);

        expect($result->status)->toBe(GenerationStatus::Succeeded);

        Http::assertSent(function (Request $request): bool {
            return $request->url() === 'https://api.openai.com/v1/images/edits'
                && isset($request['images'])
                && $request['images'][0]['image_url'] === 'data:image/png;base64,aW1hZ2VieXRlcw==';
        });
    });
});

describe('OpenAI response normalization', function (): void {
    it('normalizes single b64_json image from success payload', function (): void {
        $driver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'Test', 'format' => 'png'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $fakeImage = base64_encode('fake-png-content');

        $payload = [
            'created' => 1234567890,
            'data' => [
                ['b64_json' => $fakeImage],
            ],
        ];

        $response = $driver->normalizeSuccess($payload, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->binaryPayload)->toBe('fake-png-content');
        expect($response->images[0]->mimeType)->toBe('image/png');
        expect($response->images[0]->format)->toBe('png');
    });

    it('normalizes multiple b64_json images from success payload', function (): void {
        $driver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'Test', 'format' => 'webp'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $img1 = base64_encode('image1');
        $img2 = base64_encode('image2');

        $payload = [
            'created' => 1234567890,
            'data' => [
                ['b64_json' => $img1],
                ['b64_json' => $img2],
            ],
        ];

        $response = $driver->normalizeSuccess($payload, $record);

        expect($response->images)->toHaveCount(2);
        expect($response->images[0]->binaryPayload)->toBe('image1');
        expect($response->images[1]->binaryPayload)->toBe('image2');
        expect($response->format)->toBe('webp');
    });

    it('returns failure when response data is empty', function (): void {
        $driver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'Test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $update = $driver->interpretLifecyclePayload(['data' => []], $record);

        expect($update->status)->toBe(GenerationStatus::Failed);
        expect($update->failure)->not->toBeNull();
        expect($update->failure->code)->toBe('openai_no_data');
    });

    it('returns failure when no images have b64_json', function (): void {
        $driver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'Test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $payload = [
            'created' => 1234567890,
            'data' => [
                ['url' => 'https://example.com/img.png'],
            ],
        ];

        $update = $driver->interpretLifecyclePayload($payload, $record);

        expect($update->status)->toBe(GenerationStatus::Failed);
        expect($update->failure->code)->toBe('openai_no_b64_images');
    });

    it('skips items without b64_json field', function (): void {
        $driver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'Test', 'format' => 'png'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $img1 = base64_encode('good-image');

        $payload = [
            'created' => 1234567890,
            'data' => [
                ['b64_json' => ''],
                ['url' => 'https://example.com/img.png'],
                ['b64_json' => $img1],
            ],
        ];

        $response = $driver->normalizeSuccess($payload, $record);

        expect($response->images)->toHaveCount(1);
        expect($response->images[0]->binaryPayload)->toBe('good-image');
    });
});

describe('OpenAI config validation', function (): void {
    it('throws when API key is missing', function (): void {
        Config::set('services.openai.api_key', null);

        Http::fake();

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);
        $modelDriver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->save();

        expect(fn () => $provider->submit($record, $modelDriver, ['prompt' => 'test']))
            ->toThrow(ProviderConfigurationException::class, 'Image generation is temporarily unavailable because its provider is not configured.');

        Http::assertNothingSent();
    });

    it('accepts valid API key', function (): void {
        Config::set('services.openai.api_key', 'valid-key');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'data' => [['b64_json' => base64_encode('x')]],
            ], 200),
        ]);

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);
        $modelDriver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $result = $provider->submit($record, $modelDriver, ['prompt' => 'test']);

        expect($result->status)->toBe(GenerationStatus::Succeeded);
    });
});

describe('OpenAI custom base URL', function (): void {
    it('uses custom base URL when configured', function (): void {
        Config::set('services.openai.api_key', 'test-key');
        Config::set('services.openai.base_url', 'https://custom-openai.example.com');

        Http::fake([
            'custom-openai.example.com/v1/images/generations' => Http::response([
                'data' => [['b64_json' => base64_encode('x')]],
            ], 200),
        ]);

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);
        $modelDriver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $result = $provider->submit($record, $modelDriver, ['prompt' => 'test']);

        expect($result->status)->toBe(GenerationStatus::Succeeded);

        Http::assertSent(function (Request $request): bool {
            return str_starts_with($request->url(), 'https://custom-openai.example.com/');
        });
    });
});

describe('OpenAI API key leak prevention', function (): void {
    it('does not leak API key on ConnectionException', function (): void {
        $secretKey = 'openai-secret-key-abc123';
        Config::set('services.openai.api_key', $secretKey);

        Http::fake([
            'api.openai.com/*' => function () use ($secretKey): never {
                throw new ConnectionException(
                    'cURL error 6: Could not resolve host: https://api.openai.com/v1/images/generations with Bearer '.$secretKey,
                );
            },
        ]);

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);
        $modelDriver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $thrown = null;

        try {
            $provider->submit($record, $modelDriver, ['prompt' => 'test']);
        } catch (ProviderTransportException $e) {
            $thrown = $e;
        }

        expect($thrown)->not->toBeNull();
        expect($thrown->getMessage())->not->toContain($secretKey);
        expect($thrown->getMessage())->toBe('OpenAI image request failed.');

        $metaJson = json_encode($thrown->meta, JSON_THROW_ON_ERROR);

        expect($metaJson)->not->toContain($secretKey);
    });
});

describe('OpenAI error handling', function (): void {
    it('throws on 4xx response', function (): void {
        Config::set('services.openai.api_key', 'test-key');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([
                'error' => [
                    'code' => 'invalid_api_key',
                    'message' => 'Incorrect API key provided',
                ],
            ], 401),
        ]);

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);
        $modelDriver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        expect(fn () => $provider->submit($record, $modelDriver, ['prompt' => 'test']))
            ->toThrow(ProviderResponseException::class);
    });

    it('throws on 5xx response', function (): void {
        Config::set('services.openai.api_key', 'test-key');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response('Internal Server Error', 500),
        ]);

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);
        $modelDriver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        expect(fn () => $provider->submit($record, $modelDriver, ['prompt' => 'test']))
            ->toThrow(ProviderResponseException::class);
    });

    it('returns failure when 2xx body is null', function (): void {
        Config::set('services.openai.api_key', 'test-key');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response(null, 200),
        ]);

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);
        $modelDriver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $result = $provider->submit($record, $modelDriver, ['prompt' => 'test']);

        expect($result->status)->toBe(GenerationStatus::Failed);
        expect($result->meta['failure_code'])->toBe('openai_unusable_response');
    });

    it('returns failure when 2xx body is empty array', function (): void {
        Config::set('services.openai.api_key', 'test-key');

        Http::fake([
            'api.openai.com/v1/images/generations' => Http::response([], 200),
        ]);

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);
        $modelDriver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'test'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $result = $provider->submit($record, $modelDriver, ['prompt' => 'test']);

        expect($result->status)->toBe(GenerationStatus::Failed);
        expect($result->meta['failure_code'])->toBe('openai_unusable_response');
    });
});

describe('OpenAI webhook rejection', function (): void {
    it('verifyWebhook throws', function (): void {
        Config::set('services.openai.api_key', 'test-key');

        $factory = app(Factory::class);
        $provider = new OpenAIProviderDriver($factory);

        $request = Illuminate\Http\Request::create('/webhooks/providers/openai', 'POST');

        expect(fn () => $provider->verifyWebhook($request))
            ->toThrow(ProviderResponseException::class, 'OpenAI provider does not support webhooks.');
    });
});

describe('OpenAI normalization preserves format not leaking jpeg->jpg conversion', function (): void {
    it('normalizeRequest preserves jpeg format', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'format' => 'jpeg',
        ]);

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($normalized->format)->toBe('jpeg');
        expect($payload['output_format'])->toBe('jpeg');
        expect($payload['output_format'])->not->toBe('jpg');
    });

    it('normalizeRequest preserves png format', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
            'format' => 'png',
        ]);

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($normalized->format)->toBe('png');
        expect($payload['output_format'])->toBe('png');
    });

    it('defaults to png when no format specified', function (): void {
        $driver = app(GptImage2::class);

        $request = makeOpenAIRequestData([
            'model' => 'openai/gpt-image-2',
        ]);

        $normalized = $driver->normalizeRequest($request);
        $payload = $driver->buildProviderPayload($normalized);

        expect($normalized->format)->toBe('png');
        expect($payload['output_format'])->toBe('png');
    });
});

describe('OpenAI inline image size hardening', function (): void {
    it('rejects oversized b64_json before decode and returns openai_inline_image_too_large', function (): void {
        $driver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'Test', 'format' => 'png'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $oversizedBinary = str_repeat('x', 26 * 1024 * 1024);
        $oversizedB64 = base64_encode($oversizedBinary);

        $update = $driver->interpretLifecyclePayload([
            'data' => [
                ['b64_json' => $oversizedB64],
            ],
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Failed);
        expect($update->failure)->not->toBeNull();
        expect($update->failure->code)->toBe('openai_inline_image_too_large');
        expect($update->failure->message)->toContain('size limits');
    });

    it('rejects aggregate overflow with multiple near-limit b64_json entries', function (): void {
        $driver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'Test', 'format' => 'png'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $binary = str_repeat('x', 12 * 1024 * 1024);
        $b64 = base64_encode($binary);

        $update = $driver->interpretLifecyclePayload([
            'data' => [
                ['b64_json' => $b64],
                ['b64_json' => $b64],
                ['b64_json' => $b64],
                ['b64_json' => $b64],
                ['b64_json' => $b64],
                ['b64_json' => $b64],
                ['b64_json' => $b64],
                ['b64_json' => $b64],
                ['b64_json' => $b64],
            ],
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Failed);
        expect($update->failure)->not->toBeNull();
        expect($update->failure->code)->toBe('openai_inline_image_too_large');
        expect($update->failure->message)->toContain('size limits');
    });

    it('accepts valid b64_json within limits', function (): void {
        $driver = app(GptImage2::class);

        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = 'openai/openai/gpt-image-2';
        $record->request_payload = ['prompt' => 'Test', 'format' => 'png'];
        $record->status = GenerationStatus::Accepted;
        $record->save();

        $validBinary = str_repeat('x', 1024);
        $validB64 = base64_encode($validBinary);

        $update = $driver->interpretLifecyclePayload([
            'data' => [
                ['b64_json' => $validB64],
            ],
        ], $record);

        expect($update->status)->toBe(GenerationStatus::Succeeded);
        expect($update->response)->not->toBeNull();
        expect($update->response->images)->toHaveCount(1);
    });
});

describe('OpenAI direct price calculation', function (): void {
    function makeOpenAIRecordForPricing(string $model, array $effectivePayload): ImageGenerationRequestRecord
    {
        $record = ImageGenerationRequestRecord::factory()->make();
        $record->model = $model;
        $record->request_payload = ['prompt' => 'Test'];
        $record->effective_payload = $effectivePayload;
        $record->status = GenerationStatus::Accepted;
        $record->save();

        return $record;
    }

    function makeOpenAIResponse(int $imageCount): ImageGenerationResponseData
    {
        $images = [];
        for ($i = 0; $i < $imageCount; $i++) {
            $images[] = new GeneratedImageData(
                providerAssetId: null,
                mimeType: 'image/png',
                binaryPayload: 'fake',
                sourceUrl: null,
                format: 'png',
            );
        }

        return new ImageGenerationResponseData(
            model: 'openai/gpt-image-2',
            provider: 'openai',
            prompt: 'Test',
            images: $images,
            format: 'png',
        );
    }

    describe('gpt-image-2 pricing', function (): void {
        it('prices single image with default auto quality at square size', function (): void {
            $driver = app(GptImage2::class);
            $record = makeOpenAIRecordForPricing('openai/openai/gpt-image-2', [
                'model_settings' => ['quality_mode' => 'auto'],
            ]);
            $response = makeOpenAIResponse(1);

            $price = $driver->calculatePrice($record, $response);

            expect($price)->not->toBeNull();
            expect($price->amountMicros)->toBe(211_000);
            expect($price->currency)->toBe('USD');
            expect($price->source)->toBe('openai_direct');
            expect($price->breakdown['auto_policy'])->toBe('auto_treated_as_high');
            expect($price->breakdown['image_count'])->toBe(1);
            expect($price->breakdown['size'])->toBe('1024x1024');
        });

        it('prices single image with low quality at 3:2 landscape', function (): void {
            $driver = app(GptImage2::class);
            $record = makeOpenAIRecordForPricing('openai/openai/gpt-image-2', [
                'aspect_ratio' => '3:2',
                'model_settings' => ['quality_mode' => 'low'],
            ]);
            $response = makeOpenAIResponse(1);

            $price = $driver->calculatePrice($record, $response);

            expect($price)->not->toBeNull();
            expect($price->amountMicros)->toBe(5_000);
            expect($price->breakdown['size'])->toBe('1536x1024');
            expect($price->breakdown['quality_mode'])->toBe('low');
        });

        it('prices multi-image generation with medium quality at 2:3 portrait', function (): void {
            $driver = app(GptImage2::class);
            $record = makeOpenAIRecordForPricing('openai/openai/gpt-image-2', [
                'aspect_ratio' => '2:3',
                'model_settings' => ['quality_mode' => 'medium'],
            ]);
            $response = makeOpenAIResponse(4);

            $price = $driver->calculatePrice($record, $response);

            expect($price)->not->toBeNull();
            expect($price->amountMicros)->toBe(41_000 * 4);
            expect($price->breakdown['image_count'])->toBe(4);
            expect($price->breakdown['size'])->toBe('1024x1536');
        });

        it('prices 10-image generation with high quality', function (): void {
            $driver = app(GptImage2::class);
            $record = makeOpenAIRecordForPricing('openai/openai/gpt-image-2', [
                'model_settings' => ['quality_mode' => 'high'],
            ]);
            $response = makeOpenAIResponse(10);

            $price = $driver->calculatePrice($record, $response);

            expect($price)->not->toBeNull();
            expect($price->amountMicros)->toBe(211_000 * 10);
            expect($price->breakdown['image_count'])->toBe(10);
            expect($price->breakdown['quality_mode'])->toBe('high');
        });

        it('returns null when response has zero images', function (): void {
            $driver = app(GptImage2::class);
            $record = makeOpenAIRecordForPricing('openai/openai/gpt-image-2', [
                'model_settings' => ['quality_mode' => 'auto'],
            ]);
            $response = makeOpenAIResponse(0);

            $price = $driver->calculatePrice($record, $response);

            expect($price)->toBeNull();
        });
    });

    describe('gpt-image-1.5 pricing', function (): void {
        it('prices single image with default high quality at square size', function (): void {
            $driver = app(GptImage15::class);
            $record = makeOpenAIRecordForPricing('openai/openai/gpt-image-1.5', [
                'model_settings' => ['quality_mode' => 'high'],
            ]);
            $response = makeOpenAIResponse(1);

            $price = $driver->calculatePrice($record, $response);

            expect($price)->not->toBeNull();
            expect($price->amountMicros)->toBe(133_000);
            expect($price->source)->toBe('openai_direct');
            expect($price->breakdown['size'])->toBe('1024x1024');
        });

        it('prices single image with auto quality treated as high at default size', function (): void {
            $driver = app(GptImage15::class);
            $record = makeOpenAIRecordForPricing('openai/openai/gpt-image-1.5', [
                'model_settings' => ['quality_mode' => 'auto'],
            ]);
            $response = makeOpenAIResponse(1);

            $price = $driver->calculatePrice($record, $response);

            expect($price)->not->toBeNull();
            expect($price->amountMicros)->toBe(133_000);
            expect($price->breakdown['auto_policy'])->toBe('auto_treated_as_high');
        });

        it('prices 3-image generation with low quality at 3:2 landscape', function (): void {
            $driver = app(GptImage15::class);
            $record = makeOpenAIRecordForPricing('openai/openai/gpt-image-1.5', [
                'aspect_ratio' => '3:2',
                'model_settings' => ['quality_mode' => 'low'],
            ]);
            $response = makeOpenAIResponse(3);

            $price = $driver->calculatePrice($record, $response);

            expect($price)->not->toBeNull();
            expect($price->amountMicros)->toBe(13_000 * 3);
            expect($price->breakdown['size'])->toBe('1536x1024');
        });

        it('prices 10-image generation with auto quality at 2:3 portrait', function (): void {
            $driver = app(GptImage15::class);
            $record = makeOpenAIRecordForPricing('openai/openai/gpt-image-1.5', [
                'aspect_ratio' => '2:3',
                'model_settings' => ['quality_mode' => 'auto'],
            ]);
            $response = makeOpenAIResponse(10);

            $price = $driver->calculatePrice($record, $response);

            expect($price)->not->toBeNull();
            expect($price->amountMicros)->toBe(200_000 * 10);
            expect($price->breakdown['image_count'])->toBe(10);
            expect($price->breakdown['size'])->toBe('1024x1536');
        });

        it('returns null when response has zero images for gpt-image-1.5', function (): void {
            $driver = app(GptImage15::class);
            $record = makeOpenAIRecordForPricing('openai/openai/gpt-image-1.5', [
                'model_settings' => ['quality_mode' => 'high'],
            ]);
            $response = makeOpenAIResponse(0);

            $price = $driver->calculatePrice($record, $response);

            expect($price)->toBeNull();
        });
    });
});
