<?php

declare(strict_types=1);

namespace Tests\Support;

use GuzzleHttp\Promise\PromiseInterface;
use Illuminate\Http\Client\Request;
use Illuminate\Support\Facades\Http;
use RuntimeException;

final class FakeFilesystemHttpFake
{
    /** @var array<string, string> */
    private array $files;

    /** @var array<string, true> */
    private array $directories;

    public function __construct(array $files = [], array $directories = [])
    {
        $this->files = $files;
        $this->directories = array_fill_keys($directories, true);

        Http::preventStrayRequests();
        Http::fake($this->handler(...));
    }

    public function assertCommandSent(string $command, ?array $payload = null, int $times = 1): void
    {
        expect($this->matchingRequests($command, $payload))->toHaveCount($times);
    }

    public function assertCommandNotSent(string $command, ?array $payload = null): void
    {
        expect($this->matchingRequests($command, $payload))->toBeEmpty();
    }

    /**
     * @return list<array<string, mixed>>
     */
    public function payloads(string $command): array
    {
        return collect(Http::recorded())
            ->filter(fn (array $pair): bool => str_contains($pair[0]->url(), "/v1/filesystem/commands/{$command}"))
            ->map(fn (array $pair): array => $pair[0]->data())
            ->values()
            ->all();
    }

    private function handler(Request $request): PromiseInterface
    {
        $command = basename((string) parse_url($request->url(), PHP_URL_PATH));
        $payload = $request->data();
        $path = is_string($payload['path'] ?? null) ? $payload['path'] : '';

        return Http::response(match ($command) {
            'ls' => $this->handleList($path),
            'read_file' => $this->handleRead($path),
            'write_file' => $this->handleWrite($path, $payload),
            'mkdir' => $this->handleMkdir($path, $payload),
            'get_file_metadata' => $this->handleMetadata($path),
            'rm' => $this->handleRemove($path, $payload),
            default => throw new RuntimeException(sprintf('Unexpected fake filesystem command "%s".', $command)),
        });
    }

    /**
     * @return array{response: string, truncated: bool}
     */
    private function handleList(string $path): array
    {
        if (isset($this->files[$path])) {
            return $this->error('ls', $path, 'Not a directory');
        }

        if (! $this->isDirectory($path)) {
            return $this->error('ls', $path, 'No such file or directory');
        }

        $prefix = rtrim($path, '/').'/';
        $names = [];

        foreach ($this->files as $filePath => $content) {
            $this->collectName($names, $filePath, $prefix);
        }

        foreach (array_keys($this->directories) as $directoryPath) {
            $this->collectName($names, $directoryPath, $prefix);
        }

        $names = array_keys($names);
        sort($names);

        return ['response' => implode("\n", $names), 'truncated' => false];
    }

    /**
     * @return array{response: string, truncated: bool}
     */
    private function handleRead(string $path): array
    {
        if ($this->isDirectory($path)) {
            return $this->error('read_file', $path, 'Is a directory');
        }

        if (! isset($this->files[$path])) {
            return $this->error('read_file', $path, 'No such file or directory');
        }

        $lines = explode("\n", $this->files[$path]);

        if (count($lines) > 1000) {
            return ['response' => implode("\n", array_slice($lines, 0, 1000)), 'truncated' => true];
        }

        return ['response' => $this->files[$path], 'truncated' => false];
    }

    /**
     * @param  array<string, mixed>  $payload
     * @return array{response: string, truncated: bool}
     */
    private function handleWrite(string $path, array $payload): array
    {
        if ($this->isDirectory($path)) {
            return $this->error('write_file', $path, 'Is a directory');
        }

        if (! $this->isDirectory(dirname($path))) {
            return $this->error('write_file', $path, 'No such file or directory');
        }

        $overwrite = is_bool($payload['overwrite'] ?? null) ? $payload['overwrite'] : false;
        $content = is_string($payload['content_text'] ?? null) ? $payload['content_text'] : '';

        if (isset($this->files[$path]) && ! $overwrite) {
            return $this->error('write_file', $path, 'File exists');
        }

        if ($content === '') {
            return $this->error('write_file', $path, 'empty content');
        }

        $this->files[$path] = $content;

        return ['response' => '', 'truncated' => false];
    }

    /**
     * @param  array<string, mixed>  $payload
     * @return array{response: string, truncated: bool}
     */
    private function handleMkdir(string $path, array $payload): array
    {
        if (isset($this->files[$path])) {
            return $this->error('mkdir', $path, 'Not a directory');
        }

        if ($this->isDirectory($path)) {
            return ['response' => 'ok', 'truncated' => false];
        }

        if (($payload['parents'] ?? false) === true) {
            $create = [];
            $current = $path;

            while (! $this->isDirectory($current)) {
                if (isset($this->files[$current])) {
                    return $this->error('mkdir', $current, 'Not a directory');
                }

                $create[] = $current;
                $current = dirname($current);
            }

            foreach (array_reverse($create) as $directory) {
                $this->directories[$directory] = true;
            }

            return ['response' => 'ok', 'truncated' => false];
        }

        if (! $this->isDirectory(dirname($path))) {
            return $this->error('mkdir', $path, 'No such file or directory');
        }

        $this->directories[$path] = true;

        return ['response' => 'ok', 'truncated' => false];
    }

    /**
     * @return array{response: string, truncated: bool}
     */
    private function handleMetadata(string $path): array
    {
        if (isset($this->files[$path])) {
            return [
                'response' => sprintf(
                    "  File: %s\n  Size: %d\t Type: file\n  MIME: text/plain\n  Created: %s\n  Modified: %s",
                    $path,
                    strlen($this->files[$path]),
                    self::MODIFIED_AT,
                    self::MODIFIED_AT,
                ),
                'truncated' => false,
            ];
        }

        if ($this->isDirectory($path)) {
            return [
                'response' => sprintf(
                    "  File: %s\n  Size: 0\t Type: directory\n  MIME: application/octet-stream\n  Created: %s\n  Modified: %s",
                    $path,
                    self::MODIFIED_AT,
                    self::MODIFIED_AT,
                ),
                'truncated' => false,
            ];
        }

        return $this->error('get_file_metadata', $path, 'No such file or directory');
    }

    /**
     * @param  array<string, mixed>  $payload
     * @return array{response: string, truncated: bool}
     */
    private function handleRemove(string $path, array $payload): array
    {
        if (isset($this->files[$path])) {
            unset($this->files[$path]);

            return ['response' => 'ok', 'truncated' => false];
        }

        if ($this->isDirectory($path)) {
            if (($payload['recursive'] ?? false) !== true) {
                return $this->error('rm', $path, 'Is a directory');
            }

            $prefix = rtrim($path, '/').'/';
            $this->directories = array_filter(
                $this->directories,
                fn (bool $_, string $directory): bool => $directory !== $path && ! str_starts_with($directory, $prefix),
                ARRAY_FILTER_USE_BOTH,
            );
            $this->files = array_filter(
                $this->files,
                fn (string $filePath): bool => ! str_starts_with($filePath, $prefix),
                ARRAY_FILTER_USE_KEY,
            );

            return ['response' => 'ok', 'truncated' => false];
        }

        return $this->error('rm', $path, 'No such file or directory');
    }

    private function isDirectory(string $path): bool
    {
        if ($path === '/') {
            return true;
        }

        if (isset($this->files[$path])) {
            return false;
        }

        return isset($this->directories[$path]);
    }

    /**
     * @param  array<string, true>  $names
     */
    private function collectName(array &$names, string $path, string $prefix): void
    {
        if (! str_starts_with($path, $prefix) || $path === $prefix) {
            return;
        }

        $rest = substr($path, strlen($prefix));

        if (str_contains($rest, '/')) {
            $names[substr($rest, 0, strpos($rest, '/'))] = true;
        } else {
            $names[$rest] = true;
        }
    }

    /**
     * @return array{response: string, truncated: bool}
     */
    private function error(string $command, string $path, string $message): array
    {
        return ['response' => sprintf('%s: %s: %s', $command, $path, $message), 'truncated' => false];
    }

    /**
     * @return list<array{0: Request, 1: PromiseInterface}>
     */
    private function matchingRequests(string $command, ?array $payload): array
    {
        return collect(Http::recorded())
            ->filter(function (array $pair) use ($command, $payload): bool {
                $request = $pair[0];

                if (! str_contains($request->url(), "/v1/filesystem/commands/{$command}")) {
                    return false;
                }

                return $payload === null || $request->data() === $payload;
            })
            ->values()
            ->all();
    }

    private const MODIFIED_AT = '2026-08-17 14:01:00';
}
