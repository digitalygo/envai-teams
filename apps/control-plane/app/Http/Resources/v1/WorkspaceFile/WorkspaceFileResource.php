<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\WorkspaceFile;

use App\Services\FakeFilesystem\Data\WorkspaceFileData;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class WorkspaceFileResource extends JsonResource
{
    public function __construct(
        WorkspaceFileData $descriptor,
        public readonly ?array $entries = null,
        public readonly ?string $content = null,
    ) {
        parent::__construct($descriptor);
    }

    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        $data = [
            'path' => $this->resource->path,
            'name' => $this->resource->name,
            'type' => $this->resource->type,
            'size' => $this->resource->size,
            'modified_at' => $this->resource->modifiedAt?->toIso8601String(),
            'mime_type' => $this->resource->mimeType,
        ];

        if ($this->content !== null) {
            $data['content'] = $this->content;
        }

        if ($this->entries !== null) {
            $data['entries'] = array_map(
                fn (WorkspaceFileData $entry): array => (new self($entry))->toArray($request),
                $this->entries,
            );
        }

        return array_merge($data, $this->resource->extra);
    }
}
