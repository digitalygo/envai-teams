<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\LlmModel;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<LlmModel>
 */
class LlmModelFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function definition(): array
    {
        return [
            'id' => 'catalog/'.fake()->unique()->slug(2),
            'provider' => fake()->randomElement(['anthropic', 'openai']),
            'display_name' => fake()->words(2, true),
            'released_at' => now()->subYear(),
            'deprecated_at' => null,
            'sunset_at' => null,
            'upstream_available' => true,
        ];
    }

    public function deprecated(): static
    {
        return $this->state(fn (): array => [
            'deprecated_at' => now()->subMonth(),
            'sunset_at' => now()->addYear(),
        ]);
    }

    public function removed(): static
    {
        return $this->state(fn (): array => [
            'deprecated_at' => now()->subYear(),
            'sunset_at' => now()->subMonth(),
        ]);
    }
}
