<?php

declare(strict_types=1);

use App\Services\AI\Exceptions\DuplicateModelCodeException;
use App\Services\AI\ProviderRegistry;
use App\Services\AI\Providers\Replicate\ReplicateProviderDriver;
use App\Services\AI\Providers\Vertex\VertexProviderDriver;
use Illuminate\Http\Client\Factory;

describe('Vertex model registration', function (): void {
    it('registers Vertex provider with distinct model codes without collision', function (): void {
        $replicate = new ReplicateProviderDriver(app(Factory::class));
        $vertex = new VertexProviderDriver(app(Factory::class));

        $replicateCodes = array_keys($replicate->models());
        $vertexCodes = array_keys($vertex->models());

        $overlap = array_intersect($replicateCodes, $vertexCodes);
        expect($overlap)->toBeEmpty('Model codes must not overlap between Replicate and Vertex providers.');

        expect($replicateCodes)->toContain('replicate/google/nano-banana-2');
        expect($replicateCodes)->toContain('replicate/google/nano-banana-pro');
        expect($vertexCodes)->toContain('vertex/google/nano-banana-2');
        expect($vertexCodes)->toContain('vertex/google/nano-banana-pro');
    });

    it('boots without duplicate model code exception', function (): void {
        $replicate = new ReplicateProviderDriver(app(Factory::class));
        $vertex = new VertexProviderDriver(app(Factory::class));

        $registry = new ProviderRegistry([$replicate, $vertex]);

        expect(fn () => $registry->assertUniqueModelCodes())->not->toThrow(DuplicateModelCodeException::class);
    });

    it('resolves vertex/google/nano-banana-2 to Vertex provider', function (): void {
        $vertex = new VertexProviderDriver(app(Factory::class));
        $registry = new ProviderRegistry([$vertex]);
        $registry->boot();

        $pair = $registry->resolveModel('vertex/google/nano-banana-2');

        expect($pair->providerDriver->key())->toBe('vertex');
        expect($pair->modelDriver::model())->toBe('vertex/google/nano-banana-2');
        expect($pair->modelDriver::provider())->toBe('vertex');
    });

    it('resolves vertex/google/nano-banana-pro to Vertex provider', function (): void {
        $vertex = new VertexProviderDriver(app(Factory::class));
        $registry = new ProviderRegistry([$vertex]);
        $registry->boot();

        $pair = $registry->resolveModel('vertex/google/nano-banana-pro');

        expect($pair->providerDriver->key())->toBe('vertex');
        expect($pair->modelDriver::model())->toBe('vertex/google/nano-banana-pro');
    });

    it('resolves replicate/google/nano-banana-2 to replicate provider', function (): void {
        $replicate = new ReplicateProviderDriver(app(Factory::class));
        $vertex = new VertexProviderDriver(app(Factory::class));
        $registry = new ProviderRegistry([$replicate, $vertex]);
        $registry->boot();

        $pair = $registry->resolveModel('replicate/google/nano-banana-2');

        expect($pair->providerDriver->key())->toBe('replicate');
        expect($pair->modelDriver::model())->toBe('replicate/google/nano-banana-2');
    });
});
