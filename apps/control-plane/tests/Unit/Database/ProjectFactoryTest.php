<?php

declare(strict_types=1);

use App\Models\Company;
use App\Models\Project;
use App\Models\User;

it('creates an explicit company for every project fixture', function (): void {
    $project = Project::factory()->create();

    expect($project->company)->toBeInstanceOf(Company::class)
        ->and($project->company_id)->not->toBeNull()
        ->and($project->name)->not->toBe('');
});

it('does not create a personal project or company for a user factory', function (): void {
    $user = User::factory()->create();

    expect($user->companyMemberships()->count())->toBe(0)
        ->and($user->projects()->count())->toBe(0)
        ->and(Project::query()->count())->toBe(0);
});

it('allows an explicit project fixture for a company and its admin', function (): void {
    $project = Project::factory()->create(['name' => 'Explicit project']);

    expect($project->fresh()->name)->toBe('Explicit project');
});
