<?php

declare(strict_types=1);

use App\Models\SigningKey;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

describe('SigningKey', function (): void {
    it('uses signing_keys as table name', function (): void {
        expect((new SigningKey)->getTable())->toBe('signing_keys');
    });

    it('uses sig_ prefix for its 30 character key', function (): void {
        $signingKey = SigningKey::factory()->create();

        $id = $signingKey->getKey();

        expect($id)->toBeString();
        expect($id)->toStartWith('sig_');
        expect($id)->toHaveLength(30);
        expect(Str::isUlid(substr($id, 4)))->toBeTrue();
    });

    it('does not mass assign id', function (): void {
        $signingKey = new SigningKey([
            'id' => 'sig_'.(string) Str::ulid(),
            'algorithm' => 'EdDSA',
        ]);

        expect($signingKey->getKey())->toBeNull();
        expect($signingKey->algorithm)->toBe('EdDSA');
    });

    it('mass assigns fillable attributes', function (): void {
        $signingKey = new SigningKey([
            'algorithm' => 'EdDSA',
            'public_key' => 'public pem',
            'private_key' => 'private pem',
            'is_active' => true,
            'activated_at' => now(),
        ]);

        expect($signingKey->algorithm)->toBe('EdDSA');
        expect($signingKey->public_key)->toBe('public pem');
        expect($signingKey->private_key)->toBe('private pem');
        expect($signingKey->is_active)->toBeTrue();
        expect($signingKey->activated_at)->toBeInstanceOf(DateTimeInterface::class);
    });

    it('defaults algorithm to EdDSA at the database level', function (): void {
        $id = SigningKey::prefix().'_'.(string) Str::ulid();

        DB::table('signing_keys')->insert([
            'id' => $id,
            'public_key' => 'public pem',
            'private_key' => 'private pem',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(SigningKey::query()->find($id)->algorithm)->toBe('EdDSA');
    });

    it('defaults is_active to false at the database level', function (): void {
        $id = SigningKey::prefix().'_'.(string) Str::ulid();

        DB::table('signing_keys')->insert([
            'id' => $id,
            'public_key' => 'public pem',
            'private_key' => 'private pem',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(SigningKey::query()->find($id)->is_active)->toBeFalse();
    });

    it('casts is_active to boolean', function (): void {
        $signingKey = SigningKey::factory()->active()->create();

        $fresh = $signingKey->fresh();

        expect($fresh->is_active)->toBeTrue();
        expect($fresh->is_active)->toBeBool();
    });

    it('casts activated_at to datetime', function (): void {
        $signingKey = SigningKey::factory()->active()->create();

        $fresh = $signingKey->fresh();

        expect($fresh->activated_at)->toBeInstanceOf(DateTimeInterface::class);
    });

    it('hides private key material from array representation', function (): void {
        $signingKey = SigningKey::factory()->create();

        expect($signingKey->toArray())->not->toHaveKey('private_key');
        expect($signingKey->toArray())->not->toHaveKey('execution_private_key_envelope');
        expect($signingKey->toArray())->toHaveKey('public_key');
    });

    it('defines a partial unique index on active keys', function (): void {
        $indexes = collect(Schema::getIndexes('signing_keys'))->keyBy('name');

        expect($indexes->has('signing_keys_active_unique'))->toBeTrue();
        expect($indexes->get('signing_keys_active_unique')['unique'])->toBeTrue();
    });

    it('defines the expected columns with algorithm and is_active defaults', function (): void {
        $columns = collect(Schema::getColumns('signing_keys'))->keyBy('name');

        expect($columns->keys()->all())->toBe([
            'id',
            'algorithm',
            'public_key',
            'private_key',
            'is_active',
            'activated_at',
            'created_at',
            'updated_at',
            'execution_private_key_envelope',
        ]);
        expect($columns->get('algorithm')['default'])->toBe("'EdDSA'::character varying");
        expect($columns->get('is_active')['default'])->toBe('false');
        expect($columns->get('is_active')['nullable'])->toBeFalse();
        expect($columns->get('activated_at')['nullable'])->toBeTrue();
        expect($columns->get('execution_private_key_envelope')['nullable'])->toBeTrue();
    });

    it('defines no foreign keys', function (): void {
        expect(Schema::getForeignKeys('signing_keys'))->toBe([]);
    });

    it('rejects a second active key', function (): void {
        SigningKey::factory()->active()->create();

        expect(fn () => SigningKey::factory()->active()->create())->toThrow(QueryException::class);
    });

    it('allows multiple inactive keys', function (): void {
        SigningKey::factory()->create();
        SigningKey::factory()->create();

        expect(SigningKey::query()->count())->toBe(2);
    });
});
