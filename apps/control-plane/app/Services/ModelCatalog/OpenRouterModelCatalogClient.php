<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use App\Services\ModelCatalog\Data\OpenRouterModelCatalogFetch;
use App\Services\ModelCatalog\Exceptions\ModelCatalogSyncException;
use Carbon\CarbonImmutable;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Response;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Sleep;

final class OpenRouterModelCatalogClient
{
    public function __construct(
        private readonly ?string $apiKey,
        private readonly string $baseUrl,
        private readonly int $connectTimeoutSeconds,
        private readonly int $timeoutSeconds,
        private readonly int $maxAttempts,
        private readonly int $retryDelayMilliseconds,
        private readonly int $maxRetryAfterSeconds,
        private readonly int $pageSize,
        private readonly int $maxPages,
    ) {}

    public static function fromConfig(): self
    {
        return new self(
            config('services.openrouter.api_key'),
            (string) config('services.openrouter.base_url', 'https://openrouter.ai/api/v1'),
            (int) config('envai.model_catalog.connect_timeout_seconds', 30),
            (int) config('envai.model_catalog.timeout_seconds', 30),
            (int) config('envai.model_catalog.max_attempts', 3),
            (int) config('envai.model_catalog.retry_delay_milliseconds', 1000),
            (int) config('envai.model_catalog.max_retry_after_seconds', 30),
            (int) config('envai.model_catalog.page_size', 500),
            (int) config('envai.model_catalog.max_pages', 50),
        );
    }

    public function fetch(): OpenRouterModelCatalogFetch
    {
        if ($this->apiKey === null || $this->apiKey === '') {
            throw ModelCatalogSyncException::notConfigured();
        }

        $entries = [];
        $totalCount = null;
        $offset = 0;
        $pages = 0;

        while (true) {
            $pages++;

            if ($pages > $this->maxPages) {
                throw ModelCatalogSyncException::incompletePagination();
            }

            $page = $this->fetchPage($offset);

            foreach ($page['data'] as $entry) {
                $entries[] = $entry;
            }

            $totalCount ??= $page['total_count'];
            $offset = $this->nextOffset($page['links'], $offset);

            if ($offset === null) {
                break;
            }
        }

        if ($totalCount !== null && count($entries) !== $totalCount) {
            throw ModelCatalogSyncException::incompletePagination();
        }

        return new OpenRouterModelCatalogFetch($entries, CarbonImmutable::now());
    }

    /**
     * @return array{data: list<mixed>, total_count: int|null, links: mixed}
     */
    private function fetchPage(int $offset): array
    {
        $body = $this->send($offset)->json();

        if (
            ! is_array($body)
            || ! isset($body['data'])
            || ! is_array($body['data'])
            || ! array_is_list($body['data'])
        ) {
            throw ModelCatalogSyncException::malformedResponse();
        }

        $totalCount = $body['total_count'] ?? null;

        if ($totalCount !== null && ! is_int($totalCount)) {
            throw ModelCatalogSyncException::malformedResponse();
        }

        return [
            'data' => $body['data'],
            'total_count' => $totalCount,
            'links' => $body['links'] ?? null,
        ];
    }

    private function nextOffset(mixed $links, int $offset): ?int
    {
        if ($links === null) {
            return null;
        }

        if (! is_array($links)) {
            throw ModelCatalogSyncException::malformedResponse();
        }

        $next = $links['next'] ?? null;

        if ($next === null) {
            return null;
        }

        if (! is_string($next) || $next === '') {
            throw ModelCatalogSyncException::malformedResponse();
        }

        $query = [];

        parse_str((string) parse_url($next, PHP_URL_QUERY), $query);

        $nextOffset = $query['offset'] ?? null;

        if (! is_string($nextOffset) || ! ctype_digit($nextOffset)) {
            throw ModelCatalogSyncException::malformedResponse();
        }

        $resolved = (int) $nextOffset;

        if ($resolved <= $offset) {
            throw ModelCatalogSyncException::incompletePagination();
        }

        return $resolved;
    }

    public function fetchEndpoints(string $modelId): array
    {
        $path = '/models/'.implode('/', array_map(rawurlencode(...), explode('/', $modelId))).'/endpoints';
        $data = $this->request($path)->json('data');

        if (! is_array($data) || ($data['id'] ?? null) !== $modelId
            || ! is_array($data['endpoints'] ?? null) || ! array_is_list($data['endpoints'])
            || count($data['endpoints']) > 256) {
            throw ModelCatalogSyncException::malformedResponse();
        }

        return $data['endpoints'];
    }

    private function send(int $offset): Response
    {
        return $this->request('/models/user', ['limit' => $this->pageSize, 'offset' => $offset, 'output_modalities' => 'all']);
    }

    private function request(string $path, array $query = []): Response
    {
        $attempt = 0;

        while (true) {
            $attempt++;

            try {
                $response = Http::baseUrl($this->baseUrl)
                    ->withToken((string) $this->apiKey)
                    ->withHeaders([
                        'HTTP-Referer' => 'https://envai.it',
                        'X-OpenRouter-Title' => 'envai',
                    ])
                    ->acceptJson()
                    ->connectTimeout($this->connectTimeoutSeconds)
                    ->timeout($this->timeoutSeconds)
                    ->withOptions(['allow_redirects' => false])
                    ->get($path, $query);
            } catch (ConnectionException) {
                if ($attempt >= $this->maxAttempts) {
                    throw ModelCatalogSyncException::connectionFailed();
                }

                $this->wait($this->retryDelayMilliseconds);

                continue;
            }

            if ($response->successful()) {
                return $response;
            }

            $retryable = $response->status() === 429 || $response->serverError();

            if (! $retryable || $attempt >= $this->maxAttempts) {
                throw ModelCatalogSyncException::requestFailed($response->status());
            }

            $this->wait($this->retryAfterMilliseconds($response));
        }
    }

    private function retryAfterMilliseconds(Response $response): int
    {
        $retryAfter = trim((string) $response->header('Retry-After'));

        if ($retryAfter !== '' && ctype_digit($retryAfter) && (int) $retryAfter > 0) {
            return min((int) $retryAfter, $this->maxRetryAfterSeconds) * 1000;
        }

        return $this->retryDelayMilliseconds;
    }

    private function wait(int $milliseconds): void
    {
        if ($milliseconds <= 0) {
            return;
        }

        Sleep::usleep($milliseconds * 1000);
    }
}
