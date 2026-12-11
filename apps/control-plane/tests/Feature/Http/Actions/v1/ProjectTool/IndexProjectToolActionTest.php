<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\ProjectTool;

describe('Index Project Tool endpoint', function (): void {
    it('lists only the tools of the authenticated project', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $other = Project::factory()->create();
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);
        ProjectTool::factory()->create([
            'project_id' => $other->getKey(),
            'name' => 'get_stock_price',
        ]);

        $response = $this->withToken($token)->getJson('/api/v1/tools');

        $response
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $tool->getKey())
            ->assertJsonPath('data.0.name', 'get_weather')
            ->assertJsonPath('data.0.kind', 'client')
            ->assertJsonPath('data.0.timeout_seconds', 120)
            ->assertJsonMissingPath('data.0.workspace_id')
            ->assertJsonMissingPath('data.0.user_id');
    });

    it('excludes tools of other projects and orders by created_at then id', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        $other = Project::factory()->create();

        $first = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
            'created_at' => '2026-01-01 00:00:00',
        ]);
        $second = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_stock_price',
            'created_at' => '2026-01-02 00:00:00',
        ]);
        $foreign = ProjectTool::factory()->create([
            'project_id' => $other->getKey(),
            'name' => 'get_forex',
            'created_at' => '2026-01-01 00:00:00',
        ]);

        $response = $this->withToken($token)->getJson('/api/v1/tools');

        $response
            ->assertOk()
            ->assertJsonCount(2, 'data')
            ->assertJsonPath('data.0.id', $first->getKey())
            ->assertJsonPath('data.1.id', $second->getKey());

        expect(collect($response->json('data'))->pluck('id'))
            ->toHaveCount(2)
            ->not->toContain($foreign->getKey())
            ->toContain($first->getKey())
            ->toContain($second->getKey());
    });

    it('returns an empty list for a project without tools', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);

        $response = $this->withToken($token)->getJson('/api/v1/tools');

        $response
            ->assertOk()
            ->assertJsonCount(0, 'data');
    });

    it('returns 401 for unauthenticated requests', function (): void {
        $project = Project::factory()->create();
        $token = projectToken($project);
        ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $response = $this->getJson('/api/v1/tools');

        $response
            ->assertStatus(401)
            ->assertJsonPath('error.type', 'unauthenticated');
    });
});
