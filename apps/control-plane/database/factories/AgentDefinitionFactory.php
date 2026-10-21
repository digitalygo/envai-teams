<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\AgentDefinition;
use App\Models\Project;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<AgentDefinition>
 */
class AgentDefinitionFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function definition(): array
    {
        return [
            'project_id' => Project::factory(),
            'created_by_user_id' => null,
            'name' => fake()->unique()->company(),
            'description' => null,
            'system_prompt' => fake()->paragraph(),
            'model' => null,
            'mode' => 'subagent',
            'tools_enabled' => [],
            'external_tools_enabled' => [],
            'permissions' => [],
            'can_write_knowledge' => false,
            'can_write_skills' => false,
            'config' => [],
        ];
    }
}
