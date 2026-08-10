<?php

declare(strict_types=1);

use App\Services\AI\Data\Requests\ImageGenerationRequestData;
use App\Services\AI\Data\Requests\InputImageData;
use App\Services\AI\Enums\InputImageType;
use App\Services\AI\Exceptions\UnknownModelException;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Routing\ImageRouter;
use Illuminate\Validation\ValidationException;

beforeEach(function (): void {
    app(ProviderRegistry::class)->boot();
    $this->router = app(ImageRouter::class);
});

function makeRouterRequestData(array $overrides = []): ImageGenerationRequestData
{
    return new ImageGenerationRequestData(
        model: $overrides['model'] ?? 'google/nano-banana-2',
        prompt: $overrides['prompt'] ?? 'Test prompt',
        webhookUrl: $overrides['webhook_url'] ?? 'https://example.com/webhook',
        inputImages: $overrides['input_images'] ?? null,
        inputImage: $overrides['input_image'] ?? null,
        maskImage: $overrides['mask_image'] ?? null,
        objectsImage: $overrides['objects_image'] ?? null,
        resolution: $overrides['resolution'] ?? null,
        dimensions: $overrides['dimensions'] ?? null,
        aspectRatio: $overrides['aspect_ratio'] ?? null,
        format: $overrides['format'] ?? null,
        quality: $overrides['quality'] ?? null,
        modelSettings: $overrides['model_settings'] ?? null,
        providers: $overrides['providers'] ?? null,
    );
}

describe('ImageRouter', function (): void {
    it('routes canonical model to concrete provider', function (): void {
        $decision = $this->router->route('google/nano-banana-2', null, makeRouterRequestData());

        expect($decision->canonicalModel)->toBe('google/nano-banana-2');
        expect($decision->provider)->toBeIn(['replicate', 'vertex', 'fal']);
        expect($decision->concreteModel)->toContain('/');
    });

    it('restricts routing to specified providers', function (): void {
        $decision = $this->router->route('google/nano-banana-2', ['vertex'], makeRouterRequestData());

        expect($decision->provider)->toBe('vertex');
        expect($decision->concreteModel)->toBe('vertex/google/nano-banana-2');
    });

    it('returns direct strategy when only one candidate eligible', function (): void {
        $decision = $this->router->route('google/nano-banana-2', ['fal'], makeRouterRequestData());

        expect($decision->strategy)->toBe('direct');
        expect($decision->provider)->toBe('fal');
        expect($decision->fallbackChain)->toBeEmpty();
    });

    it('throws when no candidate matches provider subset', function (): void {
        $this->router->route('google/nano-banana-2', ['nonexistent'], makeRouterRequestData());
    })->throws(ValidationException::class);

    it('throws when canonical model is unknown', function (): void {
        $this->router->route('unknown/model', null, makeRouterRequestData());
    })->throws(UnknownModelException::class);

    it('filters incompatible candidates by input_images support', function (): void {
        $request = makeRouterRequestData([
            'input_images' => [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/img.jpg',
                ),
            ],
            'providers' => ['fal'],
        ]);

        $decision = $this->router->route('google/nano-banana-2', ['fal'], $request);
        expect($decision)->not->toBeNull();
        expect($decision->concreteModel)->toBe('fal/google/nano-banana-2-edit');
        expect($decision->strategy)->toBe('direct');
    });

    it('routes to edit driver when input_images present for fal', function (): void {
        $request = makeRouterRequestData([
            'input_images' => [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/img.jpg',
                ),
            ],
            'providers' => ['fal'],
        ]);

        $decision = $this->router->route('google/nano-banana-2', ['fal'], $request);
        expect($decision->concreteModel)->toBe('fal/google/nano-banana-2-edit');
        expect($decision->strategy)->toBe('direct');
    });

    it('routes to base driver when no input_images for fal', function (): void {
        $request = makeRouterRequestData([
            'providers' => ['fal'],
        ]);

        $decision = $this->router->route('google/nano-banana-2', ['fal'], $request);
        expect($decision->concreteModel)->toBe('fal/google/nano-banana-2');
        expect($decision->strategy)->toBe('direct');
    });

    it('returns scored strategy when multiple candidates exist', function (): void {
        $decision = $this->router->route('google/nano-banana-2', null, makeRouterRequestData());

        expect($decision->strategy)->toBe('scored');
        expect($decision->score)->toBeGreaterThan(0);
    });

    it('produces deterministic tie-breaking on cold start', function (): void {
        $decision1 = $this->router->route('google/nano-banana-2', null, makeRouterRequestData());
        $decision2 = $this->router->route('google/nano-banana-2', null, makeRouterRequestData());

        expect($decision1->provider)->toBe($decision2->provider);
    });
});

describe('ImageRouter field-specific compatibility errors', function (): void {
    it('returns error under specific field when all candidates fail on same unsupported field', function (): void {
        $request = makeRouterRequestData([
            'model' => 'prunaai/p-image',
            'quality' => 95,
        ]);

        try {
            $this->router->route('prunaai/p-image', null, $request);
            $this->fail('Expected ValidationException was not thrown.');
        } catch (ValidationException $e) {
            expect($e->errors())->toHaveKey('quality');
            expect($e->errors())->not->toHaveKey('model');
        }
    });

    it('returns error under model when candidates fail on different unsupported fields', function (): void {
        try {
            $this->router->route('prunaai/p-image', null, makeRouterRequestData([
                'model' => 'prunaai/p-image',
                'quality' => 95,
                'aspect_ratio' => '16:9',
            ]));
            $this->fail('Expected ValidationException was not thrown.');
        } catch (ValidationException $e) {
            expect($e->errors())->toHaveKey('model');
        }
    });

    it('does not expose concrete model codes or provider slugs in compatibility error messages', function (): void {
        try {
            $this->router->route('prunaai/p-image', null, makeRouterRequestData([
                'model' => 'prunaai/p-image',
                'quality' => 95,
            ]));
            $this->fail('Expected ValidationException was not thrown.');
        } catch (ValidationException $e) {
            $messages = $e->errors()['quality'];
            $message = implode(' ', $messages);

            expect($message)->not->toContain('/');
            expect($message)->not->toContain('fal');
            expect($message)->not->toContain('replicate');
            expect($message)->not->toContain('recraft');
            expect($message)->not->toContain('byteplus');
            expect($message)->not->toContain('vertex');
            expect($message)->not->toContain('black-forest-labs');
            expect($message)->not->toContain('openai');
        }
    });
});

describe('ImageRouter singular input_image compatibility', function (): void {
    it('routes flux/flux-kontext with input_image', function (): void {
        $request = makeRouterRequestData([
            'model' => 'flux/flux-kontext',
            'input_image' => new InputImageData(
                type: InputImageType::Url,
                payload: 'https://example.com/img.jpg',
            ),
        ]);

        $decision = $this->router->route('flux/flux-kontext', null, $request);
        expect($decision->canonicalModel)->toBe('flux/flux-kontext');
        expect($decision->provider)->toBe('replicate');
    });

    it('rejects flux/flux-kontext with input_images at compatibility level', function (): void {
        $request = makeRouterRequestData([
            'model' => 'flux/flux-kontext',
            'input_images' => [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/img.jpg',
                ),
            ],
        ]);

        try {
            $this->router->route('flux/flux-kontext', null, $request);
            $this->fail('Expected ValidationException was not thrown.');
        } catch (ValidationException $e) {
            expect($e->errors())->toHaveKey('input_images');
        }
    });

    it('routes qwen/qwen-image with input_image', function (): void {
        $request = makeRouterRequestData([
            'model' => 'qwen/qwen-image',
            'input_image' => new InputImageData(
                type: InputImageType::Url,
                payload: 'https://example.com/img.jpg',
            ),
        ]);

        $decision = $this->router->route('qwen/qwen-image', null, $request);
        expect($decision->canonicalModel)->toBe('qwen/qwen-image');
        expect($decision->provider)->toBe('replicate');
    });

    it('rejects qwen/qwen-image with input_images at compatibility level', function (): void {
        $request = makeRouterRequestData([
            'model' => 'qwen/qwen-image',
            'input_images' => [
                new InputImageData(
                    type: InputImageType::Url,
                    payload: 'https://example.com/img.jpg',
                ),
            ],
        ]);

        try {
            $this->router->route('qwen/qwen-image', null, $request);
            $this->fail('Expected ValidationException was not thrown.');
        } catch (ValidationException $e) {
            expect($e->errors())->toHaveKey('input_images');
        }
    });
});
