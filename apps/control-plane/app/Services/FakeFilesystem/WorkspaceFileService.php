<?php

declare(strict_types=1);

namespace App\Services\FakeFilesystem;

use App\Services\FakeFilesystem\Data\WorkspaceFileData;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemException;
use App\Services\FakeFilesystem\Exceptions\FakeFilesystemFailure;
use App\Services\Wiki\ManagedWorkspaceFileReader;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\Log;

final class WorkspaceFileService
{
    private readonly int $maxEntries;

    public function __construct(
        private readonly FakeFilesystemClient $client,
        private readonly ?ManagedWorkspaceFileReader $managedReader = null,
    ) {
        $this->maxEntries = (int) config('envai.fake_filesystem.limits.max_entries', 500);
    }

    public function index(string $workspaceId, string $path): array
    {
        if ($this->isManagedReadPath($path)) {
            return $this->managedReader()->index($workspaceId, $path);
        }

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
        $this->rejectManagedMutationPath($path);
        $this->ensureNotExisting($workspaceId, $path);

        $parent = dirname($path);

        if ($parent !== '/' && $parent !== '.') {
            $this->client->mkdir($workspaceId, $parent);
        }

        $this->client->writeFile($workspaceId, $path, $content, false);
    }

    public function update(string $workspaceId, string $path, string $content): void
    {
        $this->rejectManagedMutationPath($path);
        $metadata = $this->client->metadata($workspaceId, $path);

        if ($metadata->type === 'directory') {
            $this->throwConflict('update');
        }

        $this->client->writeFile($workspaceId, $path, $content, true);
    }

    public function destroy(string $workspaceId, string $path, bool $recursive): void
    {
        $this->rejectManagedMutationPath($path);
        if ($path === '/' || $path === '/wiki' || $path === '/skills') {
            $this->throwConflict('destroy');
        }

        $this->client->delete($workspaceId, $path, $recursive);
    }

    public function download(string $workspaceId, string $path): array
    {
        if ($this->isManagedReadPath($path)) {
            return $this->managedReader()->download($workspaceId, $path);
        }

        $metadata = $this->client->metadata($workspaceId, $path);

        if ($metadata->type === 'directory') {
            $this->throwConflict('download');
        }

        $binary = $this->client->downloadBinary($workspaceId, $path);

        return [
            'descriptor' => WorkspaceFileData::fromMetadata($metadata),
            'content' => $binary['content'],
            'contentType' => $binary['contentType'],
            'chunks' => null,
            'size' => strlen($binary['content']),
            'managed' => false,
        ];
    }

    public function convertToPdf(string $workspaceId, string $path): array
    {
        $this->rejectManagedMutationPath($path);
        $metadata = $this->client->metadata($workspaceId, $path);

        if ($metadata->type === 'directory') {
            $this->throwConflict('convert');
        }

        $extension = strtolower(pathinfo($path, PATHINFO_EXTENSION));

        if (! in_array($extension, ['md', 'markdown', 'txt'], true)) {
            $this->throwInvalidPath('convert');
        }

        $destination = $this->temporaryPdfDestination($path);

        try {
            try {
                $this->client->convertFile($workspaceId, $path, $destination, false);
            } catch (FakeFilesystemException $e) {
                if ($e->failure() !== FakeFilesystemFailure::Conflict) {
                    throw $e;
                }

                $destination = $this->temporaryPdfDestination($path);
                $this->client->convertFile($workspaceId, $path, $destination, false);
            }

            $bytes = $this->client->downloadBinary($workspaceId, $destination)['content'];

            if (! str_starts_with($bytes, '%PDF-')) {
                $this->throwTruncated();
            }

            if (strlen($bytes) > $this->maxBinaryBytes()) {
                $this->throwTruncated();
            }

            return [
                'content' => $bytes,
                'name' => $this->pdfTargetName($path),
            ];
        } finally {
            try {
                $this->client->delete($workspaceId, $destination, false);
            } catch (FakeFilesystemException $e) {
                Log::warning('Failed to clean up the temporary pdf conversion output', [
                    'workspace_id' => $workspaceId,
                    'destination' => '/workspaces/'.$workspaceId.$destination,
                    'error' => $e->getMessage(),
                ]);
            }
        }
    }

    private function directoryEntries(string $workspaceId, string $path): array
    {
        $names = array_slice($this->client->listDirectory($workspaceId, $path), 0, $this->maxEntries);
        $prefix = rtrim($path, '/');
        $entries = [];

        foreach ($names as $name) {
            if ($prefix === '/wiki' && in_array($name, ['inbox', 'raw', 'outbox', 'artifacts'], true)) {
                continue;
            }
            $entries[] = WorkspaceFileData::fromMetadata(
                $this->client->metadata($workspaceId, $prefix.'/'.$name),
            );
        }

        usort($entries, static fn (WorkspaceFileData $a, WorkspaceFileData $b): int => $a->name <=> $b->name);

        return $entries;
    }

    private function isManagedReadPath(string $path): bool
    {
        return $path === '/wiki' || preg_match('#^/wiki/(inbox|raw|outbox|artifacts)(/|$)#', $path) === 1;
    }

    private function managedReader(): ManagedWorkspaceFileReader
    {
        return $this->managedReader ?? app(ManagedWorkspaceFileReader::class);
    }

    private function rejectManagedMutationPath(string $path): void
    {
        if (preg_match('#^/wiki/(inbox|raw|outbox|artifacts)(/|$)#', $path)) {
            throw new WikiException('managed_wiki_namespace', 403);
        }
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

    private function throwInvalidPath(string $operation): never
    {
        throw new FakeFilesystemException(
            sprintf('Workspace file operation "%s" rejected the path.', $operation),
            FakeFilesystemFailure::InvalidPath,
        );
    }

    private function throwTruncated(): never
    {
        throw new FakeFilesystemException(
            'The file is too large to read.',
            FakeFilesystemFailure::Truncated,
        );
    }

    private function temporaryPdfDestination(string $path): string
    {
        $directory = dirname($path);
        $base = pathinfo($path, PATHINFO_FILENAME);

        return ($directory === '/' ? '/' : $directory.'/').'.'.$base.'-'.bin2hex(random_bytes(16)).'.pdf';
    }

    private function pdfTargetName(string $path): string
    {
        return pathinfo($path, PATHINFO_FILENAME).'.pdf';
    }

    private function maxBinaryBytes(): int
    {
        return (int) config('envai.fake_filesystem.limits.max_binary_bytes', 10 * 1024 * 1024);
    }
}
