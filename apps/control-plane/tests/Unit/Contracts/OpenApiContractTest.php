<?php

declare(strict_types=1);

use Symfony\Component\Yaml\Yaml;
use Tests\Support\OpenApiContractPath;

function openApiDocument(string $copy): array
{
    return Yaml::parseFile(OpenApiContractPath::resolve($copy));
}

function openApiLocalRefs(mixed $node, array &$refs = []): array
{
    if (is_array($node)) {
        foreach ($node as $key => $value) {
            if ($key === '$ref' && is_string($value) && str_starts_with($value, '#/')) {
                $refs[] = $value;
            }

            openApiLocalRefs($value, $refs);
        }
    }

    return $refs;
}

function openApiResolve(array $document, string $ref): bool
{
    $segments = explode('/', substr($ref, 2));
    $current = $document;

    foreach ($segments as $segment) {
        $segment = str_replace(['~1', '~0'], ['/', '~'], $segment);

        if (! is_array($current) || ! array_key_exists($segment, $current)) {
            return false;
        }

        $current = $current[$segment];
    }

    return true;
}

describe('OpenAPI contract', function (): void {
    it('documents completion numeric page selection in both copies', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $parameters = collect($document['paths']['/workspaces/{workspace_id}/chats/{chat_id}/completions']['get']['parameters']);
            $page = $parameters->firstWhere('name', 'page');
            $perPage = $parameters->firstWhere('name', 'per_page');

            expect($parameters->where('name', 'page'))->toHaveCount(1)
                ->and($page['in'])->toBe('query')
                ->and($page['required'])->toBeFalse()
                ->and($page['schema'])->toBe(['type' => 'integer', 'minimum' => 1, 'default' => 1])
                ->and($perPage['schema'])->toBe(['type' => 'integer', 'minimum' => 1, 'maximum' => 100, 'default' => 15]);
        }
    });

    it('parses both copies and resolves every local reference', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);

            expect($document)->toBeArray();

            $refs = openApiLocalRefs($document);

            expect($refs)->not->toBeEmpty();

            foreach (array_unique($refs) as $ref) {
                expect(openApiResolve($document, $ref))->toBeTrue("Unresolved reference {$ref} in {$copy}");
            }
        }
    });

    it('requires a non-null expiry on generation acceptance and status records', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);

            $accepted = $document['components']['schemas']['ImageGenerationAcceptedRecord'];
            $status = $document['components']['schemas']['ImageGenerationStatusRecord'];

            expect($accepted['required'])->toContain('expires_at');
            expect($accepted['properties']['expires_at']['type'])->toBe('string');

            expect($status['required'])->toContain('expires_at');
            expect($status['properties']['expires_at']['type'])->toBe('string');
        }
    });

    it('keeps the acceptance and status records aligned across copies', function (): void {
        $docs = openApiDocument('docs');
        $contracts = openApiDocument('contracts');

        expect($contracts['components']['schemas']['ImageGenerationAcceptedRecord'])
            ->toEqual($docs['components']['schemas']['ImageGenerationAcceptedRecord']);

        foreach (['ImageGenerationAcceptedRecord', 'ImageGenerationStatusRecord'] as $schema) {
            expect($contracts['components']['schemas'][$schema]['properties']['expires_at'])
                ->toEqual($docs['components']['schemas'][$schema]['properties']['expires_at']);
        }
    });

    it('documents the uniform webhook rate limit', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);

            $responses = $document['paths']['/webhooks/providers/{provider}']['post']['responses'];

            expect($responses)->toHaveKey('429');
            expect($responses['429']['$ref'])->toBe('#/components/responses/TooManyRequestsError');
        }
    });

    it('never exposes internal storage descriptors in the file schema', function (): void {
        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);

            $properties = $document['components']['schemas']['ImageGenerationStatusRecord']['properties']['files']['items']['properties'];

            expect(array_keys($properties))->toBe(['artifact_id', 'mime_type', 'size', 'download_url']);
        }
    });

    it('documents the openrouter model metadata on the combined llm entry', function (): void {
        $document = openApiDocument('contracts');
        $properties = $document['components']['schemas']['LlmModelEntry']['properties'];

        foreach (['display_name', 'description', 'canonical_slug', 'hugging_face_id', 'context_length', 'max_completion_tokens', 'pricing', 'architecture', 'supported_parameters', 'default_parameters', 'reasoning', 'knowledge_cutoff', 'upstream_expiration_date', 'alias_target', 'is_moderated', 'synced_at'] as $property) {
            expect($properties)->toHaveKey($property);
        }

        expect($properties)
            ->not->toHaveKey('upstream_payload_hash')
            ->not->toHaveKey('last_seen_at')
            ->not->toHaveKey('upstream_available');

        $pricing = $document['components']['schemas']['OpenRouterPricing'];

        expect($pricing['additionalProperties']['oneOf'])
            ->toContain(['type' => 'string'])
            ->toContain(['type' => 'object']);
    });

    it('keeps reported problems optional and exclusive to the wiki operation resource', function (): void {
        $wikiPath = dirname(OpenApiContractPath::resolve('contracts')).'/wiki.json';
        $wiki = json_decode(file_get_contents($wikiPath) ?: '', true, 512, JSON_THROW_ON_ERROR);
        $wikiOperation = $wiki['$defs']['WikiOperation'];
        $wikiProblem = $wiki['$defs']['ReportedProblem'];

        expect($wikiOperation['required'])->not->toContain('reported_problems')
            ->and($wikiOperation['properties']['reported_problems']['type'])->toBe('array')
            ->and($wikiOperation['properties']['reported_problems']['items']['$ref'])->toBe('#/$defs/ReportedProblem')
            ->and($wikiProblem['required'])->toBe(['file_id', 'message'])
            ->and($wikiProblem['properties']['message']['minLength'])->toBe(1)
            ->and($wikiProblem['properties']['message']['maxLength'])->toBe(2000)
            ->and($wikiProblem['properties']['message']['pattern'])->toBe('^[^\\u0000]+$')
            ->and($wiki['$defs']['WikiOperationEvent']['properties'])->not->toHaveKey('reported_problems')
            ->and($wiki['$defs']['PhaseResult']['properties'])->not->toHaveKey('reported_problems');

        foreach (['docs', 'contracts'] as $copy) {
            $document = openApiDocument($copy);
            $schemas = $document['components']['schemas'];

            expect($schemas['WikiOperation']['required'])->not->toContain('reported_problems')
                ->and($schemas['WikiOperation']['properties']['reported_problems']['items']['$ref'])->toBe('#/components/schemas/ReportedProblem')
                ->and($schemas['ReportedProblem']['required'])->toBe(['file_id', 'message'])
                ->and($schemas['ReportedProblem']['properties']['message']['minLength'])->toBe(1)
                ->and($schemas['ReportedProblem']['properties']['message']['maxLength'])->toBe(2000)
                ->and($schemas['ReportedProblem']['properties']['message']['pattern'])->toBe('^[^\\u0000]+$')
                ->and($schemas['WikiOperationEvent']['properties'])->not->toHaveKey('reported_problems')
                ->and($schemas['PhaseResult']['properties'])->not->toHaveKey('reported_problems')
                ->and($schemas['PhaseResult']['properties'])->not->toHaveKey('message')
                ->and($schemas['FileOutcome']['properties'])->not->toHaveKey('message')
                ->and($schemas['FileOutcome']['properties'])->not->toHaveKey('error_message');
        }
    });
});
