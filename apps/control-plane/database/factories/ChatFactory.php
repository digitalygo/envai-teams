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
            'project_id' => fn (array $attributes): string => Workspace::query()
                ->findOrFail($attributes['workspace_id'])
                ->project_id,
            'created_by_user_id' => null,
            'team_id' => fn (array $attributes): string => Team::factory()->create([
                'project_id' => $attributes['project_id'],
            ])->getKey(),
        ];
    }
}
