<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\Workspace;
use App\Models\WorkspaceTool;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<WorkspaceTool>
 */
class WorkspaceToolFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function definition(): array
    {
        return [
            'workspace_id' => Workspace::factory(),
            'user_id' => fn (array $attributes): string => Workspace::query()
                ->findOrFail($attributes['workspace_id'])
                ->user_id,
            'name' => 'tool_'.fake()->unique()->numerify('#####'),
            'kind' => 'client',
            'description' => null,
            'parameters' => ['type' => 'object'],
            'timeout_seconds' => 120,
        ];
    }
}
