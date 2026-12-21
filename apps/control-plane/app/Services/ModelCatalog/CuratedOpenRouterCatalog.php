<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use App\Models\LlmModel;
use App\Services\ModelCatalog\Data\OpenRouterModelCatalogFetch;
use App\Services\ModelCatalog\Exceptions\ModelCatalogSyncException;

final class CuratedOpenRouterCatalog
{
    private const array RATE_KEYS = [
        'prompt', 'completion', 'input_cache_read', 'input_cache_write', 'input_cache_write_1h',
    ];

    public function curate(array $source, OpenRouterModelCatalogFetch $fetch, callable $fetchEndpoints): OpenRouterModelCatalogFetch
    {
        $curated = $this->normalize($source);
        $entries = [];
        $seen = [];
        $matched = 0;

        foreach ($fetch->entries as $raw) {
            if (! is_array($raw) || ! is_string($raw['id'] ?? null) || $raw['id'] === '' || isset($seen[$raw['id']])) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            unset($raw['catalog_metadata']);
            $id = $raw['id'];
            $seen[$id] = true;
            $output = $raw['architecture']['output_modalities'] ?? null;

            if (! is_array($output) || ! array_is_list($output)) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            if ($id === LlmModel::SYSTEM_SUMMARY_MODEL || (in_array('decisions', $output, true) && ! in_array('text', $output, true))) {
                $entries[] = $raw;

                continue;
            }

            if (! isset($curated[$id]) || ! in_array('text', $output, true)) {
                continue;
            }

            $entry = $curated[$id];
            $only = $entry['metadata']['routing_only'];

            if ($only !== []) {
                $raw = $this->withEndpointCapabilities($raw, $only, $fetchEndpoints($id));

                if ($raw === null) {
                    continue;
                }
            }

            $raw['name'] = $entry['name'];
            $raw['description'] = $entry['description'];
            $raw['catalog_metadata'] = $entry['metadata'];
            $entries[] = $raw;
            $matched++;
        }

        if ($matched === 0) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return new OpenRouterModelCatalogFetch($entries, $fetch->capturedAt);
    }

    private function normalize(array $source): array
    {
        $revision = $source['revision'] ?? null;
        $rows = $source['entries'] ?? null;

        if (! is_string($revision) || ! preg_match('/\A[0-9a-f]{40}\z/', $revision) || ! is_array($rows) || ! array_is_list($rows) || $rows === []) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        $entries = [];

        foreach ($rows as $item) {
            if (! is_array($item) || ($item['inference_provider'] ?? null) !== 'openrouter') {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            $id = $item['model_id'] ?? null;
            $name = $item['name'] ?? null;
            $description = $item['description']['it'] ?? $item['description']['en'] ?? null;
            $openWeights = $item['metadata']['open_weights'] ?? null;

            if (! is_string($id) || ! preg_match('#\A[a-z0-9_.-]+/[a-z0-9_.-]+\z#i', $id)
                || strlen($id) > 128 || isset($entries[$id]) || ! is_string($name) || trim($name) === ''
                || strlen($name) > 255 || ! is_string($description) || trim($description) === '' || strlen($description) > 8192) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            $entries[$id] = [
                'name' => $name,
                'description' => $description,
                'metadata' => [
                    'revision' => $revision,
                    'routing_only' => $this->routingOnly($item['routing']['only'] ?? null),
                    'open_weights' => is_bool($openWeights) ? $openWeights : null,
                    'rates_per_million' => $this->rates($item['pricing'] ?? null),
                ],
            ];
        }

        return $entries;
    }

    private function routingOnly(mixed $value): array
    {
        if (! is_string($value) || strlen($value) > 4096) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        if (trim($value) === '') {
            return [];
        }

        $slugs = array_map(trim(...), explode(',', $value));

        foreach ($slugs as $slug) {
            if (! preg_match('#\A[a-z0-9-]+(?:/[a-z0-9-]+)*\z#', $slug)) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }
        }

        return array_values(array_unique($slugs));
    }

    private function rates(mixed $value): array
    {
        if (! is_array($value) || ($value !== [] && (! array_key_exists('prompt', $value) || ! array_key_exists('completion', $value)))) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        $result = [];

        foreach ($value as $key => $rate) {
            if (! in_array($key, self::RATE_KEYS, true) || (! is_int($rate) && ! is_float($rate)) || ! is_finite((float) $rate) || $rate < 0 || $rate > 1e9) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            $result[$key] = $this->decimal($rate);
        }

        return $result;
    }

    private function decimal(float|int $number): string
    {
        if ($number == 0) {
            return '0';
        }

        $serialized = json_encode($number, JSON_THROW_ON_ERROR);
        [$coefficient, $exponent] = array_pad(explode('e', $serialized), 2, '0');
        [$integral, $fraction] = array_pad(explode('.', $coefficient), 2, '');
        $digits = $integral.$fraction;
        $point = strlen($integral) + (int) $exponent;

        if ($point <= 0) {
            return '0.'.str_repeat('0', -$point).rtrim($digits, '0');
        }

        if ($point >= strlen($digits)) {
            return str_pad($digits, $point, '0');
        }

        return rtrim(rtrim(substr($digits, 0, $point).'.'.substr($digits, $point), '0'), '.');
    }

    private function withEndpointCapabilities(array $raw, array $only, array $endpoints): ?array
    {
        $contexts = [];
        $outputs = [];
        $parameters = null;

        foreach ($endpoints as $endpoint) {
            if (! is_array($endpoint) || ! is_string($endpoint['tag'] ?? null)) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            $tag = $endpoint['tag'];

            if (! self::matchesRoutingOnly($tag, $only, $endpoint['service_tier'] ?? null)) {
                continue;
            }

            $contexts[] = $this->positiveLimit($endpoint['context_length'] ?? null);
            $outputs[] = $this->positiveLimit($endpoint['max_completion_tokens'] ?? null);
            $supported = $endpoint['supported_parameters'] ?? [];
            if (! is_array($supported) || ! array_is_list($supported) || array_filter($supported, is_string(...)) !== $supported) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            $parameters = $parameters === null ? $supported : array_values(array_intersect($parameters, $supported));
        }

        if ($contexts === []) {
            return null;
        }

        $raw['context_length'] = in_array(null, $contexts, true) ? null : min($contexts);
        $raw['top_provider']['max_completion_tokens'] = in_array(null, $outputs, true) ? null : min($outputs);
        $raw['supported_parameters'] = $parameters;
        $raw['default_parameters'] = null;

        if (! in_array('reasoning', $parameters ?? [], true)) {
            $raw['reasoning'] = null;
        }

        return $raw;
    }

    public static function matchesRoutingOnly(string $tag, array $only, mixed $tier): bool
    {
        if (in_array($tag, $only, true)) {
            return true;
        }

        $suffix = substr($tag, (int) strrpos($tag, '/') + 1);
        if (($tier !== null && $tier !== '' && $tier !== 'standard' && $tier !== 'priority')
            || in_array($suffix, ['flex', 'fast', 'ultrafast', 'turbo'], true)) {
            return false;
        }

        foreach ($only as $allowed) {
            if (str_starts_with($tag, $allowed.'/')) {
                return true;
            }
        }

        return false;
    }

    private function positiveLimit(mixed $value): ?int
    {
        return is_int($value) && $value > 0 ? $value : null;
    }
}
