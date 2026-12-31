<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\ProjectTool;

use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class ProjectToolResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        return [
            'id' => $this->id,
            'name' => $this->name,
            'kind' => $this->kind,
            'description' => $this->description,
            'parameters' => $this->parameters,
            'pii' => (object) array_map(static fn (array $fields): object => (object) $fields, $this->pii ?? []),
            'timeout_seconds' => $this->timeout_seconds,
            'created_at' => $this->created_at,
            'updated_at' => $this->updated_at,
        ];
    }
}
