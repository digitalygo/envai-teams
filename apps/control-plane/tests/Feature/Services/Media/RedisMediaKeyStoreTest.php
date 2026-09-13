<?php

declare(strict_types=1);

use App\Services\Media\Exceptions\MediaKeyIntegrityException;
use App\Services\Media\Exceptions\MediaKeyNotFoundException;
use App\Services\Media\Exceptions\MediaKeyStoreException;
use App\Services\Media\RedisMediaKeyStore;
use Illuminate\Redis\Connections\Connection;
use Illuminate\Redis\RedisManager;
use Illuminate\Support\Str;

beforeEach(function (): void {
    $host = getenv('ENVAI_MEDIA_KEY_TEST_REDIS_HOST');
    $port = getenv('ENVAI_MEDIA_KEY_TEST_REDIS_PORT');
    $database = getenv('ENVAI_MEDIA_KEY_TEST_REDIS_DB');
    $password = getenv('ENVAI_MEDIA_KEY_TEST_REDIS_PASSWORD');

    if ($host === false || $port === false || $database === false || $host === '' || $port === '' || $database === '') {
        $this->markTestSkipped('Set ENVAI_MEDIA_KEY_TEST_REDIS_HOST, ENVAI_MEDIA_KEY_TEST_REDIS_PORT and ENVAI_MEDIA_KEY_TEST_REDIS_DB to run the isolated media keyring Redis tests.');
    }

    $this->prefix = 'envai:media:key:test:';
    $this->manager = new RedisManager(app(), 'phpredis', [
        'media_keyring' => [
            'host' => $host,
            'port' => (int) $port,
            'database' => (int) $database,
            'password' => $password === false || $password === '' ? null : $password,
            'options' => ['prefix' => ''],
        ],
    ]);

    $this->connection = $this->manager->connection('media_keyring');
    $this->connection->flushdb();
    $this->store = new RedisMediaKeyStore($this->manager, 'media_keyring', $this->prefix);
});

afterEach(function (): void {
    if (isset($this->connection) && $this->connection instanceof Connection) {
        $this->connection->flushdb();
    }
});

it('runs on an isolated redis without persistence', function (): void {
    $save = $this->connection->command('config', ['get', 'save']);
    $appendOnly = $this->connection->command('config', ['get', 'appendonly']);

    expect($save)->toBeArray();
    expect($save['save'] ?? null)->toBe('');
    expect($appendOnly)->toBeArray();
    expect($appendOnly['appendonly'] ?? null)->toBe('no');
});

it('stores a key under the application prefix and rejects overwrite with NX', function (): void {
    $keyId = 'generation:igr_'.(string) Str::ulid();
    $key = random_bytes(32);

    $this->store->put($keyId, $key, new DateTimeImmutable('+2 hours'));

    expect($this->connection->get($this->prefix.$keyId))->toBe($key);

    expect(fn () => $this->store->put($keyId, random_bytes(32), new DateTimeImmutable('+2 hours')))
        ->toThrow(MediaKeyStoreException::class, 'already exists');

    expect($this->connection->get($this->prefix.$keyId))->toBe($key);
});

it('stores the caller absolute expiry through the PXAT primitive', function (): void {
    $keyId = 'generation:igr_'.(string) Str::ulid();
    $expiresAt = new DateTimeImmutable('+2 hours');
    $requestedMilliseconds = ($expiresAt->getTimestamp() * 1000) + (int) $expiresAt->format('v');

    $this->store->put($keyId, random_bytes(32), $expiresAt);

    $absoluteExpiry = (int) $this->connection->command('pexpiretime', [$this->prefix.$keyId]);

    expect(abs($absoluteExpiry - $requestedMilliseconds))->toBeLessThanOrEqual(1);
});

it('reads a key without shifting its absolute expiry', function (): void {
    $keyId = 'generation:igr_'.(string) Str::ulid();
    $key = random_bytes(32);

    $this->store->put($keyId, $key, new DateTimeImmutable('+2 hours'));

    $before = (int) $this->connection->command('pexpiretime', [$this->prefix.$keyId]);
    usleep(1_100_000);

    expect($this->store->get($keyId))->toBe($key);

    $after = (int) $this->connection->command('pexpiretime', [$this->prefix.$keyId]);

    expect($after)->toBe($before);
});

it('deletes a stored key', function (): void {
    $keyId = 'generation:igr_'.(string) Str::ulid();

    $this->store->put($keyId, random_bytes(32), new DateTimeImmutable('+2 hours'));
    $this->store->delete($keyId);

    expect($this->connection->exists($this->prefix.$keyId))->toBe(0);
    expect(fn () => $this->store->get($keyId))->toThrow(MediaKeyNotFoundException::class);
});

it('fails closed once a key expires', function (): void {
    $keyId = 'generation:igr_'.(string) Str::ulid();

    $this->store->put($keyId, random_bytes(32), new DateTimeImmutable('+1 second'));
    usleep(1_400_000);

    expect(fn () => $this->store->get($keyId))->toThrow(MediaKeyNotFoundException::class);
    expect($this->connection->exists($this->prefix.$keyId))->toBe(0);
});

it('fails closed when a key is missing', function (): void {
    expect(fn () => $this->store->get('generation:igr_'.(string) Str::ulid()))
        ->toThrow(MediaKeyNotFoundException::class);
});

it('does not fall back to any durable key after deletion', function (): void {
    $keyId = 'generation:igr_'.(string) Str::ulid();

    $this->store->put($keyId, random_bytes(32), new DateTimeImmutable('+2 hours'));
    $this->store->delete($keyId);

    expect(fn () => $this->store->get($keyId))->toThrow(MediaKeyNotFoundException::class);
    expect($this->connection->keys($this->prefix.$keyId))->toBe([]);
});

it('fails closed when stored key material has the wrong size', function (): void {
    $keyId = 'generation:igr_'.(string) Str::ulid();

    $this->connection->set($this->prefix.$keyId, 'short-material');

    expect(fn () => $this->store->get($keyId))->toThrow(MediaKeyIntegrityException::class);
});

it('rejects key material with the wrong size on put', function (): void {
    expect(fn () => $this->store->put('generation:igr_'.(string) Str::ulid(), 'short', new DateTimeImmutable('+1 hour')))
        ->toThrow(MediaKeyIntegrityException::class);
});

it('refuses to store a key whose expiry has already passed', function (): void {
    expect(fn () => $this->store->put('generation:igr_'.(string) Str::ulid(), random_bytes(32), new DateTimeImmutable('-1 second')))
        ->toThrow(MediaKeyStoreException::class, 'already in the past');
});

it('drops the key exactly at its absolute expiry', function (): void {
    $keyId = 'generation:igr_'.(string) Str::ulid();
    $expiresAt = new DateTimeImmutable('+1 second');

    $this->store->put($keyId, random_bytes(32), $expiresAt);

    while (new DateTimeImmutable < $expiresAt) {
        usleep(50_000);
    }

    expect(fn () => $this->store->get($keyId))->toThrow(MediaKeyNotFoundException::class);
    expect($this->connection->exists($this->prefix.$keyId))->toBe(0);
});
