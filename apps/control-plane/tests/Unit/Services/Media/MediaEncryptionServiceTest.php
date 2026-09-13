<?php

declare(strict_types=1);

use App\Services\Media\Data\EncryptedObject;
use App\Services\Media\Data\MediaEncryptionEnvelope;
use App\Services\Media\Exceptions\MediaEncryptionException;
use App\Services\Media\MediaEncryptionService;

function mediaCipherFlipLastByte(string $envelope): string
{
    $decoded = base64_decode($envelope, true);
    assert(is_string($decoded));

    $position = strlen($decoded) - 1;
    $decoded[$position] = $decoded[$position] === "\x00" ? "\x01" : "\x00";

    return base64_encode($decoded);
}

function mediaCipherNonce(string $envelope): string
{
    $decoded = base64_decode($envelope, true);
    assert(is_string($decoded));

    return substr($decoded, 1, 12);
}

beforeEach(function (): void {
    $this->cipher = new MediaEncryptionService;
    $this->key = random_bytes(32);
    $this->otherKey = random_bytes(32);
});

describe('string and json envelopes', function (): void {
    it('roundtrips a database string under one scope', function (): void {
        $envelope = $this->cipher->encryptString('provider payload', $this->key, 'generation-1', 'request_payload');

        expect($this->cipher->decryptString($envelope, $this->key, 'generation-1', 'request_payload'))
            ->toBe('provider payload');
    });

    it('roundtrips a json payload', function (): void {
        $payload = ['prompt' => 'a cat', 'variants' => [1, 2]];
        $envelope = $this->cipher->encryptJson($payload, $this->key, 'generation-2', 'effective_payload');

        expect($this->cipher->decryptJson($envelope, $this->key, 'generation-2', 'effective_payload'))
            ->toBe($payload);
    });

    it('rejects a decrypted json payload that is not an object', function (): void {
        $envelope = $this->cipher->encryptString('not json', $this->key, 'generation-3', 'result_payload');

        expect(fn () => $this->cipher->decryptJson($envelope, $this->key, 'generation-3', 'result_payload'))
            ->toThrow(MediaEncryptionException::class, 'could not be decoded');
    });

    it('rejects a decrypted json scalar payload', function (): void {
        $envelope = $this->cipher->encryptString('123', $this->key, 'generation-3', 'result_payload');

        expect(fn () => $this->cipher->decryptJson($envelope, $this->key, 'generation-3', 'result_payload'))
            ->toThrow(MediaEncryptionException::class, 'is not an object');
    });

    it('rejects a json payload that cannot be encoded', function (): void {
        expect(fn () => $this->cipher->encryptJson(['bad' => "\xB1\x31"], $this->key, 'generation-3', 'result_payload'))
            ->toThrow(MediaEncryptionException::class, 'could not be encoded');
    });

    it('contains no plaintext in the base64 envelope', function (): void {
        $plaintext = 'plaintext-marker-abc123';
        $envelope = $this->cipher->encryptString($plaintext, $this->key, 'generation-4', 'prompt');

        expect($envelope)->not->toContain($plaintext);
        expect(base64_decode($envelope, true))->not->toContain($plaintext);
    });
});

describe('object bytes', function (): void {
    it('roundtrips raw object bytes with content-free metadata', function (): void {
        $bytes = random_bytes(64);
        $encrypted = $this->cipher->encryptObject($bytes, $this->key, 'generation-5', 'artifact:primary');

        expect($encrypted)->toBeInstanceOf(EncryptedObject::class);
        expect($encrypted->ciphertext)->not->toBe($bytes);
        expect($encrypted->envelope->toArray())->toHaveKeys(['version', 'algorithm', 'nonce', 'tag']);
        expect($encrypted->envelope->algorithm)->toBe(MediaEncryptionEnvelope::ALGORITHM);
        expect(json_encode($encrypted->envelope->toArray()))->not->toContain(base64_encode($bytes));

        expect($this->cipher->decryptObject($encrypted, $this->key, 'generation-5', 'artifact:primary'))
            ->toBe($bytes);
    });

    it('roundtrips the envelope metadata through an array', function (): void {
        $envelope = new MediaEncryptionEnvelope(
            MediaEncryptionEnvelope::VERSION,
            MediaEncryptionEnvelope::ALGORITHM,
            base64_encode(random_bytes(12)),
            base64_encode(random_bytes(16)),
        );

        expect(MediaEncryptionEnvelope::fromArray($envelope->toArray())->toArray())->toBe($envelope->toArray());
    });

    it('rejects malformed envelope metadata', function (): void {
        expect(fn () => MediaEncryptionEnvelope::fromArray(['version' => 1]))
            ->toThrow(MediaEncryptionException::class, 'metadata is malformed');
    });

    it('rejects unsupported envelope metadata algorithms', function (): void {
        expect(fn () => MediaEncryptionEnvelope::fromArray([
            'version' => 1,
            'algorithm' => 'aes-128-cbc',
            'nonce' => base64_encode(random_bytes(12)),
            'tag' => base64_encode(random_bytes(16)),
        ]))->toThrow(MediaEncryptionException::class, 'algorithm is unsupported');
    });

    it('rejects an unsupported algorithm at decryption time', function (): void {
        $encrypted = new EncryptedObject('ciphertext', new MediaEncryptionEnvelope(
            1,
            'aes-128-cbc',
            base64_encode(random_bytes(12)),
            base64_encode(random_bytes(16)),
        ));

        expect(fn () => $this->cipher->decryptObject($encrypted, $this->key, 'generation-6', 'artifact'))
            ->toThrow(MediaEncryptionException::class, 'algorithm is unsupported');
    });

    it('rejects malformed nonce metadata', function (): void {
        $encrypted = new EncryptedObject('ciphertext', new MediaEncryptionEnvelope(
            1,
            MediaEncryptionEnvelope::ALGORITHM,
            base64_encode(random_bytes(8)),
            base64_encode(random_bytes(16)),
        ));

        expect(fn () => $this->cipher->decryptObject($encrypted, $this->key, 'generation-7', 'artifact'))
            ->toThrow(MediaEncryptionException::class, 'nonce is malformed');
    });

    it('fails on a tampered object ciphertext', function (): void {
        $encrypted = $this->cipher->encryptObject('object bytes', $this->key, 'generation-7', 'artifact:primary');
        $ciphertext = $encrypted->ciphertext;
        $position = strlen($ciphertext) - 1;
        $ciphertext[$position] = $ciphertext[$position] === "\x00" ? "\x01" : "\x00";
        $tampered = new EncryptedObject($ciphertext, $encrypted->envelope);

        expect(fn () => $this->cipher->decryptObject($tampered, $this->key, 'generation-7', 'artifact:primary'))
            ->toThrow(MediaEncryptionException::class, 'decryption failed');
    });

    it('fails on object decryption with the wrong key', function (): void {
        $encrypted = $this->cipher->encryptObject('object bytes', $this->key, 'generation-7', 'artifact:primary');

        expect(fn () => $this->cipher->decryptObject($encrypted, $this->otherKey, 'generation-7', 'artifact:primary'))
            ->toThrow(MediaEncryptionException::class, 'decryption failed');
    });
});

describe('data key wrapping', function (): void {
    it('roundtrips a staged upload data key under a generation key', function (): void {
        $dataKey = $this->cipher->generateKey();
        $wrapped = $this->cipher->wrapDataKey($dataKey, $this->key, 'upload-1', 'staged-upload-data-key');

        expect($wrapped)->not->toContain($dataKey);
        expect($this->cipher->unwrapDataKey($wrapped, $this->key, 'upload-1', 'staged-upload-data-key'))
            ->toBe($dataKey);
    });

    it('rejects a data key with an invalid size', function (): void {
        expect(fn () => $this->cipher->wrapDataKey('short', $this->key, 'upload-2', 'data-key'))
            ->toThrow(MediaEncryptionException::class, 'data key material has an invalid size');
    });

    it('rejects an unwrapped payload with an invalid size', function (): void {
        $wrapped = $this->cipher->encryptString('short', $this->key, 'upload-3', 'data-key');

        expect(fn () => $this->cipher->unwrapDataKey($wrapped, $this->key, 'upload-3', 'data-key'))
            ->toThrow(MediaEncryptionException::class, 'data key has an invalid size');
    });
});

describe('authenticated binding', function (): void {
    it('generates random 32 byte keys', function (): void {
        $first = $this->cipher->generateKey();
        $second = $this->cipher->generateKey();

        expect(strlen($first))->toBe(32);
        expect(strlen($second))->toBe(32);
        expect($first)->not->toBe($second);
    });

    it('uses a fresh nonce for every encryption', function (): void {
        $first = $this->cipher->encryptString('same', $this->key, 'generation-8', 'prompt');
        $second = $this->cipher->encryptString('same', $this->key, 'generation-8', 'prompt');

        expect(mediaCipherNonce($first))->not->toBe(mediaCipherNonce($second));
        expect($first)->not->toBe($second);
    });

    it('fails with the wrong key', function (): void {
        $envelope = $this->cipher->encryptString('secret', $this->key, 'generation-9', 'prompt');

        expect(fn () => $this->cipher->decryptString($envelope, $this->otherKey, 'generation-9', 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'decryption failed');
    });

    it('fails with the wrong scope id', function (): void {
        $envelope = $this->cipher->encryptString('secret', $this->key, 'generation-10', 'prompt');

        expect(fn () => $this->cipher->decryptString($envelope, $this->key, 'generation-11', 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'decryption failed');
    });

    it('fails with the wrong field identity', function (): void {
        $envelope = $this->cipher->encryptString('secret', $this->key, 'generation-12', 'prompt');

        expect(fn () => $this->cipher->decryptString($envelope, $this->key, 'generation-12', 'result_payload'))
            ->toThrow(MediaEncryptionException::class, 'decryption failed');
    });

    it('requires a scope and identity', function (): void {
        expect(fn () => $this->cipher->encryptString('secret', $this->key, '', 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'scope and identity are required');

        expect(fn () => $this->cipher->encryptString('secret', $this->key, 'generation-13', ''))
            ->toThrow(MediaEncryptionException::class, 'scope and identity are required');
    });

    it('does not collide delimiter variants of the scope and identity', function (): void {
        $pipeSplit = $this->cipher->encryptString('secret', $this->key, 'generation|1', 'prompt');
        $pipeJoined = $this->cipher->encryptString('secret', $this->key, 'generation', '1|prompt');

        expect(fn () => $this->cipher->decryptString($pipeSplit, $this->key, 'generation', '1|prompt'))
            ->toThrow(MediaEncryptionException::class, 'decryption failed');

        expect(fn () => $this->cipher->decryptString($pipeJoined, $this->key, 'generation|1', 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'decryption failed');
    });

    it('does not collide binary variants of the scope and identity', function (): void {
        $embedded = $this->cipher->encryptString('secret', $this->key, "generation\x00|1", 'prompt');
        $shifted = $this->cipher->encryptString('secret', $this->key, "generation\x00", '1|prompt');

        expect(fn () => $this->cipher->decryptString($embedded, $this->key, "generation\x00", '1|prompt'))
            ->toThrow(MediaEncryptionException::class, 'decryption failed');

        expect(fn () => $this->cipher->decryptString($shifted, $this->key, "generation\x00|1", 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'decryption failed');
    });

    it('rejects keys with an invalid size', function (): void {
        expect(fn () => $this->cipher->encryptString('secret', 'short', 'generation-14', 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'key material has an invalid size');

        $envelope = $this->cipher->encryptString('secret', $this->key, 'generation-14', 'prompt');

        expect(fn () => $this->cipher->decryptString($envelope, 'short', 'generation-14', 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'key material has an invalid size');
    });
});

describe('fail closed on tampering and malformed input', function (): void {
    it('fails on a tampered ciphertext', function (): void {
        $envelope = $this->cipher->encryptString('secret', $this->key, 'generation-15', 'prompt');

        expect(fn () => $this->cipher->decryptString(mediaCipherFlipLastByte($envelope), $this->key, 'generation-15', 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'decryption failed');
    });

    it('fails on malformed base64', function (): void {
        expect(fn () => $this->cipher->decryptString('not base64 %%', $this->key, 'generation-16', 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'envelope is malformed');
    });

    it('fails on a truncated envelope', function (): void {
        $envelope = $this->cipher->encryptString('secret', $this->key, 'generation-17', 'prompt');
        $truncated = base64_encode(substr((string) base64_decode($envelope, true), 0, 10));

        expect(fn () => $this->cipher->decryptString($truncated, $this->key, 'generation-17', 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'envelope is malformed');
    });

    it('fails on an unsupported envelope version', function (): void {
        $envelope = base64_encode(chr(9).random_bytes(28));

        expect(fn () => $this->cipher->decryptString($envelope, $this->key, 'generation-18', 'prompt'))
            ->toThrow(MediaEncryptionException::class, 'version is unsupported');
    });

    it('fails on an unsupported object envelope version', function (): void {
        $encrypted = new EncryptedObject('ciphertext', new MediaEncryptionEnvelope(
            9,
            MediaEncryptionEnvelope::ALGORITHM,
            base64_encode(random_bytes(12)),
            base64_encode(random_bytes(16)),
        ));

        expect(fn () => $this->cipher->decryptObject($encrypted, $this->key, 'generation-19', 'artifact'))
            ->toThrow(MediaEncryptionException::class, 'version is unsupported');
    });
});
