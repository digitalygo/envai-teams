<?php

declare(strict_types=1);

use App\Models\Project;
use App\Models\ProjectTool;
use App\Models\User;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

describe('project tools schema', function (): void {
    it('exposes the final project_tools columns without user or workspace ownership', function (): void {
        expect(Schema::hasColumn('project_tools', 'id'))->toBeTrue();
        expect(Schema::hasColumn('project_tools', 'project_id'))->toBeTrue();
        expect(Schema::hasColumn('project_tools', 'created_by_user_id'))->toBeTrue();
        expect(Schema::hasColumn('project_tools', 'name'))->toBeTrue();
        expect(Schema::hasColumn('project_tools', 'kind'))->toBeTrue();
        expect(Schema::hasColumn('project_tools', 'description'))->toBeTrue();
        expect(Schema::hasColumn('project_tools', 'parameters'))->toBeTrue();
        expect(Schema::hasColumn('project_tools', 'timeout_seconds'))->toBeTrue();
        expect(Schema::hasColumn('project_tools', 'deleted_at'))->toBeTrue();
        expect(Schema::hasColumn('project_tools', 'user_id'))->toBeFalse();
        expect(Schema::hasColumn('project_tools', 'workspace_id'))->toBeFalse();
        expect(Schema::hasTable('user_tools'))->toBeFalse();
    });

    it('keeps the unique index on project_id and name', function (): void {
        expect(Schema::hasIndex('project_tools', 'project_tools_project_id_name_unique'))->toBeTrue();
    });

    it('uses a 30 character twl_ prefixed string primary key', function (): void {
        $tool = ProjectTool::factory()->create();

        expect($tool->getKey())->toStartWith('twl_');
        expect(strlen($tool->getKey()))->toBe(30);
        expect(Str::isUlid(substr($tool->getKey(), 4)))->toBeTrue();
    });

    it('applies database defaults for kind, parameters and timeout', function (): void {
        $project = Project::factory()->create();

        DB::table('project_tools')->insert([
            'id' => ProjectTool::prefix().'_'.(string) Str::ulid(),
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        $row = DB::table('project_tools')->where('name', 'get_weather')->first();

        expect($row->kind)->toBe('client');
        expect(json_decode($row->parameters, true))->toBe([]);
        expect($row->timeout_seconds)->toBe(120);
    });

    it('rejects a tool referencing a missing project', function (): void {
        expect(fn () => ProjectTool::factory()->create([
            'project_id' => 'prj_doesnotexist',
        ]))->toThrow(QueryException::class);
    });

    it('rejects a duplicate tool name in the same project', function (): void {
        $project = Project::factory()->create();
        ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]);

        expect(fn () => ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'name' => 'get_weather',
        ]))->toThrow(QueryException::class);
    });

    it('allows the same tool name across different projects', function (): void {
        $first = Project::factory()->create();
        $second = Project::factory()->create();
        ProjectTool::factory()->create([
            'project_id' => $first->getKey(),
            'name' => 'get_weather',
        ]);

        $tool = ProjectTool::factory()->create([
            'project_id' => $second->getKey(),
            'name' => 'get_weather',
        ]);

        expect($tool->name)->toBe('get_weather');
        expect(ProjectTool::query()->where('name', 'get_weather')->count())->toBe(2);
    });

    it('keeps the tool when the creator is deleted and nulls the audit', function (): void {
        $project = Project::factory()->create();
        $user = User::factory()->create();
        $tool = ProjectTool::factory()->create([
            'project_id' => $project->getKey(),
            'created_by_user_id' => $user->getKey(),
        ]);

        $user->delete();

        expect(ProjectTool::query()->find($tool->getKey()))->not->toBeNull();
        expect($tool->fresh()->created_by_user_id)->toBeNull();
    });

    it('soft deletes the tool and keeps the tombstone', function (): void {
        $project = Project::factory()->create();
        $tool = ProjectTool::factory()->create(['project_id' => $project->getKey()]);

        $tool->delete();

        expect(ProjectTool::query()->find($tool->getKey()))->toBeNull();
        expect(ProjectTool::withTrashed()->find($tool->getKey()))->not->toBeNull();
        expect(ProjectTool::withTrashed()->find($tool->getKey())->deleted_at)->not->toBeNull();
    });
});
