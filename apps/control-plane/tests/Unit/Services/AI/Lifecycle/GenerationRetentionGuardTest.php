<?php

declare(strict_types=1);

use App\Models\ImageGenerationRequestRecord;
use App\Services\AI\Lifecycle\GenerationRetentionGuard;
use Illuminate\Support\Facades\DB;

describe('GenerationRetentionGuard transactionally', function (): void {
    it('runs the mutation when the generation is active', function (): void {
        $record = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();
        $mutated = false;

        $result = app(GenerationRetentionGuard::class)->transactionally((string) $record->getKey(), function () use (&$mutated): void {
            $mutated = true;
        });

        expect($result)->toBeTrue();
        expect($mutated)->toBeTrue();
    });

    it('refuses to mutate an expired generation', function (): void {
        $record = ImageGenerationRequestRecord::factory()->expiringAt(now()->subMinute())->create();
        $mutated = false;

        $result = app(GenerationRetentionGuard::class)->transactionally((string) $record->getKey(), function () use (&$mutated): void {
            $mutated = true;
        });

        expect($result)->toBeFalse();
        expect($mutated)->toBeFalse();
    });

    it('rolls back when the generation disappears between the lock and the commit', function (): void {
        $record = ImageGenerationRequestRecord::factory()->expiringAt(now()->addHour())->create();
        $mutated = false;

        $result = app(GenerationRetentionGuard::class)->transactionally((string) $record->getKey(), function () use ($record, &$mutated): void {
            $mutated = true;

            DB::table('image_generation_requests')
                ->where('id', (string) $record->getKey())
                ->delete();
        });

        expect($result)->toBeFalse();
        expect($mutated)->toBeTrue();
        expect(ImageGenerationRequestRecord::query()->find($record->getKey()))->not->toBeNull();
    });
});
