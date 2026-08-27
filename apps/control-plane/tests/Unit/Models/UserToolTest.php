<?php

declare(strict_types=1);

use App\Models\User;
use App\Models\UserTool;

describe('UserTool', function (): void {
    it('uses twl_ prefix for its key', function (): void {
        $tool = UserTool::factory()->create();

        expect($tool->getKey())->toStartWith('twl_');
    });

    it('uses the name as the route key', function (): void {
        $tool = UserTool::factory()->create(['name' => 'get_weather']);

        expect($tool->getRouteKeyName())->toBe('name');
        expect($tool->getRouteKey())->toBe('get_weather');
    });

    it('does not mass assign user_id', function (): void {
        $user = User::factory()->create();

        $tool = new UserTool([
            'user_id' => $user->getKey(),
        ]);

        expect($tool->user_id)->toBeNull();
    });

    it('applies client defaults for kind, parameters and timeout', function (): void {
        $tool = UserTool::factory()->create();

        expect($tool->kind)->toBe('client')
            ->and($tool->parameters)->toBe(['type' => 'object'])
            ->and($tool->timeout_seconds)->toBe(120);
    });

    it('casts parameters to an array and timeout_seconds to an integer', function (): void {
        $tool = UserTool::factory()->create([
            'parameters' => ['type' => 'object', 'properties' => ['q' => ['type' => 'string']]],
            'timeout_seconds' => '45',
        ]);

        expect($tool->parameters)->toBeArray()
            ->and($tool->parameters['properties']['q']['type'])->toBe('string')
            ->and($tool->timeout_seconds)->toBeInt()
            ->and($tool->timeout_seconds)->toBe(45);
    });

    it('returns the owner user', function (): void {
        $user = User::factory()->create();
        $tool = UserTool::factory()->create([
            'user_id' => $user->getKey(),
        ]);

        expect($tool->owner->getKey())->toBe($user->getKey());
        expect($tool->owner)->toBeInstanceOf(User::class);
    });

    it('has no workspace relation anymore', function (): void {
        expect(method_exists(UserTool::class, 'workspace'))->toBeFalse();
    });

    it('is reachable through the User tools relation', function (): void {
        $user = User::factory()->create();
        $tool = UserTool::factory()->create([
            'user_id' => $user->getKey(),
            'name' => 'get_weather',
        ]);

        expect($user->tools->pluck('id'))->toContain($tool->getKey());
    });

    it('resolves route bindings fail-closed without an authenticated user', function (): void {
        UserTool::factory()->create([
            'name' => 'get_weather',
        ]);

        expect((new UserTool)->resolveRouteBinding('get_weather'))->toBeNull();
    });
});
