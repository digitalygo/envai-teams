<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\AgentDefinition;
use App\Models\Team;
use App\Models\User;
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
            'user_id' => User::factory(),
            'name' => fake()->unique()->company(),
            'description' => null,
            'orchestrator_id' => fn (array $attributes): string => AgentDefinition::factory()->create([
                'user_id' => $attributes['user_id'],
            ])->getKey(),
        ];
    }
}
