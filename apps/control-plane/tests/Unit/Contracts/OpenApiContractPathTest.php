<?php

declare(strict_types=1);

use Tests\Support\OpenApiContractPath;

describe('OpenAPI contract path resolver', function (): void {
    it('resolves both contract copies to existing files', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            expect(OpenApiContractPath::resolve($copy))->toBeFile();
        }
    });

    it('prefers the monorepo root over the mounted fallback', function (): void {
        $root = sys_get_temp_dir().'/envai-openapi-contract-'.uniqid();

        mkdir($root.'/docs', 0777, true);
        file_put_contents($root.'/docs/openapi.yaml', 'openapi: 3.1.0');

        try {
            expect(OpenApiContractPath::locate('docs', $root))->toBe($root.'/docs/openapi.yaml');
        } finally {
            unlink($root.'/docs/openapi.yaml');
            rmdir($root.'/docs');
            rmdir($root);
        }
    });

    it('rejects an unknown contract copy', function (): void {
        expect(fn () => OpenApiContractPath::locate('unknown', sys_get_temp_dir()))
            ->toThrow(RuntimeException::class, 'Unknown OpenAPI contract copy [unknown].');
    });
});
