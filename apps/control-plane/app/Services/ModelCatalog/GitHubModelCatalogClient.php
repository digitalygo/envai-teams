<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use App\Services\ModelCatalog\Exceptions\ModelCatalogSyncException;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Support\Facades\Http;
use JsonException;

final class GitHubModelCatalogClient
{
    private const int MAX_TREE_BYTES = 2_097_152;

    private const int MAX_FILE_BYTES = 262_144;

    private const int MAX_FILES = 64;

    public function __construct(
        private readonly string $repository,
        private readonly string $ref,
    ) {}

    public static function fromConfig(): self
    {
        return new self(
            (string) config('envai.model_catalog.repository'),
            (string) config('envai.model_catalog.ref'),
        );
    }

    public function fetch(): array
    {
        $repository = $this->repositoryPath();
        $api = 'https://api.github.com/repos/'.$repository;
        $commit = $this->read($api.'/commits/'.rawurlencode($this->ref), self::MAX_FILE_BYTES);
        $revision = $this->sha($commit['sha'] ?? null);
        $treeSha = $this->sha($commit['commit']['tree']['sha'] ?? null);

        $tree = $this->read($api.'/git/trees/'.$treeSha.'?recursive=1', self::MAX_TREE_BYTES);

        if (($tree['sha'] ?? null) !== $treeSha || ($tree['truncated'] ?? null) !== false ||
            ! is_array($tree['tree'] ?? null) || ! array_is_list($tree['tree'])) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        $paths = $this->modelPaths($tree['tree']);
        $entries = [];

        foreach ($paths as $path) {
            $url = 'https://raw.githubusercontent.com/'.$repository.'/'.$revision.'/'.implode('/', array_map(rawurlencode(...), explode('/', $path)));
            $file = $this->read($url, self::MAX_FILE_BYTES);

            if (! array_is_list($file) || $file === [] || count($entries) + count($file) > 1024) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            array_push($entries, ...$file);
        }

        return ['revision' => $revision, 'entries' => $entries];
    }

    private function repositoryPath(): string
    {
        $repository = preg_replace('#\Ahttps://github\.com/#', '', $this->repository);
        $repository = preg_replace('/\.git\z/', '', (string) $repository);

        if (! preg_match('#\A[a-z0-9][a-z0-9-]{0,38}/[a-z0-9_-][a-z0-9_.-]{0,99}\z#i', (string) $repository)
            || ! preg_match('#\A[a-z0-9][a-z0-9._/-]{0,127}\z#i', $this->ref)
            || str_contains($this->ref, '..')) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return (string) $repository;
    }

    private function sha(mixed $value): string
    {
        if (! is_string($value) || ! preg_match('/\A[0-9a-f]{40}\z/', $value)) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return $value;
    }

    private function modelPaths(array $tree): array
    {
        $paths = [];

        foreach ($tree as $entry) {
            if (! is_array($entry) || ! is_string($entry['path'] ?? null)) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            $path = $entry['path'];

            if (! preg_match('#\Aopenrouter/(?:[a-z0-9][a-z0-9_-]{0,63}/)?models\.json\z#', $path)) {
                continue;
            }

            if (($entry['type'] ?? null) !== 'blob' || ! in_array($entry['mode'] ?? null, ['100644', '100755'], true)
                || ! is_int($entry['size'] ?? null) || $entry['size'] < 2 || $entry['size'] > self::MAX_FILE_BYTES
                || isset($paths[$path])) {
                throw ModelCatalogSyncException::invalidSnapshot();
            }

            $paths[$path] = true;
        }

        if ($paths === [] || count($paths) > self::MAX_FILES) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        $result = array_keys($paths);
        sort($result);

        return $result;
    }

    private function read(string $url, int $limit): array
    {
        try {
            $response = Http::acceptJson()
                ->withUserAgent('EnvaiTeams-ModelCatalog')
                ->connectTimeout(3)
                ->timeout(8)
                ->withOptions(['allow_redirects' => false, 'stream' => true])
                ->get($url);
        } catch (ConnectionException) {
            throw ModelCatalogSyncException::catalogSourceFailed();
        }

        $stream = $response->toPsrResponse()->getBody();

        try {
            if (! $response->successful()) {
                throw ModelCatalogSyncException::catalogSourceFailed();
            }

            $body = '';

            while (! $stream->eof()) {
                $chunk = $stream->read(min(8192, $limit + 1 - strlen($body)));

                if ($chunk === '' && ! $stream->eof()) {
                    throw ModelCatalogSyncException::catalogSourceFailed();
                }

                $body .= $chunk;

                if (strlen($body) > $limit) {
                    throw ModelCatalogSyncException::invalidSnapshot();
                }
            }

            $value = json_decode($body, true, 64, JSON_THROW_ON_ERROR);
        } catch (JsonException) {
            throw ModelCatalogSyncException::invalidSnapshot();
        } finally {
            $stream->close();
        }

        if (! is_array($value)) {
            throw ModelCatalogSyncException::invalidSnapshot();
        }

        return $value;
    }
}
