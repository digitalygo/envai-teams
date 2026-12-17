<?php

declare(strict_types=1);

use App\Services\ModelCatalog\CuratedOpenRouterCatalog;
use App\Services\ModelCatalog\Data\OpenRouterModelCatalogFetch;
use App\Services\ModelCatalog\Exceptions\ModelCatalogSyncException;
use Carbon\CarbonImmutable;

function curatedModelFixture(string $only = '', array $rates = ['prompt' => 0.3, 'completion' => 1.2]): array
{
    return ['model_id' => 'vendor/model', 'inference_provider' => 'openrouter', 'name' => 'Curated model',
        'description' => ['it' => 'Descrizione'], 'routing' => ['only' => $only], 'pricing' => $rates,
        'metadata' => ['open_weights' => true]];
}

function curatedUpstreamFixture(): OpenRouterModelCatalogFetch
{
    return new OpenRouterModelCatalogFetch([
        ['id' => 'vendor/model', 'context_length' => 120_000, 'architecture' => ['output_modalities' => ['text']],
            'supported_parameters' => ['tools', 'reasoning', 'temperature'], 'reasoning' => ['supports' => true]],
        ['id' => 'vendor/unlisted', 'architecture' => ['output_modalities' => ['text']]],
        ['id' => 'openai/gpt-6-luna-decisions', 'architecture' => ['output_modalities' => ['decisions']]],
        ['id' => 'scaledown/summarize', 'architecture' => ['output_modalities' => ['text']]],
    ], CarbonImmutable::now());
}

it('keeps only listed chat models plus internal exceptions and preserves per-million decimal rates', function (): void {
    $out = (new CuratedOpenRouterCatalog)->curate(
        ['revision' => str_repeat('a', 40), 'entries' => [curatedModelFixture(rates: ['prompt' => 3e-7, 'completion' => 1.2])]],
        curatedUpstreamFixture(),
        fn () => throw new RuntimeException('An empty allowlist does not fetch endpoint limits.'),
    );

    expect(array_column($out->entries, 'id'))->toBe(['vendor/model', 'openai/gpt-6-luna-decisions', 'scaledown/summarize'])
        ->and($out->entries[0]['catalog_metadata']['routing_only'])->toBe([])
        ->and($out->entries[0]['catalog_metadata']['open_weights'])->toBeTrue()
        ->and($out->entries[0]['catalog_metadata']['rates_per_million'])->toBe(['prompt' => '0.0000003', 'completion' => '1.2'])
        ->and($out->entries[0]['description'])->toBe('Descrizione')
        ->and($out->entries[2])->not->toHaveKey('catalog_metadata');
});

it('derives restricted capabilities only from the allowed endpoints and rejects an empty intersection', function (): void {
    $source = ['revision' => str_repeat('a', 40), 'entries' => [curatedModelFixture(' lab , other/fp8 , lab ')]];
    $curator = new CuratedOpenRouterCatalog;
    $out = $curator->curate($source, curatedUpstreamFixture(), fn () => [
        ['tag' => 'lab', 'context_length' => 120_000, 'max_completion_tokens' => 40_000, 'supported_parameters' => ['tools', 'reasoning']],
        ['tag' => 'other/fp8/us', 'context_length' => 80_000, 'max_completion_tokens' => 10_000, 'supported_parameters' => ['tools']],
        ['tag' => 'lab/flex', 'service_tier' => 'flex', 'context_length' => 16_000, 'supported_parameters' => []],
        ['tag' => 'unlisted', 'context_length' => 4_000, 'supported_parameters' => []],
    ]);

    expect($out->entries[0]['catalog_metadata']['routing_only'])->toBe(['lab', 'other/fp8'])
        ->and($out->entries[0]['context_length'])->toBe(80_000)
        ->and($out->entries[0]['top_provider']['max_completion_tokens'])->toBe(10_000)
        ->and($out->entries[0]['supported_parameters'])->toBe(['tools'])
        ->and($out->entries[0]['reasoning'])->toBeNull();

    expect(fn () => $curator->curate($source, curatedUpstreamFixture(), fn () => []))
        ->toThrow(ModelCatalogSyncException::class);
});

it('rejects duplicate IDs, malformed routing, string prices and incomplete token prices before processing upstream', function (array $rows): void {
    expect(fn () => (new CuratedOpenRouterCatalog)->curate(
        ['revision' => str_repeat('a', 40), 'entries' => $rows],
        curatedUpstreamFixture(),
        fn () => throw new RuntimeException('Invalid files must not be used.'),
    ))->toThrow(ModelCatalogSyncException::class);
})->with([
    'duplicates' => [[curatedModelFixture(), curatedModelFixture()]],
    'empty CSV segment' => [[curatedModelFixture('lab,,other')]],
    'string price' => [[curatedModelFixture(rates: ['prompt' => '0.3', 'completion' => 1.2])]],
    'input only' => [[curatedModelFixture(rates: ['prompt' => 0.3])]],
]);

it('preserves a closed-weight flag and does not infer weights from missing or invalid values', function (array $metadata, ?bool $expected): void {
    $source = ['revision' => str_repeat('a', 40), 'entries' => [array_replace(curatedModelFixture(), ['metadata' => $metadata])]];
    $out = (new CuratedOpenRouterCatalog)->curate($source, curatedUpstreamFixture(), fn () => []);

    expect($out->entries[0]['catalog_metadata']['open_weights'])->toBe($expected);
})->with([
    'closed' => [['open_weights' => false], false],
    'missing' => [[], null],
    'invalid' => [['open_weights' => 'yes'], null],
]);
