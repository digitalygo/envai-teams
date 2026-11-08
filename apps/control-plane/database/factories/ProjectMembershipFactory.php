<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Enums\CompanyRole;
use App\Models\Company;
use App\Models\CompanyMembership;
use App\Models\Project;
use App\Models\ProjectMembership;
use App\Models\User;
use Illuminate\Database\Eloquent\Factories\Factory;

class ProjectMembershipFactory extends Factory
{
    protected $model = ProjectMembership::class;

    public function definition(): array
    {
        return [
            'company_id' => Company::factory(),
            'project_id' => fn (array $attributes): string => Project::factory()->create([
                'company_id' => $attributes['company_id'],
            ])->getKey(),
            'user_id' => User::factory(),
        ];
    }

    public function configure(): static
    {
        return $this->afterMaking(function (ProjectMembership $membership): void {
            CompanyMembership::query()->firstOrCreate(
                [
                    'company_id' => $membership->company_id,
                    'user_id' => $membership->user_id,
                ],
                [
                    'role' => CompanyRole::User,
                ],
            );
        });
    }
}
