<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\AgentDefinition;
use App\Models\Project;
use App\Models\Team;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<Team>
 */
class TeamFactory extends Factory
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
            'orchestrator_id' => fn (array $attributes): string => AgentDefinition::factory()->create([
                'project_id' => $attributes['project_id'],
                'mode' => 'primary',
            ])->getKey(),
        ];
    }
}
