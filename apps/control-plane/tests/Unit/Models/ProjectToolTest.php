<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\ProjectTool;
use App\Models\User;

describe('ProjectTool', function (): void {
    it('uses twl_ prefix for its key', function (): void {
        $tool = ProjectTool::factory()->create();

        expect($tool->getKey())->toStartWith('twl_');
    });

    it('uses the name as the route key', function (): void {
        $tool = ProjectTool::factory()->create(['name' => 'get_weather']);

        expect($tool->getRouteKeyName())->toBe('name');
        expect($tool->getRouteKey())->toBe('get_weather');
    });

    it('does not mass assign project_id, created_by_user_id or user_id', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();

        $tool = new ProjectTool([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect($tool->project_id)->toBeNull();
        expect($tool->created_by_user_id)->toBeNull();
        expect($tool->getAttributes())->not->toHaveKey('user_id');
    });

    it('applies client defaults for kind, parameters and timeout', function (): void {
        $tool = ProjectTool::factory()->create();

        expect($tool->kind)->toBe('client')
            ->and($tool->parameters)->toBe(['type' => 'object'])
            ->and($tool->timeout_seconds)->toBe(120);
    });

    it('casts parameters to an array and timeout_seconds to an integer', function (): void {
        $tool = ProjectTool::factory()->create([
            'parameters' => ['type' => 'object', 'properties' => ['q' => ['type' => 'string']]],
            'timeout_seconds' => '45',
        ]);

        expect($tool->parameters)->toBeArray()
            ->and($tool->parameters['properties']['q']['type'])->toBe('string')
            ->and($tool->timeout_seconds)->toBeInt()
            ->and($tool->timeout_seconds)->toBe(45);
    });

    it('returns the project and creator audit', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);

        expect($tool->project->getKey())->toBe($project->getKey());
        expect($tool->creator->getKey())->toBe($user->getKey());
        expect($tool->creator)->toBeInstanceOf(User::class);
    });

    it('has no workspace relation anymore', function (): void {
        expect(method_exists(ProjectTool::class, 'workspace'))->toBeFalse();
    });

    it('is reachable through the user creator relation', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]);

        expect($user->createdTools->pluck('id'))->toContain($tool->getKey());
    });

    it('soft deletes the tool and excludes it from the project registry', function (): void {
        $project = Project::factory()->create();
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $tool->delete();

        expect(ProjectTool::query()->where('project_id', $project->getKey())->count())->toBe(0);
        expect(ProjectTool::withTrashed()->find($tool->getKey()))->not->toBeNull();
    });
});
