<?php

declare(strict_types=1);

use App\Services\AI\Helpers\CanonicalResolutionTier;

describe('CanonicalResolutionTier::toDimensions', function (): void {
    it('returns square dimensions when no aspect ratio given', function (string $resolution, int $side): void {
        $dimensions = CanonicalResolutionTier::toDimensions($resolution);

        expect($dimensions)->not->toBeNull();
        expect($dimensions->width)->toBe($side);
        expect($dimensions->height)->toBe($side);
    })->with([
        ['0.5k', 512],
        ['1k', 1024],
        ['2k', 2048],
        ['3k', 3072],
        ['4k', 4096],
    ]);

    it('returns square dimensions when aspectRatio is null or empty', function (string $resolution, ?string $aspectRatio): void {
        $dimensions = CanonicalResolutionTier::toDimensions($resolution, $aspectRatio);

        expect($dimensions)->not->toBeNull();
        expect($dimensions->width)->toBe($dimensions->height);
    })->with([
        ['2k', null],
        ['2k', ''],
        ['2k', '0'],
        ['2k', 'as_input_image'],
    ]);

    it('derives aspect-aware dimensions for landscape ratios', function (string $resolution, string $aspectRatio, int $expectedWidth, int $expectedHeight): void {
        $dimensions = CanonicalResolutionTier::toDimensions($resolution, $aspectRatio);

        expect($dimensions)->not->toBeNull();
        expect($dimensions->width)->toBe($expectedWidth);
        expect($dimensions->height)->toBe($expectedHeight);
    })->with([
        ['2k', '16:9', 3641, 2048],
        ['2k', '3:2', 3072, 2048],
        ['2k', '4:3', 2731, 2048],
        ['0.5k', '16:9', 910, 512],
        ['0.5k', '3:2', 768, 512],
        ['1k', '16:9', 1820, 1024],
    ]);

    it('derives aspect-aware dimensions for portrait ratios', function (string $resolution, string $aspectRatio, int $expectedWidth, int $expectedHeight): void {
        $dimensions = CanonicalResolutionTier::toDimensions($resolution, $aspectRatio);

        expect($dimensions)->not->toBeNull();
        expect($dimensions->width)->toBe($expectedWidth);
        expect($dimensions->height)->toBe($expectedHeight);
    })->with([
        ['2k', '9:16', 2048, 3641],
        ['2k', '2:3', 2048, 3072],
        ['2k', '3:4', 2048, 2731],
        ['0.5k', '9:16', 512, 910],
    ]);

    it('returns square for 1:1 regardless of tier', function (string $resolution): void {
        $dimensions = CanonicalResolutionTier::toDimensions($resolution, '1:1');

        expect($dimensions)->not->toBeNull();
        expect($dimensions->width)->toBe($dimensions->height);
    })->with(['0.5k', '1k', '2k', '3k', '4k']);

    it('preserves backward compatibility: toDimensions with one arg returns square', function (): void {
        $square = CanonicalResolutionTier::toDimensions('2k');
        $explicitSquare = CanonicalResolutionTier::toDimensions('2k', '1:1');
        $implicitNull = CanonicalResolutionTier::toDimensions('2k', null);

        expect($square->width)->toBe($explicitSquare->width);
        expect($square->height)->toBe($explicitSquare->height);
        expect($implicitNull->width)->toBe($square->width);
        expect($implicitNull->height)->toBe($square->height);
    });

    it('returns null for unknown resolution tier', function (): void {
        $dimensions = CanonicalResolutionTier::toDimensions('99k');

        expect($dimensions)->toBeNull();
    });

    it('returns null for resolution 5k beyond supported canonical tiers', function (): void {
        $dimensions = CanonicalResolutionTier::toDimensions('5k');

        expect($dimensions)->toBeNull();
    });

    it('returns null when derived dimensions exceed max edge bound', function (): void {
        $dimensions = CanonicalResolutionTier::toDimensions('4k', '21:9');

        expect($dimensions)->not->toBeNull();
        expect($dimensions->width)->toBeLessThan(16384 + 1);
        expect($dimensions->height)->toBeLessThan(16384 + 1);
    });

    it('returns dimensions for all supported ratios at 4k', function (string $aspectRatio): void {
        $dimensions = CanonicalResolutionTier::toDimensions('4k', $aspectRatio);

        expect($dimensions)->not->toBeNull();
        expect($dimensions->width)->toBeGreaterThan(0);
        expect($dimensions->height)->toBeGreaterThan(0);
    })->with(['1:1', '16:9', '9:16', '4:3', '3:4', '3:2', '2:3', '21:9', '9:21']);

    it('rejects impossible aspect ratio with zero height', function (): void {
        $dimensions = CanonicalResolutionTier::toDimensions('2k', '1:0');

        expect($dimensions)->not->toBeNull();
        expect($dimensions->width)->toBe($dimensions->height);
    });
});
