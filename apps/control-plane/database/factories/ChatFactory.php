<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\Chat;
use App\Models\Team;
use App\Models\Workspace;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<Chat>
 */
class ChatFactory extends Factory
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
            'team_id' => fn (array $attributes): string => Team::factory()->create([
                'user_id' => $attributes['user_id'],
            ])->getKey(),
        ];
    }
}
