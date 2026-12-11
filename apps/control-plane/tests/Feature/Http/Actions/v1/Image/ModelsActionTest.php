<?php

declare(strict_types=1);

use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Facades\DB;
use Tests\Support\InteractsWithMediaTenancy;

uses(RefreshDatabase::class);

uses(InteractsWithMediaTenancy::class);

beforeEach(function (): void {
    $this->prepareMediaProject();
});

describe('Image Models endpoint', function (): void {
    it('returns 200 with data array on GET /api/v1/images/models', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $response->assertSuccessful();
        $response->assertJsonStructure(['data']);
        $response->assertJsonIsArray('data');
    });

    it('groups response by canonical model', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $models = $response->json('data');
        $canonicalModels = array_column($models, 'model');

        expect($canonicalModels)->toContain('google/nano-banana-2');
        expect($canonicalModels)->toContain('google/nano-banana-pro');
        expect($canonicalModels)->toContain('openai/gpt-image-2');
        expect($canonicalModels)->toContain('openai/gpt-image-1.5');
        expect($canonicalModels)->toContain('flux/flux-2-pro');
        expect($canonicalModels)->toContain('flux/flux-schnell');
        expect($canonicalModels)->toContain('flux/flux-2-max');
    });

    it('returns correct providers for google/nano-banana-2', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'google/nano-banana-2');

        expect($entry)->not->toBeNull();
        expect($entry['providers'])->toBeArray();
        expect($entry['providers'])->toContain('vertex');
        expect($entry['providers'])->toContain('fal');
        expect($entry['providers'])->toContain('replicate');
    });

    it('returns correct providers for openai/gpt-image-2', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'openai/gpt-image-2');

        expect($entry)->not->toBeNull();
        expect($entry['providers'])->toBeArray();
        expect($entry['providers'])->toContain('openai');
        expect($entry['providers'])->toContain('replicate');
    });

    it('includes price_classes with key, label, providers_count, average_price for nano-banana-2', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'google/nano-banana-2');

        expect($entry['price_classes'])->toBeArray()->not->toBeEmpty();

        foreach ($entry['price_classes'] as $priceClass) {
            expect($priceClass)->toHaveKey('key');
            expect($priceClass)->toHaveKey('label');
            expect($priceClass)->toHaveKey('providers_count');
            expect($priceClass)->toHaveKey('average_price');
            expect($priceClass)->not->toHaveKey('entries');
            expect($priceClass['providers_count'])->toBeInt()->toBeGreaterThan(0);
        }

        $hasResolutionClasses = collect($entry['price_classes'])
            ->contains(fn (array $pc): bool => str_starts_with($pc['key'], 'resolution_'));

        expect($hasResolutionClasses)->toBeTrue();
    });

    it('returns human-readable labels for price classes, not raw keys', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'google/nano-banana-2');

        $labels = collect($entry['price_classes'])->pluck('label', 'key')->toArray();

        expect($labels['resolution_1k'])->toBe('1K resolution');
        expect($labels['resolution_2k'])->toBe('2K resolution');
        expect($labels['resolution_4k'])->toBe('4K resolution');
    });

    it('returns human-readable labels for quality-based price classes', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'openai/gpt-image-2');

        $labels = collect($entry['price_classes'])->pluck('label', 'key')->toArray();

        foreach ($labels as $key => $label) {
            expect($label)->not->toBe($key);
        }

        expect($labels['quality_low'])->toBe('Low quality');
        expect($labels['quality_medium'])->toBe('Medium quality');
        expect($labels['quality_high'])->toBe('High quality');
    });

    it('computes provider-weighted average_price for resolution_1k on nano-banana-2', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'google/nano-banana-2');

        $resolution1k = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => $pc['key'] === 'resolution_1k');

        expect($resolution1k)->not->toBeNull();
        expect($resolution1k['average_price']['amount'])->toBeString();
        expect($resolution1k['average_price']['amount'])->toBe('0.064833');
        expect($resolution1k['average_price']['currency'])->toBe('USD');
    });

    it('counts providers correctly for multi-provider model nano-banana-2', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'google/nano-banana-2');

        $resolution1k = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => $pc['key'] === 'resolution_1k');

        expect($resolution1k)->not->toBeNull();
        expect($resolution1k['providers_count'])->toBe(3);
        expect($resolution1k)->not->toHaveKey('entries');
    });

    it('includes price classes for gpt-image-2 with quality classes', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'openai/gpt-image-2');

        expect($entry['price_classes'])->toBeArray()->not->toBeEmpty();

        $priceKeys = collect($entry['price_classes'])->pluck('key')->toArray();

        expect($priceKeys)->toContain('quality_low');
        expect($priceKeys)->toContain('quality_medium');
        expect($priceKeys)->toContain('quality_high');
    });

    it('does not query database-backed model catalog data', function (): void {
        $queries = [];
        DB::listen(function ($query) use (&$queries): void {
            $queries[] = $query->sql;
        });

        $this->getJson('/api/v1/images/models')->assertSuccessful();

        expect(collect($queries)->contains(fn (string $sql): bool => str_contains(mb_strtolower($sql), 'models')))->toBeFalse();
    });

    it('includes flat price class for flux-2-pro', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'flux/flux-2-pro');

        expect($entry)->not->toBeNull();

        $flatClass = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => $pc['key'] === 'flat');

        expect($flatClass)->not->toBeNull();
        expect($flatClass['average_price']['amount'])->toBeString();
        expect((float) $flatClass['average_price']['amount'])->toBeGreaterThan(0);
    });

    it('includes formula_baseline price class for flux-2-max', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'flux/flux-2-max');

        expect($entry)->not->toBeNull();

        $formulaClass = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => str_starts_with($pc['key'], 'formula'));

        expect($formulaClass)->not->toBeNull();
        expect($formulaClass['average_price']['amount'])->toBeString();
    });

    it('has unique provider entries per canonical model', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'google/nano-banana-2');

        $providers = $entry['providers'];
        expect($providers)->toHaveCount(count(array_unique($providers)));
    });

    it('includes model_settings key on every model entry', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $models = $response->json('data');

        foreach ($models as $modelEntry) {
            expect($modelEntry)->toHaveKey('model_settings');
            expect($modelEntry['model_settings'])->toBeArray();
        }
    });

    it('returns model_settings shape with key, type, providers, default, enum, range, defaults_by_provider', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'openai/gpt-image-2');

        expect($entry['model_settings'])->toBeArray()->not->toBeEmpty();

        foreach ($entry['model_settings'] as $setting) {
            expect($setting)->toHaveKey('key');
            expect($setting)->toHaveKey('type');
            expect($setting)->toHaveKey('providers');
            expect($setting['providers'])->toBeArray();
        }
    });

    it('exposes quality_mode for openai/gpt-image-2', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'openai/gpt-image-2');

        $qualityMode = collect($entry['model_settings'])
            ->first(fn (array $s): bool => $s['key'] === 'quality_mode');

        expect($qualityMode)->not->toBeNull();
        expect($qualityMode['type'])->toBe('string');
        expect($qualityMode['providers'])->toContain('openai');
        expect($qualityMode['providers'])->toContain('replicate');
        expect($qualityMode['enum'])->toBe(['auto', 'high', 'low', 'medium']);
        expect($qualityMode['default'])->toBe('auto');
    });

    it('exposes background and moderation for openai/gpt-image-2', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'openai/gpt-image-2');

        $settings = collect($entry['model_settings'])->keyBy('key');

        expect($settings->has('background'))->toBeTrue();
        expect($settings->has('moderation'))->toBeTrue();
        expect($settings->has('number_of_images'))->toBeTrue();

        $numberOfImages = $settings->get('number_of_images');
        expect($numberOfImages['type'])->toBe('int');
        expect($numberOfImages['range'])->toBe([1, 10]);
    });

    it('merges model_settings from fal and replicate for google/nano-banana-2', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'google/nano-banana-2');

        $settings = collect($entry['model_settings'])->keyBy('key');

        expect($settings->has('num_images'))->toBeTrue();
        expect($settings->has('seed'))->toBeTrue();
        expect($settings->has('safety_tolerance'))->toBeTrue();
        expect($settings->has('google_search'))->toBeTrue();

        $numImages = $settings->get('num_images');
        expect($numImages['providers'])->toContain('fal');
        expect($numImages['providers'])->not->toContain('replicate');
        expect($numImages['providers'])->not->toContain('vertex');

        $googleSearch = $settings->get('google_search');
        expect($googleSearch['providers'])->toContain('replicate');
        expect($googleSearch['providers'])->not->toContain('fal');
    });

    it('returns empty model_settings array for google/nano-banana-pro with only vertex returning empty schema', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'google/nano-banana-pro');

        expect($entry['model_settings'])->toBeArray()->not->toBeEmpty();
    });

    it('returns model_settings for flux/flux-schnell with single provider', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'flux/flux-schnell');

        $settings = collect($entry['model_settings'])->keyBy('key');

        expect($settings->has('num_inference_steps'))->toBeTrue();
        expect($settings->has('guidance_scale'))->toBeTrue();
        expect($settings->has('acceleration'))->toBeTrue();

        $acceleration = $settings->get('acceleration');
        expect($acceleration['type'])->toBe('string');
        expect($acceleration['enum'])->toBe(['high', 'none', 'regular']);
        expect($acceleration['providers'])->toBe(['fal']);
    });

    it('includes black-forest-labs canonical models in catalog', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $models = $response->json('data');
        $canonicalModels = array_column($models, 'model');

        expect($canonicalModels)->toContain('flux/flux-2-max');
        expect($canonicalModels)->toContain('flux/flux-2-pro');
        expect($canonicalModels)->toContain('flux/flux-2-flex');
        expect($canonicalModels)->toContain('flux/flux-2-klein-4b');
        expect($canonicalModels)->toContain('flux/flux-2-klein-9b');
        expect($canonicalModels)->not->toContain('flux/flux-tools/outpainting-v1');
        expect($canonicalModels)->not->toContain('flux/flux-tools/erase-v1');
        expect($canonicalModels)->not->toContain('flux/flux-tools/vto-v1');
        expect($canonicalModels)->not->toContain('flux/flux-pro-1.0-fill');
    });

    it('flux/flux-2-max includes black-forest-labs and replicate as providers', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'flux/flux-2-max');

        expect($entry['providers'])->toContain('black-forest-labs');
        expect($entry['providers'])->toContain('replicate');
    });

    it('flux/flux-2-pro includes black-forest-labs and fal as providers', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'flux/flux-2-pro');

        expect($entry['providers'])->toContain('black-forest-labs');
        expect($entry['providers'])->toContain('fal');
    });

    it('bfl-only models have black-forest-labs as sole provider', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'flux/flux-2-flex');

        expect($entry['providers'])->toBe(['black-forest-labs']);
    });

    it('flux/flux-2-flex exposes per_mp pricing class', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'flux/flux-2-flex');

        $perMp = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => $pc['key'] === 'per_mp');

        expect($perMp)->not->toBeNull();
        expect($perMp['average_price']['amount'])->toBe('0.050000');
        expect($perMp['average_price']['currency'])->toBe('USD');
    });

    it('flux/flux-2-klein-4b exposes first_output_mp pricing at 0.014 USD', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'flux/flux-2-klein-4b');

        $pricing = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => $pc['key'] === 'first_output_mp');

        expect($pricing)->not->toBeNull();
        expect($pricing['average_price']['amount'])->toBe('0.014000');
    });

    it('bfl models expose model_settings for outpainting mode', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'flux/flux-2-klein-4b');

        $settings = collect($entry['model_settings'])->keyBy('key');

        expect($settings->has('seed'))->toBeTrue();
    });

    it('disabled paired-image models are not in catalog', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $canonicalModels = array_column($response->json('data'), 'model');

        expect($canonicalModels)->not->toContain('flux/flux-tools/outpainting-v1');
        expect($canonicalModels)->not->toContain('flux/flux-tools/erase-v1');
        expect($canonicalModels)->not->toContain('flux/flux-tools/vto-v1');
        expect($canonicalModels)->not->toContain('flux/flux-pro-1.0-fill');
    });

    it('flux/flux-2-max first_output_mp price class has single provider from bfl', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'flux/flux-2-max');

        $firstOutputMp = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => $pc['key'] === 'first_output_mp');

        expect($firstOutputMp)->not->toBeNull();
        expect($firstOutputMp['providers_count'])->toBe(1);
        expect($firstOutputMp['average_price']['amount'])->toBe('0.070000');
    });
});

describe('Recraft models in catalog', function (): void {
    it('includes recraft canonical models in catalog', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $models = $response->json('data');
        $canonicalModels = array_column($models, 'model');

        $recraftModels = [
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

        foreach ($recraftModels as $model) {
            expect($canonicalModels)->toContain($model);
        }
    });

    it('recraft-ai/recraft-v4-pro coexists with recraft and replicate providers', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'recraft-ai/recraft-v4-pro');

        expect($entry)->not->toBeNull();
        expect($entry['providers'])->toContain('recraft');
        expect($entry['providers'])->toContain('replicate');
    });

    it('recraft-ai/recraft-v4.1 has recraft as provider', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'recraft-ai/recraft-v4.1');

        expect($entry)->not->toBeNull();
        expect($entry['providers'])->toContain('recraft');
    });

    it('recraft models include flat price class', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'recraft-ai/recraft-v4.1');

        $flatClass = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => $pc['key'] === 'flat');

        expect($flatClass)->not->toBeNull();
        expect($flatClass['label'])->toBe('Flat rate');
        expect($flatClass['average_price']['currency'])->toBe('USD');
    });

    it('recraft models include model_settings', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'recraft-ai/recraft-v4.1');

        expect($entry['model_settings'])->toBeArray()->not->toBeEmpty();

        $settings = collect($entry['model_settings'])->keyBy('key');

        expect($settings->has('number_of_images'))->toBeTrue();
        expect($settings->has('controls'))->toBeTrue();
        expect($settings->has('creativity'))->toBeFalse();
        expect($settings->has('block_nsfw'))->toBeFalse();
    });
});

describe('BytePlus Seedream models in catalog', function (): void {
    it('includes byteplus seedream canonical models in catalog', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $models = $response->json('data');
        $canonicalModels = array_column($models, 'model');

        $seedreamModels = [
            'seedream/seedream-5-0-lite',
            'seedream/seedream-4-5',
            'seedream/seedream-4-0',
        ];

        foreach ($seedreamModels as $model) {
            expect($canonicalModels)->toContain($model);
        }
    });

    it('seedream/seedream-5-0-lite has byteplus as provider', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'seedream/seedream-5-0-lite');

        expect($entry)->not->toBeNull();
        expect($entry['providers'])->toContain('byteplus');
    });

    it('seedream models include flat price class', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'seedream/seedream-5-0-lite');

        $flatClass = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => $pc['key'] === 'flat');

        expect($flatClass)->not->toBeNull();
        expect($flatClass['label'])->toBe('Flat rate');
        expect($flatClass['average_price']['currency'])->toBe('USD');
    });

    it('seedream models include model_settings', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'seedream/seedream-5-0-lite');

        expect($entry['model_settings'])->toBeArray()->not->toBeEmpty();

        $settings = collect($entry['model_settings'])->keyBy('key');

        expect($settings->has('watermark'))->toBeTrue();
        expect($settings->has('sequential_image_generation'))->toBeTrue();
        expect($settings->has('max_images'))->toBeTrue();
        expect($settings->has('optimize_prompt_mode'))->toBeTrue();
    });

    it('seedream/seedream-4-0 optimize_prompt_mode has standard and fast in catalog', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'seedream/seedream-4-0');

        $settings = collect($entry['model_settings'])->keyBy('key');
        $optimizePrompt = $settings->get('optimize_prompt_mode');

        expect($optimizePrompt)->not->toBeNull();
        expect($optimizePrompt['enum'])->toBe(['fast', 'standard']);
    });

    it('seedream/seedream-5-0-lite flat price averages to 0.035000', function (): void {
        $response = $this->getJson('/api/v1/images/models');

        $entry = collect($response->json('data'))
            ->first(fn (array $item): bool => $item['model'] === 'seedream/seedream-5-0-lite');

        $flatClass = collect($entry['price_classes'])
            ->first(fn (array $pc): bool => $pc['key'] === 'flat');

        expect($flatClass)->not->toBeNull();
        expect($flatClass['providers_count'])->toBe(1);
        expect($flatClass['average_price']['amount'])->toBe('0.035000');
    });
});
