<?php

declare(strict_types=1);

namespace App\Services\FakeFilesystem;

use App\Services\FakeFilesystem\Data\FakeFilesystemMetadataData;
use App\Services\FakeFilesystem\Data\FakeFilesystemReadResultData;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemException;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemFailure;
use Carbon\CarbonImmutable;
use DateTimeImmutable;
use Illuminate\Http\Client\ConnectionException;
use Illuminate\Http\Client\Response;
use Illuminate\Support\Facades\Http;

final class FakeFilesystemClient
{
    private const BINARY_CHUNK_BYTES = 65_536;

    private const ENVELOPE_SCAN_LIMIT = 1_048_576;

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

    /**
     * @return list<string>
     */
    public function listDirectory(string $workspaceId, string $path): array
    {
        $envelope = $this->command('ls', [
            'path' => $this->mapPath('ls', $workspaceId, $path),
        ]);

        $this->assertDataResponse('ls', $envelope);

        return $this->parseEntries($envelope['response']);
    }

    /**
     * @return list<string>
     */
    public function listWorkspaceRootForCleanup(string $workspaceId): array
    {
        $path = $this->mapPath('ls', $workspaceId, '/');
        $envelope = $this->command('ls', ['path' => $path]);
        $response = $envelope['response'];

        if ($envelope['truncated']) {
            $this->fail('ls', FakeFilesystemFailure::Truncated);
        }

        if ($response === "ls: cannot access '{$path}': No such file or directory") {
            $this->fail('ls', FakeFilesystemFailure::NotFound);
        }

        if ($response === '') {
            return [];
        }

        $names = explode("\n", $response);

        foreach ($names as $name) {
            if (
                $name === ''
                || trim($name) === ''
                || $name === '.'
                || str_contains($name, '..')
                || str_contains($name, '/')
                || str_contains($name, '\\')
                || preg_match('/[\x00-\x1f\x7f]/', $name) === 1
            ) {
                $this->fail('ls', FakeFilesystemFailure::MalformedResponse);
            }
        }

        if (count($names) !== count(array_unique($names, SORT_STRING))) {
            $this->fail('ls', FakeFilesystemFailure::MalformedResponse);
        }

        return $names;
    }

    public function readFile(string $workspaceId, string $path): FakeFilesystemReadResultData
    {
        $envelope = $this->command('read_file', [
            'path' => $this->mapPath('read_file', $workspaceId, $path),
        ]);

        $this->assertDataResponse('read_file', $envelope);

        return new FakeFilesystemReadResultData($envelope['response'], $envelope['truncated']);
    }

    public function writeFile(string $workspaceId, string $path, string $content, bool $overwrite): void
    {
        $envelope = $this->command('write_file', [
            'path' => $this->mapPath('write_file', $workspaceId, $path),
            'content_text' => $content,
            'overwrite' => $overwrite,
        ]);

        $this->assertMutationResponse('write_file', $envelope);
    }

    public function delete(string $workspaceId, string $path, bool $recursive): void
    {
        $envelope = $this->command('rm', [
            'path' => $this->mapPath('rm', $workspaceId, $path),
            'recursive' => $recursive,
        ]);

        if ($envelope['truncated']) {
            $this->fail('rm', FakeFilesystemFailure::Truncated);
        }

        if ($path === '/' && $recursive && $envelope['response'] === 'managed namespace access denied') {
            $this->fail('rm', FakeFilesystemFailure::ManagedNamespace);
        }

        $this->assertMutationResponse('rm', $envelope);
    }

    public function convertFile(string $workspaceId, string $sourcePath, string $destinationPath, bool $overwrite = false): void
    {
        $envelope = $this->command('convert_file', [
            'source' => $this->mapPath('convert_file', $workspaceId, $sourcePath),
            'destination' => $this->mapPath('convert_file', $workspaceId, $destinationPath),
            'overwrite' => $overwrite,
        ]);

        $this->assertMutationResponse('convert_file', $envelope);
    }

    public function downloadBinary(string $workspaceId, string $path): array
    {
        $absolute = $this->mapPath('download_binary', $workspaceId, $path);

        if (! $this->configured()) {
            $this->fail('download_binary', FakeFilesystemFailure::Unavailable);
        }

        try {
            $response = Http::baseUrl((string) $this->apiUrl)
                ->timeout($this->timeout)
                ->withOptions(['stream' => true])
                ->get('/v1/filesystem/binary', ['path' => $absolute]);
        } catch (ConnectionException $e) {
            throw new FakeFilesystemException(
                sprintf('Fake filesystem command "download_binary" failed: %s', FakeFilesystemFailure::Unavailable->description()),
                FakeFilesystemFailure::Unavailable,
                $e,
            );
        }

        if (! $response->successful()) {
            $this->fail('download_binary', FakeFilesystemFailure::Unavailable);
        }

        $contentType = strtolower((string) $response->header('Content-Type'));

        if ($this->contentLengthExceedsCap($response)) {
            $this->fail('download_binary', FakeFilesystemFailure::Truncated);
        }

        return [
            'content' => $this->readBoundedBinary($contentType, $response),
            'contentType' => $contentType,
        ];
    }

    private function contentLengthExceedsCap(Response $response): bool
    {
        $contentLength = trim((string) $response->header('Content-Length'));

        if ($contentLength === '' || ! ctype_digit($contentLength)) {
            return false;
        }

        return (int) $contentLength > $this->maxBinaryBytes();
    }

    private function readBoundedBinary(string $contentType, Response $response): string
    {
        $stream = $response->toPsrResponse()->getBody();
        $content = '';
        $scanForEnvelope = str_starts_with($contentType, 'application/json');

        while (($chunk = $stream->read(self::BINARY_CHUNK_BYTES)) !== '') {
            $content .= $chunk;

            if ($scanForEnvelope && strlen($content) <= self::ENVELOPE_SCAN_LIMIT && $this->parsesAsEnvelope($content)) {
                $this->classifyBinaryError($content);
            }

            if (strlen($content) > $this->maxBinaryBytes()) {
                $this->fail('download_binary', FakeFilesystemFailure::Truncated);
            }
        }

        return $content;
    }

    public function metadata(string $workspaceId, string $path): FakeFilesystemMetadataData
    {
        $envelope = $this->command('get_file_metadata', [
            'path' => $this->mapPath('get_file_metadata', $workspaceId, $path),
        ]);

        $this->assertDataResponse('get_file_metadata', $envelope);

        return $this->parseMetadata($path, $envelope['response']);
    }

    public function mkdir(string $workspaceId, string $path): void
    {
        if ($path === '/') {
            return;
        }

        $envelope = $this->command('mkdir', [
            'path' => $this->mapPath('mkdir', $workspaceId, $path),
            'parents' => true,
        ]);

        $this->assertMutationResponse('mkdir', $envelope);
    }

    private function mapPath(string $command, string $workspaceId, string $path): string
    {
        if (
            $workspaceId === ''
            || str_contains($workspaceId, '/')
            || str_contains($workspaceId, '\\')
            || str_contains($workspaceId, '.')
        ) {
            $this->fail($command, FakeFilesystemFailure::InvalidPath);
        }

        if (
            ! str_starts_with($path, '/')
            || str_contains($path, '..')
            || str_contains($path, '\\')
            || preg_match('/[\x00-\x1f\x7f]/', $path) === 1
            || str_contains($path, '//')
            || ($path !== '/' && str_ends_with($path, '/'))
        ) {
            $this->fail($command, FakeFilesystemFailure::InvalidPath);
        }

        if ($path === '/') {
            return '/workspaces/'.$workspaceId;
        }

        return '/workspaces/'.$workspaceId.$path;
    }

    /**
     * @return array{response: string, truncated: bool}
     */
    private function command(string $command, array $payload): array
    {
        if (! $this->configured()) {
            $this->fail($command, FakeFilesystemFailure::Unavailable);
        }

        try {
            $response = Http::baseUrl((string) $this->apiUrl)
                ->acceptJson()
                ->asJson()
                ->timeout($this->timeout)
                ->post("/v1/filesystem/commands/{$command}", $payload);
        } catch (ConnectionException $e) {
            throw new FakeFilesystemException(
                sprintf('Fake filesystem command "%s" failed: %s', $command, FakeFilesystemFailure::Unavailable->description()),
                FakeFilesystemFailure::Unavailable,
                $e,
            );
        }

        if (! $response->successful()) {
            $this->fail($command, FakeFilesystemFailure::Unavailable);
        }

        $body = $response->json();

        if (! is_array($body) || ! isset($body['response']) || ! is_string($body['response'])) {
            $this->fail($command, FakeFilesystemFailure::MalformedResponse);
        }

        $truncated = $body['truncated'] ?? false;

        if (! is_bool($truncated)) {
            $this->fail($command, FakeFilesystemFailure::MalformedResponse);
        }

        return ['response' => $body['response'], 'truncated' => $truncated];
    }

    /**
     * @param  array{response: string, truncated: bool}  $envelope
     */
    private function assertDataResponse(string $command, array $envelope): void
    {
        $this->assertNoVfsError($command, $envelope['response']);
    }

    /**
     * @param  array{response: string, truncated: bool}  $envelope
     */
    private function assertMutationResponse(string $command, array $envelope): void
    {
        $response = trim($envelope['response']);

        if ($response === '' || strtolower($response) === 'ok') {
            return;
        }

        $this->assertNoVfsError($command, $response);
        $this->fail($command, FakeFilesystemFailure::Unavailable);
    }

    private function assertNoVfsError(string $command, string $text): void
    {
        $lower = strtolower($text);

        if (str_contains($lower, 'no such file or directory')) {
            $this->fail($command, FakeFilesystemFailure::NotFound);
        }

        if (str_contains($lower, 'is a directory') || str_contains($lower, 'not a directory')) {
            $this->fail($command, FakeFilesystemFailure::Conflict);
        }

        if (str_contains($lower, 'invalid path')) {
            $this->fail($command, FakeFilesystemFailure::InvalidPath);
        }

        if (str_contains($lower, 'file exists')) {
            $this->fail($command, FakeFilesystemFailure::Conflict);
        }
    }

    private function parsesAsEnvelope(string $body): bool
    {
        if (! json_validate($body)) {
            return false;
        }

        $decoded = json_decode($body, true);

        return is_array($decoded) && isset($decoded['response']) && is_string($decoded['response']);
    }

    private function classifyBinaryError(string $body): never
    {
        $decoded = json_decode($body, true);
        $text = is_array($decoded) && isset($decoded['response']) && is_string($decoded['response']) ? $decoded['response'] : '';
        $lower = strtolower($text);

        if (str_contains($lower, 'no such file or directory')) {
            $this->fail('download_binary', FakeFilesystemFailure::NotFound);
        }

        if (str_contains($lower, 'is a directory')) {
            $this->fail('download_binary', FakeFilesystemFailure::Conflict);
        }

        $this->fail('download_binary', FakeFilesystemFailure::Unavailable);
    }

    private function maxBinaryBytes(): int
    {
        return (int) config('envai.fake_filesystem.limits.max_binary_bytes', 10 * 1024 * 1024);
    }

    /**
     * @return list<string>
     */
    private function parseEntries(string $text): array
    {
        $entries = [];

        foreach (explode("\n", $text) as $line) {
            $name = trim($line);

            if ($name === '' || $name === '.' || $name === '..') {
                continue;
            }

            $entries[] = $name;
        }

        return $entries;
    }

    private function parseMetadata(string $path, string $text): FakeFilesystemMetadataData
    {
        if (preg_match('/(?i)\bSize:\s*(\d+)/', $text, $sizeMatch) !== 1) {
            $this->fail('get_file_metadata', FakeFilesystemFailure::MalformedResponse);
        }

        if (preg_match('/(?i)\bType:\s*(file|directory)\b/', $text, $typeMatch) !== 1) {
            $this->fail('get_file_metadata', FakeFilesystemFailure::MalformedResponse);
        }

        $modifiedAt = null;

        if (preg_match('/(?i)\bModified:\s*([^\n]+)/', $text, $modifiedMatch) === 1) {
            $modifiedAt = $this->parseModifiedAt(trim($modifiedMatch[1]));
        }

        return new FakeFilesystemMetadataData(
            $path,
            (int) $sizeMatch[1],
            strtolower($typeMatch[1]),
            $modifiedAt,
        );
    }

    private function parseModifiedAt(string $value): ?CarbonImmutable
    {
        foreach (['Y-m-d H:i:s', 'Y-m-d\TH:i:sP', 'Y-m-d\TH:i:s.vP'] as $format) {
            $parsed = date_create_immutable_from_format($format, $value);

            if ($parsed === false) {
                continue;
            }

            $errors = DateTimeImmutable::getLastErrors();

            if (is_array($errors) && (($errors['warning_count'] ?? 0) > 0 || ($errors['error_count'] ?? 0) > 0)) {
                continue;
            }

            return CarbonImmutable::instance($parsed);
        }

        return null;
    }

    private function fail(string $command, FakeFilesystemFailure $failure): never
    {
        throw new FakeFilesystemException(
            sprintf('Fake filesystem command "%s" failed: %s', $command, $failure->description()),
            $failure,
        );
    }
}
