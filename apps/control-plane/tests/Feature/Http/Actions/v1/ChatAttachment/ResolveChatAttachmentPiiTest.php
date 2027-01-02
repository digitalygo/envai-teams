<?php

declare(strict_types=1);

use App\Services\ChatAttachments\MessagePreparation;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

function piiResolveBody($test, array $overrides = []): array
{
    return [
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'message' => 'Text only',
        'attachment_ids' => [],
        'idempotency_key' => 'pii-message',
        ...$overrides,
    ];
}

function piiResolveUrl(): string
{
    return '/api/v1/internal/chat-attachments/resolve';
}

describe('chat attachment PII options', function (): void {
    it('keeps the legacy payload hash for the default empty dictionary', function (): void {
        $body = piiResolveBody($this, ['message' => 'Legacy text', 'idempotency_key' => 'legacy-hash']);
        $first = $this->withToken('attachment-service')->postJson(piiResolveUrl(), $body)
            ->assertOk()
            ->assertJsonPath('data.anonymize', false);
        $this->postJson(piiResolveUrl(), [...$body, 'anonymize' => false, 'dictionary' => []])
            ->assertOk()
            ->assertJsonPath('data.turn_id', $first->json('data.turn_id'));

        $row = DB::table('chat_message_inputs')->first();

        expect($row)->not->toBeNull()
            ->and($row->payload_hash)->toBe(hash('sha256', json_encode(['Legacy text', []], JSON_THROW_ON_ERROR)))
            ->and(DB::table('chat_message_inputs')->count())->toBe(1);
    });

    it('canonicalizes seed key order for idempotency and never persists the seed', function (): void {
        $dictionary = [
            '[FULLNAME_1]' => 'Mario Rossi',
            '[EMAIL_1]' => 'mario@example.com',
            '[ZIPCODE_3]' => '43121',
        ];
        $body = piiResolveBody($this, [
            'message' => 'Read',
            'idempotency_key' => 'canonical-seed',
            'anonymize' => true,
            'dictionary' => $dictionary,
        ]);
        $first = $this->withToken('attachment-service')->postJson(piiResolveUrl(), $body)
            ->assertOk()
            ->assertJsonPath('data.anonymize', true)
            ->assertJsonMissingPath('data.dictionary')
            ->assertJsonMissingPath('data.seed');
        $this->postJson(piiResolveUrl(), [...$body, 'dictionary' => array_reverse($dictionary, true)])
            ->assertOk()
            ->assertJsonPath('data.turn_id', $first->json('data.turn_id'));

        $row = DB::table('chat_message_inputs')->first();
        $stored = json_encode((array) $row, JSON_THROW_ON_ERROR);

        expect(DB::table('chat_message_inputs')->count())->toBe(1)
            ->and($row->payload_hash)->toHaveLength(64)
            ->and($row->payload_hash)->not->toBe(hash('sha256', json_encode(['Read', []], JSON_THROW_ON_ERROR)))
            ->and($stored)->not->toContain('Mario Rossi')
            ->and($stored)->not->toContain('mario@example.com')
            ->and($row->message)->toBe('')
            ->and($row->prepared_input)->toBe('')
            ->and($row->protected_payload)->not->toBeNull()
            ->and((int) $row->protected_payload_version)->toBe(1);
    });

    it('conflicts when the mode, seed, or model changes for the same idempotency key', function (): void {
        $body = piiResolveBody($this, [
            'message' => 'Mode',
            'idempotency_key' => 'mode-conflict',
            'anonymize' => true,
            'model' => 'vendor/default',
        ]);
        $this->withToken('attachment-service')->postJson(piiResolveUrl(), $body)->assertOk();
        $this->postJson(piiResolveUrl(), [...$body, 'anonymize' => false])
            ->assertConflict()
            ->assertJsonPath('error.code', 'idempotency_conflict');
        $this->postJson(piiResolveUrl(), [...$body, 'dictionary' => ['[EMAIL_1]' => 'changed@example.com']])
            ->assertConflict()
            ->assertJsonPath('error.code', 'idempotency_conflict');
        $this->postJson(piiResolveUrl(), [...$body, 'model' => 'vendor/other'])
            ->assertConflict()
            ->assertJsonPath('error.code', 'idempotency_conflict');
        $this->postJson(piiResolveUrl(), $body)->assertOk();
    });

    it('rejects a non-empty dictionary without a strict opt-in', function (string $key): void {
        $body = piiResolveBody($this, [
            'idempotency_key' => $key,
            'dictionary' => ['[EMAIL_1]' => 'seed@example.com'],
        ]);
        $this->withToken('attachment-service')->postJson(piiResolveUrl(), $body)->assertUnprocessable();
        $this->postJson(piiResolveUrl(), [...$body, 'anonymize' => false])->assertUnprocessable();

        expect(DB::table('chat_message_inputs')->count())->toBe(0);
    })->with(['omitted-mode', 'explicit-false']);

    it('rejects non-boolean anonymize values', function (mixed $anonymize): void {
        $body = piiResolveBody($this, ['anonymize' => $anonymize]);

        $this->withToken('attachment-service')->postJson(piiResolveUrl(), $body)->assertUnprocessable();
        expect(DB::table('chat_message_inputs')->count())->toBe(0);
    })->with([
        'null' => [null],
        'zero' => [0],
        'one' => [1],
        'string-zero' => ['0'],
        'string-one' => ['1'],
        'string-true' => ['true'],
        'array' => [[]],
    ]);

    it('rejects malformed dictionaries', function (): void {
        $dictionaries = [
            null,
            'seed',
            5,
            true,
            [['[EMAIL_1]' => 'nested@example.com']],
            ['[EMAIL_1]' => 5],
            ['[EMAIL_1]' => '   '],
            ['' => 'value@example.com'],
        ];

        foreach ($dictionaries as $index => $dictionary) {
            $body = piiResolveBody($this, [
                'idempotency_key' => 'malformed-'.$index,
                'anonymize' => true,
                'dictionary' => $dictionary,
            ]);
            $this->withToken('attachment-service')->postJson(piiResolveUrl(), $body)->assertUnprocessable();
        }

        expect(DB::table('chat_message_inputs')->count())->toBe(0);
    });

    it('rejects dictionaries beyond the configured bounds', function (): void {
        config(['pii.dictionary.max_entries' => 2]);
        $this->withToken('attachment-service')->postJson(piiResolveUrl(), piiResolveBody($this, [
            'idempotency_key' => 'too-many-entries',
            'anonymize' => true,
            'dictionary' => ['[EMAIL_1]' => 'a@example.com', '[EMAIL_2]' => 'b@example.com', '[EMAIL_3]' => 'c@example.com'],
        ]))->assertUnprocessable();

        config(['pii.dictionary.max_key_length' => 4]);
        $this->postJson(piiResolveUrl(), piiResolveBody($this, [
            'idempotency_key' => 'key-too-long',
            'anonymize' => true,
            'dictionary' => ['[EMAIL_1]' => 'a@example.com'],
        ]))->assertUnprocessable();

        config(['pii.dictionary.max_key_length' => 255, 'pii.dictionary.max_total_value_length' => 5]);
        $this->postJson(piiResolveUrl(), piiResolveBody($this, [
            'idempotency_key' => 'total-too-long',
            'anonymize' => true,
            'dictionary' => ['[EMAIL_1]' => 'abc', '[EMAIL_2]' => 'def'],
        ]))->assertUnprocessable();

        expect(DB::table('chat_message_inputs')->count())->toBe(0);
    });

    it('enforces PII options and dictionary bounds when the preparation service is called directly', function (): void {
        $service = app(MessagePreparation::class);
        $body = piiResolveBody($this, ['idempotency_key' => 'direct-service']);

        foreach ([
            ['anonymize' => 'true'],
            ['anonymize' => 1],
            ['anonymize' => true, 'dictionary' => null],
            ['anonymize' => true, 'dictionary' => 'seed'],
            ['anonymize' => true, 'dictionary' => [['[EMAIL_1]' => 'nested@example.com']]],
            ['anonymize' => true, 'dictionary' => ['[EMAIL_1]' => 5]],
            ['anonymize' => true, 'dictionary' => ['[EMAIL_1]' => '   ']],
            ['anonymize' => true, 'dictionary' => ['' => 'value@example.com']],
            ['dictionary' => ['[EMAIL_1]' => 'value@example.com']],
        ] as $overrides) {
            expect(fn () => $service->prepare([...$body, ...$overrides]))->toThrow(WikiException::class);
        }

        config(['pii.dictionary.max_entries' => 1]);
        expect(fn () => $service->prepare([...$body, 'anonymize' => true, 'dictionary' => ['[EMAIL_1]' => 'a@example.com', '[EMAIL_2]' => 'b@example.com']]))->toThrow(WikiException::class);

        config(['pii.dictionary.max_entries' => 10000, 'pii.dictionary.max_key_length' => 2]);
        expect(fn () => $service->prepare([...$body, 'anonymize' => true, 'dictionary' => ['[EMAIL_1]' => 'a@example.com']]))->toThrow(WikiException::class);

        config(['pii.dictionary.max_key_length' => 255, 'pii.dictionary.max_value_length' => 2]);
        expect(fn () => $service->prepare([...$body, 'anonymize' => true, 'dictionary' => ['[EMAIL_1]' => 'abc']]))->toThrow(WikiException::class);

        config(['pii.dictionary.max_value_length' => 4096, 'pii.dictionary.max_total_value_length' => 2]);
        expect(fn () => $service->prepare([...$body, 'anonymize' => true, 'dictionary' => ['[EMAIL_1]' => 'ab', '[EMAIL_2]' => 'cd']]))->toThrow(WikiException::class);

        expect(DB::table('chat_message_inputs')->count())->toBe(0);
    });

    it('supports converted text attachments while hashing only the seed', function (): void {
        $source = legacyChatAttachment($this);
        convertChatAttachment($source);
        $body = piiResolveBody($this, [
            'message' => 'Read the attachment',
            'attachment_ids' => [$source->id],
            'idempotency_key' => 'attachment-pii',
            'anonymize' => true,
            'dictionary' => ['[FULLNAME_1]' => 'Mario Rossi'],
        ]);
        $response = $this->withToken('attachment-service')->postJson(piiResolveUrl(), $body)
            ->assertOk()
            ->assertJsonPath('data.anonymize', true)
            ->assertJsonPath('data.manifest.0.attachment_id', $source->id);

        expect($response->json('data.prepared_input'))->toContain('Complete source text', $source->id);
        $row = DB::table('chat_message_inputs')->first();
        expect($row->message)->toBe('')
            ->and($row->prepared_input)->toBe('')
            ->and($row->protected_payload)->not->toBeNull()
            ->and(json_encode((array) $row, JSON_THROW_ON_ERROR))->not->toContain('Mario Rossi');
    });

    it('rejects protected native originals early without persisting or snapshotting them', function (): void {
        $native = uploadChatAttachment($this, 'native-protected', 'Sensitive native bytes');
        $body = piiResolveBody($this, [
            'message' => 'Read native attachment',
            'attachment_ids' => [$native->id],
            'idempotency_key' => 'native-protected-pii',
            'anonymize' => true,
        ]);

        $this->withToken('attachment-service')->postJson(piiResolveUrl(), $body)
            ->assertUnprocessable()
            ->assertJsonPath('error.code', 'attachment_anonymization_unsupported');

        expect(DB::table('chat_message_inputs')->count())->toBe(0)
            ->and(Storage::disk('attachment-test')->allFiles('chat-message-inputs'))->toBe([]);
    });

    it('keeps content fetch on the alpha contract and prohibits PII opt-in fields', function (): void {
        $native = uploadChatAttachment($this, 'content-alpha', 'Alpha original bytes');
        $prepared = $this->withToken('attachment-service')->postJson(piiResolveUrl(), piiResolveBody($this, [
            'attachment_ids' => [$native->id],
            'idempotency_key' => 'content-alpha-prepare',
        ]))->assertOk();
        $inputId = $prepared->json('data.input_id');
        $manifest = $prepared->json('data.manifest.0');
        DB::table('chat_message_inputs')->where('id', $inputId)->update(['accepted_at' => now(), 'updated_at' => now()]);

        $contentBase = [
            'project_id' => $this->project->id,
            'api_key_id' => $this->key->id,
            'workspace_id' => $this->workspace->id,
            'chat_id' => $this->chat->id,
            'content' => [
                'input_id' => $inputId,
                'attachment_id' => $manifest['attachment_id'],
                'revision' => $manifest['revision'],
                'sha256' => $manifest['sha256'],
                'bytes' => $manifest['bytes'],
            ],
        ];

        $this->withToken('attachment-service')->postJson(piiResolveUrl(), [...$contentBase, 'anonymize' => true])->assertUnprocessable();
        $this->withToken('attachment-service')->postJson(piiResolveUrl(), [...$contentBase, 'dictionary' => ['[EMAIL_1]' => 'a@example.com']])->assertUnprocessable();
        $this->withToken('attachment-service')->postJson(piiResolveUrl(), $contentBase)
            ->assertOk()
            ->assertJsonMissingPath('data.anonymize')
            ->assertJsonPath('data.data_base64', base64_encode('Alpha original bytes'));
    });
});
