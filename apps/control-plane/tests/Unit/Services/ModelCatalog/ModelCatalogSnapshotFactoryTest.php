<?php

declare(strict_types=1);

use App\Services\ModelCatalog\Data\OpenRouterModelCatalogFetch;
use App\Services\ModelCatalog\Exceptions\ModelCatalogSyncException;
use App\Services\ModelCatalog\ModelCatalogSnapshotFactory;
use Carbon\CarbonImmutable;

function modelCatalogSnapshotFactory(): ModelCatalogSnapshotFactory
{
    return new ModelCatalogSnapshotFactory;
}

function rawOpenRouterEntry(array $overrides = []): array
{
    return array_merge([
        'id' => 'vendor/model',
        'canonical_slug' => 'vendor/model-2026',
        'hugging_face_id' => null,
        'name' => 'Vendor Model',
        'created' => 1_700_000_000,
        'description' => 'A catalog model.',
        'context_length' => 128_000,
        'architecture' => [
            'modality' => 'text->text',
            'input_modalities' => ['text'],
            'output_modalities' => ['text'],
        ],
        'pricing' => ['prompt' => '0.000001', 'completion' => '0.000002'],
        'top_provider' => ['max_completion_tokens' => 4096, 'is_moderated' => false],
        'supported_parameters' => ['temperature'],
        'default_parameters' => ['temperature' => 0.7],
        'reasoning' => ['mandatory' => false],
        'knowledge_cutoff' => '2024-06-30',
        'expiration_date' => '2026-12-31',
        'alias_target' => ['name' => 'Alias', 'slug' => 'vendor/model-2026'],
    ], $overrides);
}

function openRouterCatalogFetch(array $entries, ?CarbonImmutable $capturedAt = null): OpenRouterModelCatalogFetch
{
    return new OpenRouterModelCatalogFetch($entries, $capturedAt ?? CarbonImmutable::now());
}

describe('model catalog snapshot factory', function (): void {
    it('maps a complete upstream entry with exact pricing strings', function (): void {
        $entry = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry([
                'pricing' => [
                    'prompt' => '0.000003',
                    'completion' => '0.000015',
                    'overrides' => [['prompt' => '0.000001']],
                ],
            ]),
        ]))->entries[0];

        expect($entry->id)->toBe('vendor/model')
            ->and($entry->provider)->toBe('vendor')
            ->and($entry->displayName)->toBe('Vendor Model')
            ->and($entry->releasedAt->getTimestamp())->toBe(1_700_000_000)
            ->and($entry->releasedAt->getTimezone()->getName())->toBe('+00:00')
            ->and($entry->description)->toBe('A catalog model.')
            ->and($entry->canonicalSlug)->toBe('vendor/model-2026')
            ->and($entry->huggingFaceId)->toBeNull()
            ->and($entry->contextLength)->toBe(128_000)
            ->and($entry->maxCompletionTokens)->toBe(4096)
            ->and($entry->pricing['prompt'])->toBe('0.000003')
            ->and($entry->pricing['completion'])->toBe('0.000015')
            ->and($entry->pricing['overrides'][0]['prompt'])->toBe('0.000001')
            ->and($entry->architecture['output_modalities'])->toBe(['text'])
            ->and($entry->supportedParameters)->toBe(['temperature'])
            ->and($entry->defaultParameters)->toBe(['temperature' => 0.7])
            ->and($entry->reasoning)->toBe(['mandatory' => false])
            ->and($entry->knowledgeCutoff)->toBe('2024-06-30')
            ->and($entry->upstreamExpirationDate)->toBe('2026-12-31')
            ->and($entry->aliasTarget)->toBe(['name' => 'Alias', 'slug' => 'vendor/model-2026'])
            ->and($entry->isModerated)->toBeFalse()
            ->and($entry->payloadHash)->toHaveLength(64);
    });

    it('derives the provider from the id when the id has no namespace', function (): void {
        $entry = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry(['id' => 'bare-model']),
        ]))->entries[0];

        expect($entry->provider)->toBe('bare-model');
    });

    it('keeps chat and decisions models and excludes other outputs', function (): void {
        $snapshot = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry(['id' => 'vendor/text']),
            rawOpenRouterEntry(['id' => 'vendor/vision', 'architecture' => ['output_modalities' => ['text', 'image']]]),
            rawOpenRouterEntry(['id' => 'vendor/audio-only', 'architecture' => ['output_modalities' => ['audio']]]),
            rawOpenRouterEntry(['id' => 'vendor/image-only', 'architecture' => ['output_modalities' => ['image']]]),
            rawOpenRouterEntry(['id' => 'vendor/image-and-text', 'architecture' => ['output_modalities' => ['image', 'text']]]),
            rawOpenRouterEntry([
                'id' => 'openai/gpt-6-luna-decisions',
                'architecture' => [
                    'output_modalities' => ['decisions'],
                    'input_modalities' => ['text', 'image'],
                ],
            ]),
        ]));

        expect($snapshot->ids())->toBe([
            'vendor/text',
            'vendor/vision',
            'vendor/image-and-text',
            'openai/gpt-6-luna-decisions',
        ])
            ->and($snapshot->count())->toBe(4)
            ->and($snapshot->entries[3]->architecture)->toBe([
                'output_modalities' => ['decisions'],
                'input_modalities' => ['text', 'image'],
            ]);
    });

    it('builds a snapshot from a decisions only catalog', function (): void {
        $entry = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry([
                'id' => 'openai/gpt-6-luna-decisions',
                'architecture' => [
                    'output_modalities' => ['decisions'],
                    'input_modalities' => ['text', 'image'],
                ],
                'context_length' => 1_050_000,
                'pricing' => ['prompt' => '0.0000001', 'completion' => '0'],
                'top_provider' => ['max_completion_tokens' => 945_000],
            ]),
        ]))->entries[0];

        expect($entry->id)->toBe('openai/gpt-6-luna-decisions')
            ->and($entry->architecture['output_modalities'])->toBe(['decisions'])
            ->and($entry->contextLength)->toBe(1_050_000)
            ->and($entry->maxCompletionTokens)->toBe(945_000)
            ->and($entry->pricing)->toBe(['prompt' => '0.0000001', 'completion' => '0']);
    });

    it('clears missing optional metadata', function (): void {
        $entry = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry([
                'canonical_slug' => null,
                'hugging_face_id' => null,
                'description' => null,
                'context_length' => null,
                'pricing' => null,
                'supported_parameters' => null,
                'default_parameters' => null,
                'reasoning' => null,
                'knowledge_cutoff' => null,
                'expiration_date' => null,
                'alias_target' => null,
                'top_provider' => null,
            ]),
        ]))->entries[0];

        expect($entry->canonicalSlug)->toBeNull()
            ->and($entry->huggingFaceId)->toBeNull()
            ->and($entry->description)->toBeNull()
            ->and($entry->contextLength)->toBeNull()
            ->and($entry->maxCompletionTokens)->toBeNull()
            ->and($entry->isModerated)->toBeNull()
            ->and($entry->pricing)->toBeNull()
            ->and($entry->supportedParameters)->toBeNull()
            ->and($entry->defaultParameters)->toBeNull()
            ->and($entry->reasoning)->toBeNull()
            ->and($entry->knowledgeCutoff)->toBeNull()
            ->and($entry->upstreamExpirationDate)->toBeNull()
            ->and($entry->aliasTarget)->toBeNull();
    });

    it('accepts an empty supported parameters collection as an empty list', function (): void {
        $entry = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry(['supported_parameters' => []]),
        ]))->entries[0];

        expect($entry->supportedParameters)->toBe([]);
    });

    it('clears provider flags that are absent from the top provider object', function (): void {
        $entry = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry(['top_provider' => ['max_completion_tokens' => 4096]]),
        ]))->entries[0];

        expect($entry->maxCompletionTokens)->toBe(4096)
            ->and($entry->isModerated)->toBeNull();
    });

    it('normalizes monthly knowledge cutoffs and rejects unparseable dates', function (): void {
        $snapshot = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry(['id' => 'vendor/monthly', 'knowledge_cutoff' => '2021-09']),
            rawOpenRouterEntry(['id' => 'vendor/broken', 'knowledge_cutoff' => 'sometime', 'expiration_date' => '2024-06-31']),
        ]));

        expect($snapshot->entries[0]->knowledgeCutoff)->toBe('2021-09-01')
            ->and($snapshot->entries[1]->knowledgeCutoff)->toBeNull()
            ->and($snapshot->entries[1]->upstreamExpirationDate)->toBeNull();
    });

    it('computes a deterministic payload hash across key order and null presence', function (): void {
        $ordered = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry(['pricing' => ['prompt' => '0.000001', 'completion' => '0.000002']]),
        ]))->entries[0];

        $reordered = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry(['pricing' => ['completion' => '0.000002', 'prompt' => '0.000001']]),
        ]))->entries[0];

        $explicitNull = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry(['description' => null, 'hugging_face_id' => null]),
        ]))->entries[0];

        $withoutDescription = rawOpenRouterEntry();
        unset($withoutDescription['description']);

        $absent = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([$withoutDescription]))->entries[0];

        $changed = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([
            rawOpenRouterEntry(['description' => 'Changed.']),
        ]))->entries[0];

        expect($reordered->payloadHash)->toBe($ordered->payloadHash)
            ->and($explicitNull->payloadHash)->toBe($absent->payloadHash)
            ->and($changed->payloadHash)->not->toBe($ordered->payloadHash);
    });

    it('keeps the fetch capture time on the snapshot', function (): void {
        $capturedAt = CarbonImmutable::parse('2026-09-24 10:00:00');

        $snapshot = modelCatalogSnapshotFactory()->create(openRouterCatalogFetch([rawOpenRouterEntry()], $capturedAt));

        expect($snapshot->capturedAt)->toBe($capturedAt);
    });

    it('rejects invalid snapshots', function (mixed $entries): void {
        expect(fn () => modelCatalogSnapshotFactory()->create(openRouterCatalogFetch($entries)))
            ->toThrow(ModelCatalogSyncException::class, 'snapshot is invalid');
    })->with([
        'missing id' => [[array_diff_key(rawOpenRouterEntry(), ['id' => null])]],
        'empty id' => [[rawOpenRouterEntry(['id' => ''])]],
        'missing name' => [[array_diff_key(rawOpenRouterEntry(), ['name' => null])]],
        'missing created' => [[array_diff_key(rawOpenRouterEntry(), ['created' => null])]],
        'float created' => [[rawOpenRouterEntry(['created' => 1_700_000_000.5])]],
        'missing architecture' => [[array_diff_key(rawOpenRouterEntry(), ['architecture' => null])]],
        'missing output modalities' => [[rawOpenRouterEntry(['architecture' => ['modality' => 'text->text']])]],
        'empty output modalities' => [[rawOpenRouterEntry(['architecture' => ['output_modalities' => []]])]],
        'non string output modality' => [[rawOpenRouterEntry(['architecture' => ['output_modalities' => [1]]])]],
        'duplicate ids' => [[rawOpenRouterEntry(), rawOpenRouterEntry()]],
        'only non text outputs' => [[rawOpenRouterEntry(['architecture' => ['output_modalities' => ['audio']]])]],
        'scalar entry' => [['not-an-entry']],
        'non string description' => [[rawOpenRouterEntry(['description' => ['nested']])]],
        'non object pricing' => [[rawOpenRouterEntry(['pricing' => 'free'])]],
        'non object top provider' => [[rawOpenRouterEntry(['top_provider' => 'top'])]],
        'non integer context length' => [[rawOpenRouterEntry(['context_length' => '128000'])]],
        'non list supported parameters' => [[rawOpenRouterEntry(['supported_parameters' => 'temperature'])]],
        'associative supported parameters' => [[rawOpenRouterEntry(['supported_parameters' => ['temperature' => true]])]],
        'mixed supported parameter types' => [[rawOpenRouterEntry(['supported_parameters' => ['temperature', 1]])]],
        'blank supported parameter name' => [[rawOpenRouterEntry(['supported_parameters' => ['']])]],
        'non boolean moderation flag' => [[rawOpenRouterEntry(['top_provider' => ['is_moderated' => 'no']])]],
        'non string knowledge cutoff' => [[rawOpenRouterEntry(['knowledge_cutoff' => 20240630])]],
        'empty catalog' => [[]],
    ]);
});
