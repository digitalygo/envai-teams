<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\Chat;
use App\Models\Completion;
use App\Models\Workspace;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<Completion>
 */
class CompletionFactory extends Factory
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
            'chat_id' => fn (array $attributes): string => Chat::factory()->create([
                'workspace_id' => $attributes['workspace_id'],
                'user_id' => $attributes['user_id'],
            ])->getKey(),
            'team_id' => fn (array $attributes): string => Chat::query()
                ->findOrFail($attributes['chat_id'])
                ->team_id,
            'model_orchestrator' => 'anthropic/claude-sonnet-4',
            'models_subagents' => [],
            'started_at' => now()->subMinute(),
            'finished_at' => now(),
            'duration_ms' => fake()->numberBetween(100, 30000),
            'usage' => [
                'prompt_tokens' => fake()->numberBetween(100, 5000),
                'completion_tokens' => fake()->numberBetween(100, 5000),
                'sprite_cpu_ms' => fake()->numberBetween(0, 60000),
                'sprite_ram_gb_ms' => fake()->numberBetween(0, 1000),
            ],
            'cost_cents' => fake()->numberBetween(0, 1000),
            'status' => 'succeeded',
            'finish_reason' => 'stop',
            'content_hash' => null,
        ];
    }
}
