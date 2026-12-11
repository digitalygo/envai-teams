<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Models\Project;
use App\Models\ProjectSkill;
use Illuminate\Database\Eloquent\Factories\Factory;

class ProjectSkillFactory extends Factory
{
    protected $model = ProjectSkill::class;

    public function definition(): array
    {
        return [
            'project_id' => Project::factory(),
            'created_by_user_id' => null,
            'name' => 'skill_'.fake()->unique()->numerify('#####'),
            'description' => null,
            'content' => "# Skill\n\nUseful project guidance.",
        ];
    }
}
