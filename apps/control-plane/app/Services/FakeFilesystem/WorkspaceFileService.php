<?php

declare(strict_types=1);

namespace App\Services\FakeFilesystem;

use App\Services\FakeFilesystem\Data\WorkspaceFileData;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemException;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemFailure;

final class WorkspaceFileService
{
    private readonly int $maxEntries;

    public function __construct(
        private readonly FakeFilesystemClient $client,
    ) {
        $this->maxEntries = (int) config('envai.fake_filesystem.limits.max_entries', 500);
    }

    /**
     * @return array{descriptor: WorkspaceFileData, entries: list<WorkspaceFileData>|null, content: string|null}
     */
    public function index(string $workspaceId, string $path): array
    {
        $metadata = $this->client->metadata($workspaceId, $path);
        $descriptor = WorkspaceFileData::fromMetadata($metadata);

        if ($metadata->type === 'directory') {
            return [
                'descriptor' => $descriptor,
                'entries' => $this->directoryEntries($workspaceId, $path),
                'content' => null,
            ];
        }

        $read = $this->client->readFile($workspaceId, $path);

        if ($read->truncated) {
            $this->throwTruncated();
        }

        return [
            'descriptor' => $descriptor,
            'entries' => null,
            'content' => $read->content,
        ];
    }

    public function create(string $workspaceId, string $path, string $content): void
    {
        $this->ensureNotExisting($workspaceId, $path);

        $parent = dirname($path);

        if ($parent !== '/' && $parent !== '.') {
            $this->client->mkdir($workspaceId, $parent);
        }

        $this->client->writeFile($workspaceId, $path, $content, false);
    }

    public function update(string $workspaceId, string $path, string $content): void
    {
        $metadata = $this->client->metadata($workspaceId, $path);

        if ($metadata->type === 'directory') {
            $this->throwConflict('update');
        }

        $this->client->writeFile($workspaceId, $path, $content, true);
    }

    public function destroy(string $workspaceId, string $path, bool $recursive): void
    {
        if ($path === '/' || $path === '/wiki' || $path === '/skills') {
            $this->throwConflict('destroy');
        }

        $this->client->delete($workspaceId, $path, $recursive);
    }

    /**
     * @return array{descriptor: WorkspaceFileData, content: string}
     */
    public function download(string $workspaceId, string $path): array
    {
        $metadata = $this->client->metadata($workspaceId, $path);

        if ($metadata->type === 'directory') {
            $this->throwConflict('download');
        }

        return [
            'descriptor' => WorkspaceFileData::fromMetadata($metadata),
            'content' => $this->readContent($workspaceId, $path),
        ];
    }

    /**
     * @return array{content: string, name: string}
     */
    public function convertSource(string $workspaceId, string $path): array
    {
        $metadata = $this->client->metadata($workspaceId, $path);

        if ($metadata->type === 'directory') {
            $this->throwConflict('convert');
        }

        return [
            'content' => $this->readContent($workspaceId, $path),
            'name' => basename($path),
        ];
    }

    private function readContent(string $workspaceId, string $path): string
    {
        $read = $this->client->readFile($workspaceId, $path);

        if ($read->truncated) {
            $this->throwTruncated();
        }

        return $read->content;
    }

    /**
     * @return list<WorkspaceFileData>
     */
    private function directoryEntries(string $workspaceId, string $path): array
    {
        $names = array_slice($this->client->listDirectory($workspaceId, $path), 0, $this->maxEntries);
        $prefix = rtrim($path, '/');
        $entries = [];

        foreach ($names as $name) {
            $entries[] = WorkspaceFileData::fromMetadata(
                $this->client->metadata($workspaceId, $prefix.'/'.$name),
            );
        }

        usort($entries, static fn (WorkspaceFileData $a, WorkspaceFileData $b): int => $a->name <=> $b->name);

        return $entries;
    }

    private function ensureNotExisting(string $workspaceId, string $path): void
    {
        try {
            $this->client->metadata($workspaceId, $path);
        } catch (FakeFilesystemException $e) {
            if ($e->failure() === FakeFilesystemFailure::NotFound) {
                return;
            }

            throw $e;
        }

        $this->throwConflict('create');
    }

    private function throwConflict(string $operation): never
    {
        throw new FakeFilesystemException(
            sprintf('Workspace file operation "%s" conflicts with the current file state.', $operation),
            FakeFilesystemFailure::Conflict,
        );
    }

    private function throwTruncated(): never
    {
        throw new FakeFilesystemException(
            'The file is too large to read.',
            FakeFilesystemFailure::Truncated,
        );
    }
}
