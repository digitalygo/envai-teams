<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\User;
use App\Models\UserTool;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<UserTool>
 */
class UserToolFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function definition(): array
    {
        return [
            'user_id' => User::factory(),
            'name' => 'tool_'.fake()->unique()->numerify('#####'),
            'kind' => 'client',
            'description' => null,
            'parameters' => ['type' => 'object'],
            'timeout_seconds' => 120,
        ];
    }
}
