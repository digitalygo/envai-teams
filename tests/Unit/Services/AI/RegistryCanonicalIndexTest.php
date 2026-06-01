<?php

declare(strict_types=1);

use App\Services\AI\Base\AbstractModelDriver;
use App\Services\AI\Exceptions\UnknownModelException;
use App\Services\AI\ProviderRegistry;

describe('ProviderRegistry canonical index', function (): void {
    it('builds canonical index alongside concrete map', function (): void {
        $registry = app(ProviderRegistry::class);
        $registry->boot();

        $canonical = $registry->getCanonicalIndex();

        expect($canonical)->toHaveKey('google/nano-banana-2');
        expect($canonical)->toHaveKey('google/nano-banana-pro');
        expect($canonical)->toHaveKey('flux/flux-2-pro');
        expect($canonical)->toHaveKey('flux/flux-schnell');
    });

    it('lists multiple concrete candidates for shared canonical model', function (): void {
        $registry = app(ProviderRegistry::class);
        $candidates = $registry->getCandidates('google/nano-banana-2');

        expect($candidates)->toBeArray();
        expect($candidates)->toContain('replicate/google/nano-banana-2');
        expect($candidates)->toContain('vertex/google/nano-banana-2');
        expect($candidates)->toContain('fal/google/nano-banana-2');
        expect($candidates)->toContain('fal/google/nano-banana-2-edit');
    });

    it('throws on unknown canonical model', function (): void {
        $registry = app(ProviderRegistry::class);

        $registry->getCandidates('nonexistent/model');
    })->throws(UnknownModelException::class);

    it('resolves concrete model correctly', function (): void {
        $registry = app(ProviderRegistry::class);
        $pair = $registry->resolveConcrete('replicate/google/nano-banana-2');

        expect($pair->providerDriver->key())->toBe('replicate');
        expect($pair->modelDriver)->toBeInstanceOf(AbstractModelDriver::class);
    });

    it('throws on unknown concrete model', function (): void {
        $registry = app(ProviderRegistry::class);

        $registry->resolveConcrete('nonexistent/concrete');
    })->throws(UnknownModelException::class);
});
