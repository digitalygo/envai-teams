<?php

declare(strict_types=1);

use App\Services\Media\Exceptions\MediaKeyStoreException;
use App\Services\Media\RedisMediaKeyStore;
use Illuminate\Redis\RedisManager;
use Illuminate\Support\Str;

function redisMediaKeyStoreExpectingNoCommand(): RedisMediaKeyStore
{
    $manager = Mockery::mock(RedisManager::class);
    $manager->shouldNotReceive('connection');

    return new RedisMediaKeyStore($manager, 'media_keyring', 'envai:media:key:test:');
}

it('rejects a past expiry before issuing any redis command', function (): void {
    $store = redisMediaKeyStoreExpectingNoCommand();

    expect(fn () => $store->put('generation:igr_'.(string) Str::ulid(), random_bytes(32), new DateTimeImmutable('-1 second')))
        ->toThrow(MediaKeyStoreException::class, 'already in the past');
});

it('rejects an expiry at the current millisecond before issuing any redis command', function (): void {
    $store = redisMediaKeyStoreExpectingNoCommand();
    $expiresAt = new DateTimeImmutable;

    expect(fn () => $store->put('generation:igr_'.(string) Str::ulid(), random_bytes(32), $expiresAt))
        ->toThrow(MediaKeyStoreException::class, 'already in the past');
});
