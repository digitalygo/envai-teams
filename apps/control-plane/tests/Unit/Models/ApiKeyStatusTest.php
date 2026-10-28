<?php

declare(strict_types=1);

use App\Models\ApiKey;
use Illuminate\Support\Carbon;

describe('ApiKey status', function (): void {
    beforeEach(function (): void {
        Carbon::setTestNow('2026-09-17 12:00:00');
    });

    afterEach(function (): void {
        Carbon::setTestNow();
    });

    it('reports an unlimited key as active', function (): void {
        $apiKey = ApiKey::factory()->create(['expires_at' => null]);

        expect($apiKey->status)->toBe('active');
    });

    it('reports a key with a future expiry as active', function (): void {
        $apiKey = ApiKey::factory()->create(['expires_at' => now()->addSecond()]);

        expect($apiKey->status)->toBe('active');
    });

    it('reports a key with a past expiry as expired', function (): void {
        $apiKey = ApiKey::factory()->create(['expires_at' => now()->subSecond()]);

        expect($apiKey->status)->toBe('expired');
    });

    it('derives a one-hour key status from the server row expiry', function (): void {
        $apiKey = ApiKey::factory()->create(['expires_at' => now()->addHour()]);

        expect($apiKey->status)->toBe('active');

        $this->travel(3601)->seconds();

        expect($apiKey->fresh()->status)->toBe('expired');
    });

    it('reports a revoked key as revoked', function (): void {
        $apiKey = ApiKey::factory()->revoked()->create(['expires_at' => now()->addMonth()]);

        expect($apiKey->status)->toBe('revoked');
    });

    it('gives revoked precedence over expired', function (): void {
        $apiKey = ApiKey::factory()->revoked()->create(['expires_at' => now()->subMonth()]);

        expect($apiKey->status)->toBe('revoked');
    });

    it('does not persist or serialize the derived status', function (): void {
        $apiKey = ApiKey::factory()->create(['expires_at' => null]);

        expect($apiKey->toArray())->not->toHaveKey('status');
        expect($apiKey->getAttributes())->not->toHaveKey('status');
    });
});
