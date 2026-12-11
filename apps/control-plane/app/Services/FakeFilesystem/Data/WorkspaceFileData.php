<?php

declare(strict_types=1);

namespace App\Services\FakeFilesystem\Data;

use Carbon\CarbonImmutable;

final readonly class WorkspaceFileData
{
    /**
     * @param  'file'|'directory'  $type
     */
    public function __construct(
        public string $path,
        public string $name,
        public string $type,
        public int $size,
        public ?CarbonImmutable $modifiedAt = null,
        public ?string $mimeType = null,
        public array $extra = [],
    ) {}

    public static function fromMetadata(FakeFilesystemMetadataData $metadata): self
    {
        $path = ltrim($metadata->path, '/');
        $isDirectory = $metadata->type === 'directory';

        return new self(
            path: $path,
            name: basename($metadata->path),
            type: $metadata->type,
            size: $metadata->size,
            modifiedAt: $metadata->modifiedAt,
            mimeType: $isDirectory ? null : self::mimeForPath($path),
        );
    }

    private static function mimeForPath(string $path): ?string
    {
        $extension = strtolower(pathinfo($path, PATHINFO_EXTENSION));

        return match ($extension) {
            'md' => 'text/markdown',
            'markdown' => 'text/markdown',
            'txt' => 'text/plain',
            'pdf' => 'application/pdf',
            'json' => 'application/json',
            'csv' => 'text/csv',
            'html', 'htm' => 'text/html',
            'xml' => 'application/xml',
            'yaml', 'yml' => 'application/yaml',
            'png' => 'image/png',
            'jpg', 'jpeg' => 'image/jpeg',
            'gif' => 'image/gif',
            'svg' => 'image/svg+xml',
            'webp' => 'image/webp',
            'zip' => 'application/zip',
            'gz' => 'application/gzip',
            default => null,
        };
    }
}
