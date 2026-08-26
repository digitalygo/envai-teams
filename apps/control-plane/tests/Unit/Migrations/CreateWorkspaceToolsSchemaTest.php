<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Models\WorkspaceTool;
use Illuminate\Database\QueryException;

describe('workspace tools schema', function (): void {
    it('rejects a tool referencing a missing workspace', function (): void {
        $owner = User::factory()->create();

        expect(fn () => WorkspaceTool::factory()->create([
            'workspace_id' => 'wsp_doesnotexist',
            'user_id' => $owner->getKey(),
        ]))->toThrow(QueryException::class);
    });

    it('rejects a tool referencing a missing user', function (): void {
        $workspace = Workspace::factory()->create();

        expect(fn () => WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => 'usr_doesnotexist',
        ]))->toThrow(QueryException::class);
    });

    it('rejects a duplicate tool name inside the same workspace', function (): void {
        $workspace = Workspace::factory()->create();
        WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]);

        expect(fn () => WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'name' => 'get_weather',
        ]))->toThrow(QueryException::class);
    });

    it('allows the same tool name across different workspaces', function (): void {
        $first = Workspace::factory()->create();
        $second = Workspace::factory()->create();
        WorkspaceTool::factory()->create([
            'workspace_id' => $first->getKey(),
            'name' => 'get_weather',
        ]);

        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $second->getKey(),
            'name' => 'get_weather',
        ]);

        expect($tool->name)->toBe('get_weather');
        expect(WorkspaceTool::query()->where('name', 'get_weather')->count())->toBe(2);
    });

    it('cascades tool deletion when the workspace is deleted', function (): void {
        $workspace = Workspace::factory()->create();
        $tool = WorkspaceTool::factory()->create(['workspace_id' => $workspace->getKey()]);

        $workspace->delete();

        expect(WorkspaceTool::query()->find($tool->getKey()))->toBeNull();
    });
});
