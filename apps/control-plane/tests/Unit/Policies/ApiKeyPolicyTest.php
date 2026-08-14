<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\User;
use App\Policies\ApiKeyPolicy;

describe('ApiKeyPolicy', function (): void {
    it('allows viewAny for any authenticated user', function (): void {
        expect((new ApiKeyPolicy)->viewAny(User::factory()->create()))->toBeTrue();
    });

    it('allows create for any authenticated user', function (): void {
        expect((new ApiKeyPolicy)->create(User::factory()->create()))->toBeTrue();
    });

    it('allows viewing an owned key', function (): void {
        $user = User::factory()->create();
        $apiKey = ApiKey::factory()->create(['user_id' => $user->getKey()]);

        expect((new ApiKeyPolicy)->view($user, $apiKey))->toBeTrue();
    });

    it('denies viewing another user key', function (): void {
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $apiKey = ApiKey::factory()->create(['user_id' => $owner->getKey()]);

        expect((new ApiKeyPolicy)->view($other, $apiKey))->toBeFalse();
    });

    it('allows deleting an owned key', function (): void {
        $user = User::factory()->create();
        $apiKey = ApiKey::factory()->create(['user_id' => $user->getKey()]);

        expect((new ApiKeyPolicy)->delete($user, $apiKey))->toBeTrue();
    });

    it('denies deleting another user key', function (): void {
        $owner = User::factory()->create();
        $other = User::factory()->create();
        $apiKey = ApiKey::factory()->create(['user_id' => $owner->getKey()]);

        expect((new ApiKeyPolicy)->delete($other, $apiKey))->toBeFalse();
    });
});
