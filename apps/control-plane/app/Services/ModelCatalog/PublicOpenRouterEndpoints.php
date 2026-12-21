<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;

final class PublicOpenRouterEndpoints
{
    /** @param list<string>|null $only */
    public function forModel(string $id, ?array $only): ?array
    {
        $entries = Cache::remember('model-public-openrouter-endpoints:v1:'.hash('sha256', $id), 120, fn () => [
            'endpoints' => $this->fetch($id),
        ])['endpoints'];

        if ($entries === null || $only === null || $only === []) {
            return $entries;
        }

        return array_values(array_filter($entries, fn (array $endpoint): bool => CuratedOpenRouterCatalog::matchesRoutingOnly(
            $endpoint['tag'], $only, $endpoint['service_tier'],
        )));
    }

    private function fetch(string $id): ?array
    {
        if (! preg_match('#\A[a-z0-9][a-z0-9_.-]*/[a-z0-9][a-z0-9_.-]*\z#i', $id) || strlen($id) > 128) {
            return null;
        }

        $path = implode('/', array_map(rawurlencode(...), explode('/', $id)));

        try {
            // Public inventory only. Never forward a project or OpenRouter credential.
            $response = Http::acceptJson()
                ->connectTimeout(2)
                ->timeout(4)
                ->withOptions(['allow_redirects' => false])
                ->get('https://openrouter.ai/api/v1/models/'.$path.'/endpoints');
        } catch (ConnectionException) {
            return null;
        }

        if (! $response->successful()) {
            return null;
        }

        $data = $response->json('data');
        $rows = $data['endpoints'] ?? null;
        if (($data['id'] ?? null) !== $id || ! is_array($rows) || ! array_is_list($rows) || count($rows) > 256) {
            return null;
        }

        $entries = [];
        foreach ($rows as $row) {
            $tag = $row['tag'] ?? null;
            $name = $row['name'] ?? null;
            $provider = $row['provider_name'] ?? null;
            if (! is_string($tag) || strlen($tag) > 160 || ! preg_match('#\A[a-z0-9-]+(?:/[a-z0-9-]+)*\z#', $tag)
                || ! is_string($name) || ! is_string($provider) || trim($name) === '' || trim($provider) === ''
                || strlen($name) > 255 || strlen($provider) > 160) {
                continue;
            }

            $entries[$tag] = [
                'tag' => $tag,
                'name' => $name,
                'provider_name' => $provider,
                'service_tier' => is_string($row['service_tier'] ?? null) ? $row['service_tier'] : null,
                'latency_p50_seconds' => $this->metric($row['latency_last_30m']['p50'] ?? null),
                'throughput_p50_tokens_per_second' => $this->metric($row['throughput_last_30m']['p50'] ?? null),
                'uptime_percentage' => $this->metric($row['uptime_last_30m'] ?? null, 100),
            ];
        }

        if ($rows !== [] && $entries === []) {
            return null;
        }

        ksort($entries);

        return array_values($entries);
    }

    private function metric(mixed $value, float $max = 1e6): ?float
    {
        return (is_int($value) || is_float($value)) && is_finite((float) $value) && $value >= 0 && $value <= $max
            ? (float) $value
            : null;
    }
}
