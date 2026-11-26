<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\Project;
use Illuminate\Database\Eloquent\Factories\Factory;

class ProjectToolFactory extends Factory
{
    public function definition(): array
    {
        return [
            'project_id' => Project::factory(),
            'created_by_user_id' => null,
            'name' => 'tool_'.fake()->unique()->numerify('#####'),
            'kind' => 'client',
            'description' => null,
            'parameters' => ['type' => 'object'],
            'timeout_seconds' => 120,
        ];
    }
}
