<?php

declare(strict_types=1);

namespace App\Services\FakeFilesystem;

use Illuminate\Support\Facades\Http;
use RuntimeException;

final class FakeFilesystemClient
{
    public function __construct(
        private readonly ?string $apiUrl,
        private readonly int $timeout = 30,
    ) {}

    public static function fromConfig(): self
    {
        $config = config('envai.fake_filesystem', []);

        return new self(
            is_array($config) ? (isset($config['api_url']) ? (string) $config['api_url'] : null) : null,
            is_array($config) ? (int) ($config['http_timeout'] ?? 30) : 30,
        );
    }

    public function configured(): bool
    {
        return $this->apiUrl !== null && $this->apiUrl !== '';
    }

    public function mkdir(string $workspaceId, string $dir): void
    {
        $this->command('mkdir', [
            'path' => "/workspaces/{$workspaceId}/{$dir}",
            'parents' => true,
        ]);
    }

    public function writeFile(string $workspaceId, string $path, string $content): void
    {
        $this->command('write_file', [
            'path' => "/workspaces/{$workspaceId}/{$path}",
            'content_text' => $content,
            'overwrite' => true,
        ]);
    }

    private function command(string $command, array $payload): void
    {
        $response = Http::baseUrl($this->apiUrl)
            ->acceptJson()
            ->asJson()
            ->timeout($this->timeout)
            ->post("/v1/filesystem/commands/{$command}", $payload);

        $response->throw();

        $body = $response->json();
        $error = is_array($body) && isset($body['response']) && is_string($body['response'])
            ? trim($body['response'])
            : '';

        if ($error !== '') {
            throw new RuntimeException(sprintf('Fake filesystem command "%s" failed: %s', $command, $error));
        }
    }
}
