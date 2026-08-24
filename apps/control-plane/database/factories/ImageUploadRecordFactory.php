<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\ImageUploadRecord;
use App\Models\User;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<ImageUploadRecord>
 */
class ImageUploadRecordFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function definition(): array
    {
        return [
            'user_id' => User::factory(),
            'disk' => 'local',
            'file_path' => 'uploads/'.fake()->uuid().'.png',
            'mime_type' => 'image/png',
            'size' => fake()->numberBetween(1, 1024 * 1024),
            'original_filename' => fake()->word().'.png',
            'expires_at' => now()->addDay(),
        ];
    }
}
