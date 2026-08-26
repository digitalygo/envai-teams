<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\Workspace;
use App\Models\WorkspaceTool;

describe('WorkspaceTool', function (): void {
    it('uses twl_ prefix for its key', function (): void {
        $tool = WorkspaceTool::factory()->create();

        expect($tool->getKey())->toStartWith('twl_');
    });

    it('uses the name as the route key', function (): void {
        $tool = WorkspaceTool::factory()->create(['name' => 'get_weather']);

        expect($tool->getRouteKeyName())->toBe('name');
        expect($tool->getRouteKey())->toBe('get_weather');
    });

    it('does not mass assign workspace_id or user_id', function (): void {
        $workspace = Workspace::factory()->create();
        $user = User::factory()->create();

        $tool = new WorkspaceTool([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect($tool->workspace_id)->toBeNull();
        expect($tool->user_id)->toBeNull();
    });

    it('applies client defaults for kind, parameters and timeout', function (): void {
        $tool = WorkspaceTool::factory()->create();

        expect($tool->kind)->toBe('client')
            ->and($tool->parameters)->toBe(['type' => 'object'])
            ->and($tool->timeout_seconds)->toBe(120);
    });

    it('casts parameters to an array and timeout_seconds to an integer', function (): void {
        $tool = WorkspaceTool::factory()->create([
            'parameters' => ['type' => 'object', 'properties' => ['q' => ['type' => 'string']]],
            'timeout_seconds' => '45',
        ]);

        expect($tool->parameters)->toBeArray()
            ->and($tool->parameters['properties']['q']['type'])->toBe('string')
            ->and($tool->timeout_seconds)->toBeInt()
            ->and($tool->timeout_seconds)->toBe(45);
    });

    it('returns the workspace it belongs to', function (): void {
        $workspace = Workspace::factory()->create();
        $tool = WorkspaceTool::factory()->create(['workspace_id' => $workspace->getKey()]);

        expect($tool->workspace->getKey())->toBe($workspace->getKey());
        expect($tool->workspace)->toBeInstanceOf(Workspace::class);
    });

    it('returns the owner user', function (): void {
        $user = User::factory()->create();
        $workspace = Workspace::factory()->create(['user_id' => $user->getKey()]);
        $tool = WorkspaceTool::factory()->create([
            'workspace_id' => $workspace->getKey(),
            'user_id' => $user->getKey(),
        ]);

        expect($tool->owner->getKey())->toBe($user->getKey());
        expect($tool->owner)->toBeInstanceOf(User::class);
    });
});
