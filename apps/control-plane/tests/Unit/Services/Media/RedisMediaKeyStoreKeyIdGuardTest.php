<?php

declare(strict_types=1);

use App\Services\Media\Exceptions\MediaKeyIntegrityException;
use App\Services\Media\RedisMediaKeyStore;
use Illuminate\Redis\Connections\Connection;
use Illuminate\Redis\RedisManager;

function redisMediaKeyStoreWithoutConnection(): RedisMediaKeyStore
{
    $manager = Mockery::mock(RedisManager::class);
    $manager->shouldNotReceive('connection');

    return new RedisMediaKeyStore($manager, 'media_keyring', 'envai:media:key:test:');
}

it('rejects an invalid key identifier before issuing any redis command', function (string $keyId): void {
    $store = redisMediaKeyStoreWithoutConnection();

    expect(fn () => $store->put($keyId, random_bytes(32), new DateTimeImmutable('+1 hour')))
        ->toThrow(MediaKeyIntegrityException::class, 'identifier is invalid');

    expect(fn () => $store->get($keyId))
        ->toThrow(MediaKeyIntegrityException::class, 'identifier is invalid');

    expect(fn () => $store->delete($keyId))
        ->toThrow(MediaKeyIntegrityException::class, 'identifier is invalid');
})->with([
    'empty' => '',
    'missing separator' => 'generationabc',
    'empty opaque id' => 'generation:',
    'unknown prefix' => 'session:abc123',
    'uppercase prefix' => 'Generation:abc123',
    'uppercase generation prefix with valid ulid' => 'Generation:igr_01J4ZZZZZZZZZZZZZZZZZZZZZZ',
    'uppercase upload prefix with valid ulid' => 'Upload:upl_01J4ZZZZZZZZZZZZZZZZZZZZZZ',
    'uppercase opaque id' => 'generation:ABC123',
    'space' => 'generation:abc 123',
    'tab' => "generation:abc\t123",
    'newline' => "generation:abc\n123",
    'colon separator' => 'generation:abc:123',
    'slash separator' => 'generation:abc/123',
    'pipe separator' => 'generation:abc|123',
    'dot separator' => 'generation:abc.123',
    'dash separator' => 'generation:abc-123',
    'oversize' => 'generation:igr_'.str_repeat('A', 26),
    'oversize upload' => 'upload:upl_'.str_repeat('A', 26),
    'wrong model prefix' => 'generation:upl_01J4ZZZZZZZZZZZZZZZZZZZZZZ',
    'wrong upload model prefix' => 'upload:igr_01J4ZZZZZZZZZZZZZZZZZZZZZZ',
    'non ulid body' => 'generation:igr_ABC123',
]);

it('accepts the allowlisted internal key identifiers and reaches redis once', function (string $keyId): void {
    $connection = Mockery::mock(Connection::class);
    $connection->shouldReceive('get')->once()->andReturn(str_repeat('k', 32));

    $manager = Mockery::mock(RedisManager::class);
    $manager->shouldReceive('connection')->once()->with('media_keyring')->andReturn($connection);

    $store = new RedisMediaKeyStore($manager, 'media_keyring', 'envai:media:key:test:');

    expect($store->get($keyId))->toBe(str_repeat('k', 32));
})->with([
    'generation prefixed ulid uppercase' => 'generation:igr_01J4ZZZZZZZZZZZZZZZZZZZZZZ',
    'upload prefixed ulid uppercase' => 'upload:upl_01J4ZZZZZZZZZZZZZZZZZZZZZZ',
    'generation prefixed ulid lowercase' => 'generation:igr_01j4zzzzzzzzzzzzzzzzzzzzzz',
    'upload prefixed ulid lowercase' => 'upload:upl_01j4zzzzzzzzzzzzzzzzzzzzzz',
]);
