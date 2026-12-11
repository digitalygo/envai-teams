<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\ApiKey;
use App\Models\ImageUploadRecord;
use App\Models\Project;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<ImageUploadRecord>
 */
class ImageUploadRecordFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function configure(): static
    {
        return $this->afterMaking(function (ImageUploadRecord $record): void {
            $project = Project::query()->findOrFail((string) $record->getAttribute('project_id'));
            $apiKeyId = $record->getAttribute('api_key_id');

            if (! is_string($apiKeyId) || $apiKeyId === '') {
                $apiKeyId = (string) ApiKey::factory()->for($project)->create()->getKey();
            }

            $record->forceFill([
                'project_id' => (string) $project->getKey(),
                'api_key_id' => $apiKeyId,
            ]);
        });
    }

    public function definition(): array
    {
        return [
            'project_id' => Project::factory(),
            'api_key_id' => null,
            'created_by_user_id' => null,
            'disk' => 'local',
            'file_path' => 'uploads/'.fake()->uuid().'.png',
            'mime_type' => 'image/png',
            'size' => fake()->numberBetween(1, 1024 * 1024),
            'original_filename' => fake()->word().'.png',
            'expires_at' => now()->addDay(),
        ];
    }
}
