<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\LlmModel;
use App\Models\ModelDefault;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<ModelDefault>
 */
class ModelDefaultFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function definition(): array
    {
        return [
            'role' => 'orchestrator',
            'model_id' => LlmModel::factory(),
        ];
    }
}
