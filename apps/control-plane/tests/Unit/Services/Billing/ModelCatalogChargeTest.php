<?php

declare(strict_types=1);

use App\Services\Billing\ModelCatalogCharge;

it('separates cache duration from total writes and rounds the full charge once', function (): void {
    $tariff = [
        'source' => ModelCatalogCharge::SOURCE,
        'unit' => 'per_million_tokens',
        'rates' => [
            'prompt' => '1',
            'completion' => '3',
            'input_cache_read' => '0.1',
            'input_cache_write' => '1.25',
            'input_cache_write_1h' => '2',
        ],
    ];

    $amount = ModelCatalogCharge::amount($tariff, [
        'input_tokens' => 10,
        'output_tokens' => 2,
        'cached_read_tokens' => 2,
        'cached_write_tokens' => 3,
        'cached_write_1h_tokens' => 1,
    ]);

    expect($amount?->toDecimalString())->toBe('0.000015700000');
});

it('does not reprice malformed evidence or an unpriced cache token class', function (array $units): void {
    $tariff = [
        'source' => ModelCatalogCharge::SOURCE,
        'unit' => 'per_million_tokens',
        'rates' => ['prompt' => '1', 'completion' => '3'],
    ];

    expect(ModelCatalogCharge::amount($tariff, $units))->toBeNull();
})->with([
    [['input_tokens' => 10, 'output_tokens' => 2, 'cached_read_tokens' => 11, 'cached_write_tokens' => 0]],
    [['input_tokens' => 10, 'output_tokens' => 2, 'cached_read_tokens' => 1, 'cached_write_tokens' => 0]],
    [['input_tokens' => 10, 'output_tokens' => 2, 'cached_read_tokens' => 0, 'cached_write_tokens' => 0, 'cached_write_1h_tokens' => 1]],
    [['input_tokens' => -10, 'output_tokens' => 2, 'cached_read_tokens' => 0, 'cached_write_tokens' => 0]],
]);

it('ignores undisclosed optional tariffs if the associated count is explicitly zero', function (): void {
    $amount = ModelCatalogCharge::amount([
        'source' => ModelCatalogCharge::SOURCE,
        'unit' => 'per_million_tokens',
        'rates' => ['prompt' => '1', 'completion' => '3'],
    ], ['input_tokens' => 10, 'output_tokens' => 2, 'cached_read_tokens' => 0, 'cached_write_tokens' => 0]);

    expect($amount?->toDecimalString())->toBe('0.000016000000');
});
