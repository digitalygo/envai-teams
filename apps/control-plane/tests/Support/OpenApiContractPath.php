<?php

declare(strict_types=1);

namespace Tests\Support;

use RuntimeException;

final class OpenApiContractPath
{
    private const LOCATIONS = [
        'docs' => [
            'monorepo' => 'docs/openapi.yaml',
            'fallback' => '/opt/envai/docs/openapi.yaml',
        ],
        'contracts' => [
            'monorepo' => 'packages/contracts/openapi.yaml',
            'fallback' => '/opt/envai/contracts/openapi.yaml',
        ],
    ];

    public static function resolve(string $copy): string
    {
        return self::locate($copy, dirname(base_path(), 2));
    }

    public static function locate(string $copy, string $monorepoRoot): string
    {
        $location = self::LOCATIONS[$copy] ?? throw new RuntimeException("Unknown OpenAPI contract copy [{$copy}].");

        $candidates = [
            $monorepoRoot.'/'.$location['monorepo'],
            $location['fallback'],
        ];

        foreach ($candidates as $candidate) {
            if (is_file($candidate)) {
                return $candidate;
            }
        }

        throw new RuntimeException(sprintf(
            'OpenAPI contract copy [%s] was not found. Checked: %s',
            $copy,
            implode(', ', $candidates),
        ));
    }
}
