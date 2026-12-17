<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use App\Services\ModelCatalog\Data\ModelCatalogEntry;
use App\Services\ModelCatalog\Data\ModelCatalogSnapshot;
use App\Services\ModelCatalog\Data\OpenRouterModelCatalogFetch;
use App\Services\ModelCatalog\Exceptions\ModelCatalogSyncException;
use Carbon\CarbonImmutable;
use Carbon\Exceptions\InvalidFormatException;

final class ModelCatalogSnapshotFactory
{
    public function create(OpenRouterModelCatalogFetch $fetch): ModelCatalogSnapshot
    {
        $entries = [];
        $seen = [];

        foreach ($fetch->entries as $raw) {
            if (! is_array($raw)) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            $id = $this->requireString($raw, 'id');

            if (isset($seen[$id])) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            $seen[$id] = true;

            $name = $this->requireString($raw, 'name');
            $created = $this->requireCreated($raw);
            $architecture = $this->requireArchitecture($raw);

            if (! $this->supportsCatalogOutput($architecture['output_modalities'])) {
                continue;
            }

            $entries[] = $this->map($id, $name, $created, $architecture, $raw);
        }

        if ($entries === []) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return new ModelCatalogSnapshot($entries, $fetch->capturedAt);
    }

    /**
     * @param  array<string, mixed>  $raw
     * @param  array<string, mixed>  $architecture
     */
    private function map(string $id, string $name, int $created, array $architecture, array $raw): ModelCatalogEntry
    {
        $provider = str_contains($id, '/') ? explode('/', $id, 2)[0] : $id;
        $releasedAt = CarbonImmutable::createFromTimestampUTC($created);
        $topProvider = $raw['top_provider'] ?? null;

        if ($topProvider !== null && ! is_array($topProvider)) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        $metadata = [
            'id' => $id,
            'provider' => $provider,
            'display_name' => $name,
            'released_at' => $releasedAt->toIso8601String(),
            'description' => $this->optionalString($raw, 'description'),
            'canonical_slug' => $this->optionalString($raw, 'canonical_slug'),
            'hugging_face_id' => $this->optionalString($raw, 'hugging_face_id'),
            'context_length' => $this->optionalInt($raw, 'context_length'),
            'max_completion_tokens' => is_array($topProvider) ? $this->optionalInt($topProvider, 'max_completion_tokens') : null,
            'pricing' => $this->optionalArray($raw, 'pricing'),
            'catalog_metadata' => $this->optionalArray($raw, 'catalog_metadata'),
            'architecture' => $architecture,
            'supported_parameters' => $this->optionalStringList($raw, 'supported_parameters'),
            'default_parameters' => $this->optionalArray($raw, 'default_parameters'),
            'reasoning' => $this->optionalArray($raw, 'reasoning'),
            'knowledge_cutoff' => $this->optionalDate($raw, 'knowledge_cutoff'),
            'upstream_expiration_date' => $this->optionalDate($raw, 'expiration_date'),
            'alias_target' => $this->optionalArray($raw, 'alias_target'),
            'is_moderated' => is_array($topProvider) ? $this->optionalBool($topProvider, 'is_moderated') : null,
        ];

        return new ModelCatalogEntry(
            id: $metadata['id'],
            provider: $metadata['provider'],
            displayName: $metadata['display_name'],
            releasedAt: $releasedAt,
            description: $metadata['description'],
            canonicalSlug: $metadata['canonical_slug'],
            huggingFaceId: $metadata['hugging_face_id'],
            contextLength: $metadata['context_length'],
            maxCompletionTokens: $metadata['max_completion_tokens'],
            pricing: $metadata['pricing'],
            architecture: $metadata['architecture'],
            supportedParameters: $metadata['supported_parameters'],
            defaultParameters: $metadata['default_parameters'],
            reasoning: $metadata['reasoning'],
            knowledgeCutoff: $metadata['knowledge_cutoff'],
            upstreamExpirationDate: $metadata['upstream_expiration_date'],
            aliasTarget: $metadata['alias_target'],
            isModerated: $metadata['is_moderated'],
            payloadHash: $this->payloadHash($metadata),
            catalogMetadata: $metadata['catalog_metadata'],
        );
    }

    /**
     * @param  array<string, mixed>  $raw
     */
    private function requireString(array $raw, string $key): string
    {
        $value = $raw[$key] ?? null;

        if (! is_string($value) || $value === '') {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return $value;
    }

    /**
     * @param  array<string, mixed>  $raw
     */
    private function requireCreated(array $raw): int
    {
        $value = $raw['created'] ?? null;

        if (! is_int($value) || $value <= 0) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return $value;
    }

    private function supportsCatalogOutput(array $modalities): bool
    {
        return in_array('text', $modalities, true)
            || in_array('decisions', $modalities, true);
    }

    /**
     * @param  array<string, mixed>  $raw
     * @return array<string, mixed>
     */
    private function requireArchitecture(array $raw): array
    {
        $architecture = $raw['architecture'] ?? null;

        if (! is_array($architecture) || ! $this->isStringList($architecture['output_modalities'] ?? null)) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return $architecture;
    }

    /**
     * @param  array<string, mixed>  $raw
     */
    private function optionalString(array $raw, string $key): ?string
    {
        $value = $raw[$key] ?? null;

        if ($value === null) {
            return null;
        }

        if (! is_string($value)) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return $value;
    }

    /**
     * @param  array<string, mixed>  $raw
     */
    private function optionalInt(array $raw, string $key): ?int
    {
        $value = $raw[$key] ?? null;

        if ($value === null) {
            return null;
        }

        if (! is_int($value)) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return $value;
    }

    /**
     * @param  array<string, mixed>  $raw
     */
    private function optionalBool(array $raw, string $key): ?bool
    {
        $value = $raw[$key] ?? null;

        if ($value === null) {
            return null;
        }

        if (! is_bool($value)) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return $value;
    }

    /**
     * @param  array<string, mixed>  $raw
     * @return array<string, mixed>|null
     */
    private function optionalArray(array $raw, string $key): ?array
    {
        $value = $raw[$key] ?? null;

        if ($value === null) {
            return null;
        }

        if (! is_array($value)) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return $value;
    }

    /**
     * @param  array<string, mixed>  $raw
     * @return list<string>|null
     */
    private function optionalStringList(array $raw, string $key): ?array
    {
        $value = $raw[$key] ?? null;

        if ($value === null) {
            return null;
        }

        if (! is_array($value)) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        if ($value === []) {
            return [];
        }

        if (! $this->isStringList($value)) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return array_values($value);
    }

    /**
     * @param  array<string, mixed>  $raw
     */
    private function optionalDate(array $raw, string $key): ?string
    {
        $value = $raw[$key] ?? null;

        if ($value === null) {
            return null;
        }

        if (! is_string($value) || $value === '') {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        foreach (['Y-m-d', 'Y-m'] as $format) {
            try {
                $parsed = CarbonImmutable::createFromFormat('!'.$format, $value);
            } catch (InvalidFormatException) {
                continue;
            }

            if ($parsed !== false && $parsed->format($format) === $value) {
                return $parsed->toDateString();
            }
        }

        return null;
    }

    private function isStringList(mixed $value): bool
    {
        if (! is_array($value) || $value === [] || ! array_is_list($value)) {
            return false;
        }

        foreach ($value as $item) {
            if (! is_string($item) || $item === '') {
                return false;
            }
        }

        return true;
    }

    /**
     * @param  array<string, mixed>  $metadata
     */
    private function payloadHash(array $metadata): string
    {
        return hash('sha256', json_encode($this->normalized($metadata), JSON_THROW_ON_ERROR));
    }

    /**
     * @param  array<array-key, mixed>  $value
     * @return array<array-key, mixed>
     */
    private function normalized(array $value): array
    {
        ksort($value);

        foreach ($value as $key => $item) {
            if (is_array($item)) {
                $value[$key] = $this->normalized($item);
            }
        }

        return $value;
    }
}
