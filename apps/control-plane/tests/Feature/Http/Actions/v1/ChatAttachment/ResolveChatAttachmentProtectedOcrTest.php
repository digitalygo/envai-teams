<?php

declare(strict_types=1);

use App\Models\ChatAttachment;
use App\Services\ChatAttachments\MessagePreparation;
use App\Services\Wiki\WikiException;
use Illuminate\Database\Events\QueryExecuted;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Queue;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
});

function protectedOcrUrl(): string
{
    return '/api/v1/internal/chat-attachments/resolve';
}

function protectedOcrBody($test, array $ids, array $overrides = []): array
{
    return [
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'message' => 'Read the attachment',
        'attachment_ids' => $ids,
        'idempotency_key' => 'protected-ocr',
        'anonymize' => true,
        ...$overrides,
    ];
}

function protectedOcrCandidate($test, string $format, string $mime, string $name, string $contents, array $overrides = []): ChatAttachment
{
    $id = 'catt_'.Str::ulid();
    $storageKey = 'chat-attachments/'.$test->project->id.'/'.$test->chat->workspace_id.'/'.$test->chat->id.'/'.$id.'/original';
    Storage::disk('attachment-test')->put($storageKey, $contents);
    $metadata = ['format' => $format, 'mime_type' => $mime, ...($overrides['metadata'] ?? [])];

    return ChatAttachment::query()->create([
        'id' => $id,
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'created_by_user_id' => null,
        'workspace_id' => $test->chat->workspace_id,
        'chat_id' => $test->chat->id,
        'idempotency_key' => 'ocr-'.$id,
        'payload_hash' => hash('sha256', $id),
        'original_name' => $name,
        'mime_type' => $mime,
        'byte_size' => strlen($contents),
        'original_sha256' => hash('sha256', $contents),
        'storage_disk' => 'attachment-test',
        'storage_key' => $storageKey,
        'lifecycle' => 'ready',
        'conversion_status' => 'not_required',
        'expires_at' => now()->addDay(),
        'metadata' => $metadata,
        ...array_diff_key($overrides, ['metadata' => true]),
    ]);
}

function protectedOcrPdf($test, array $overrides = []): ChatAttachment
{
    return protectedOcrCandidate($test, 'pdf', 'application/pdf', 'private-contract.pdf', protectedPdfContents([['text' => 'Protected source text']]), $overrides);
}

function protectedOcrWithDerived(ChatAttachment $source, string $text): ChatAttachment
{
    $key = 'chat-attachments/'.$source->project_id.'/'.$source->workspace_id.'/'.$source->chat_id.'/'.$source->id.'/derived';
    Storage::disk('attachment-test')->put($key, $text);
    $source->update([
        'conversion_status' => 'completed',
        'metadata' => [...$source->metadata, 'derived' => ['key' => $key, 'version_id' => null, 'sha256' => hash('sha256', $text), 'bytes' => strlen($text), 'conversion' => ['converter' => 'legacy_text']]],
    ]);

    return $source->fresh();
}

function protectedOcrPrivateFiles(string $inputId): array
{
    return json_decode((string) DB::table('chat_message_inputs')->where('id', $inputId)->value('private_files'), true, 64, JSON_THROW_ON_ERROR);
}

describe('protected OCR attachment admission', function (): void {
    it('keeps the legacy rejection for protected turns while the flag is off', function (): void {
        $source = protectedOcrPdf($this);

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$source->id]))
            ->assertUnprocessable()
            ->assertJsonPath('error.code', 'attachment_anonymization_unsupported');

        expect(DB::table('chat_message_inputs')->count())->toBe(0)
            ->and(Storage::disk('attachment-test')->allFiles('chat-message-inputs'))->toBe([]);
    });

    it('admits an uploaded scan as an internal ocr_text manifest without raw content or spend', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true, 'billing.enabled' => true]);
        $contents = protectedPdfContents([['image' => true]]);
        $upload = $this->withToken($this->token)->withHeader('Idempotency-Key', 'scan-upload')
            ->post($this->base, ['file' => UploadedFile::fake()->createWithContent('private-contract.pdf', $contents)])
            ->assertAccepted()
            ->assertJsonPath('data.lifecycle', 'ready');
        $source = ChatAttachment::query()->findOrFail($upload->json('data.attachment_id'));
        expect(Storage::disk('attachment-test')->getVisibility($source->storage_key))->toBe('private');
        Queue::assertNothingPushed();

        $prepared = $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$source->id]))
            ->assertOk()
            ->assertJsonPath('data.anonymize', true)
            ->assertJsonPath('data.manifest.0.mode', 'ocr_text')
            ->assertJsonPath('data.manifest.0.original_name', 'protected-document')
            ->assertJsonPath('data.manifest.0.mime_type', 'application/pdf')
            ->assertJsonPath('data.manifest.0.revision', 1)
            ->assertJsonPath('data.manifest.0.sha256', hash('sha256', $contents))
            ->assertJsonPath('data.manifest.0.bytes', strlen($contents))
            ->assertJsonPath('data.manifest.0.conversion.status', 'pending');

        expect($prepared->json('data.prepared_input'))->toBe('Read the attachment')
            ->and($prepared->json('data.message'))->toBe('Read the attachment')
            ->and(json_encode($prepared->json(), JSON_THROW_ON_ERROR))->not->toContain('private-contract.pdf');

        $inputId = $prepared->json('data.input_id');
        $row = DB::table('chat_message_inputs')->where('id', $inputId)->firstOrFail();
        $private = protectedOcrPrivateFiles($inputId);

        expect($row->message)->toBe('')
            ->and($row->prepared_input)->toBe('')
            ->and($row->protected_payload)->not->toBeNull()
            ->and($row->snapshot_state)->toBe('ready')
            ->and($private)->toHaveCount(1)
            ->and($private[0]['attachment_id'])->toBe($source->id)
            ->and($private[0]['original_name'])->toBe('protected-document')
            ->and($private[0]['mime_type'])->toBe('application/pdf')
            ->and($private[0]['sha256'])->toBe(hash('sha256', $contents))
            ->and($private[0]['bytes'])->toBe(strlen($contents))
            ->and(Storage::disk('attachment-test')->get($private[0]['storage_key']))->toBe($contents)
            ->and(Storage::disk('attachment-test')->getVisibility($private[0]['storage_key']))->toBe('private');
        $this->assertDatabaseCount('billing_reservations', 0);
        $this->assertDatabaseCount('chat_protected_ocr_attempts', 0);
        Queue::assertNothingPushed();
    });

    it('admits every server-owned supported format', function (string $format, string $mime, string $name): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $contents = 'server-owned '.$format.' bytes';
        $source = protectedOcrCandidate($this, $format, $mime, $name, $contents);

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$source->id]))
            ->assertOk()
            ->assertJsonPath('data.manifest.0.mode', 'ocr_text')
            ->assertJsonPath('data.manifest.0.mime_type', $mime)
            ->assertJsonPath('data.manifest.0.sha256', hash('sha256', $contents))
            ->assertJsonPath('data.prepared_input', 'Read the attachment');
    })->with([
        'docx' => ['docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', 'private.docx'],
        'csv' => ['csv', 'text/csv', 'private.csv'],
        'xlsx' => ['xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet', 'private.xlsx'],
    ]);

    it('rejects unknown formats explicitly without persisting or snapshotting', function (string $format, string $mime, string $name): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $source = protectedOcrCandidate($this, $format, $mime, $name, 'unsupported bytes');

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$source->id]))
            ->assertUnprocessable()
            ->assertJsonPath('error.code', 'attachment_protected_ocr_unsupported_format');

        expect(DB::table('chat_message_inputs')->count())->toBe(0)
            ->and(Storage::disk('attachment-test')->allFiles('chat-message-inputs'))->toBe([]);
    })->with([
        'txt' => ['txt', 'text/plain', 'private.txt'],
        'md' => ['md', 'text/markdown', 'private.md'],
        'mp3' => ['mp3', 'audio/mpeg', 'private.mp3'],
        'mp4' => ['mp4', 'video/mp4', 'private.mp4'],
    ]);

    it('rejects a server-owned format whose recorded mime type disagrees', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $source = protectedOcrCandidate($this, 'pdf', 'text/plain', 'private.pdf', protectedPdfContents([['text' => 'Protected source text']]));

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$source->id]))
            ->assertUnprocessable()
            ->assertJsonPath('error.code', 'attachment_protected_ocr_unsupported_format');

        expect(DB::table('chat_message_inputs')->count())->toBe(0);
    });

    it('never falls back to the legacy derived projection for a converted source', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $source = protectedOcrWithDerived(protectedOcrPdf($this), 'Legacy derived projection text');

        $prepared = $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$source->id]))
            ->assertOk()
            ->assertJsonPath('data.manifest.0.mode', 'ocr_text')
            ->assertJsonPath('data.manifest.0.sha256', $source->original_sha256)
            ->assertJsonPath('data.manifest.0.bytes', $source->byte_size);

        expect($prepared->json('data.prepared_input'))->toBe('Read the attachment')
            ->and(json_encode($prepared->json(), JSON_THROW_ON_ERROR))->not->toContain('Legacy derived projection text');
    });

    it('transitions a legacy uploaded protected PDF only while it stays complete and ready', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $source = protectedOcrPdf($this, ['mode' => 'protected_text', 'conversion_status' => 'completed']);

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$source->id]))
            ->assertOk()
            ->assertJsonPath('data.manifest.0.mode', 'ocr_text')
            ->assertJsonPath('data.manifest.0.original_name', 'protected-document');

        $incomplete = protectedOcrPdf($this, ['mode' => 'protected_text', 'conversion_status' => 'queued']);

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$incomplete->id], ['idempotency_key' => 'incomplete-transition']))
            ->assertConflict()
            ->assertJsonPath('error.code', 'attachment_not_ready');
    });

    it('rejects sources that are not ready or exceed the original limits', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $pending = protectedOcrPdf($this, ['lifecycle' => 'uploaded']);
        $failed = protectedOcrPdf($this, ['lifecycle' => 'ready', 'conversion_status' => 'failed']);
        foreach ([$pending, $failed] as $source) {
            $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$source->id]))
                ->assertConflict()
                ->assertJsonPath('error.code', 'attachment_not_ready');
        }

        config(['chat_attachments.max_original_bytes' => 8]);
        $oversized = protectedOcrPdf($this);
        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$oversized->id], ['idempotency_key' => 'oversized']))
            ->assertUnprocessable()
            ->assertJsonPath('error.code', 'attachment_original_resource_limit');

        config(['chat_attachments.max_original_bytes' => 20971520, 'chat_attachments.max_total_original_bytes' => 8]);
        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$oversized->id], ['idempotency_key' => 'total-limit']))
            ->assertUnprocessable()
            ->assertJsonPath('error.code', 'attachment_original_resource_limit');

        expect(DB::table('chat_message_inputs')->count())->toBe(0);
    });

    it('keeps the native opt-out path unchanged while the flag is on', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $source = uploadChatAttachment($this, 'native-opt-out', 'Native original bytes');

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$source->id], ['anonymize' => false]))
            ->assertOk()
            ->assertJsonPath('data.anonymize', false)
            ->assertJsonPath('data.manifest.0.mode', 'native')
            ->assertJsonPath('data.manifest.0.original_name', 'notes.txt');
    });

    it('replays an accepted ocr_text input without re-enqueueing or falling back to native', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $source = protectedOcrPdf($this);
        $body = protectedOcrBody($this, [$source->id]);
        $first = $this->withToken('attachment-service')->postJson(protectedOcrUrl(), $body)->assertOk();
        DB::table('chat_message_inputs')->where('id', $first->json('data.input_id'))->update(['accepted_at' => now(), 'updated_at' => now()]);

        $replay = $this->withToken('attachment-service')->postJson(protectedOcrUrl(), $body)
            ->assertOk()
            ->assertJsonPath('data.accepted', true)
            ->assertJsonPath('data.input_id', $first->json('data.input_id'))
            ->assertJsonPath('data.turn_id', $first->json('data.turn_id'))
            ->assertJsonPath('data.manifest.0.mode', 'ocr_text');

        expect($replay->json('data.manifest.0.sha256'))->toBe($first->json('data.manifest.0.sha256'))
            ->and(DB::table('chat_message_inputs')->count())->toBe(1);
        Queue::assertNothingPushed();

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), [...$body, 'message' => 'changed'])
            ->assertConflict()
            ->assertJsonPath('error.code', 'idempotency_conflict');

        $read = array_intersect_key($body, array_flip(['project_id', 'api_key_id', 'workspace_id', 'chat_id']));
        $content = ['input_id' => $first->json('data.input_id'), ...array_intersect_key($first->json('data.manifest.0'), array_flip(['attachment_id', 'revision', 'sha256', 'bytes']))];
        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), [...$read, 'content' => $content])
            ->assertNotFound()
            ->assertJsonMissingPath('data.data_base64');
    });

    it('fails closed on replay when the flag is turned off or the opt-in is dropped', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $source = protectedOcrPdf($this);
        $body = protectedOcrBody($this, [$source->id]);
        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), $body)->assertOk();

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), [...$body, 'anonymize' => false])
            ->assertUnprocessable()
            ->assertJsonPath('error.code', 'attachment_anonymization_unsupported');

        config(['chat_attachments.protected_ocr_enabled' => false]);
        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), $body)
            ->assertStatus(426)
            ->assertJsonPath('error.code', 'chat_attachments_unavailable');

        expect(DB::table('chat_message_inputs')->count())->toBe(1);
    });

    it('does not replay a protected OCR input without its sealed payload or past retention', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $body = protectedOcrBody($this, [protectedOcrPdf($this)->id]);
        $first = $this->withToken('attachment-service')->postJson(protectedOcrUrl(), $body)->assertOk();
        $input = DB::table('chat_message_inputs')->where('id', $first->json('data.input_id'));
        $input->update(['created_at' => now()->subDays(2)]);
        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), $body)
            ->assertServiceUnavailable()
            ->assertJsonPath('error.code', 'attachment_input_preparation_pending');

        $input->update(['created_at' => now(), 'protected_payload' => null, 'protected_payload_version' => null]);
        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), $body)
            ->assertServiceUnavailable()
            ->assertJsonPath('error.code', 'attachment_checksum_mismatch')
            ->assertJsonMissingPath('data.message');
    });

    it('replays the same protected input if it appears after the initial lookup', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $body = protectedOcrBody($this, [protectedOcrPdf($this)->id]);
        $first = $this->withToken('attachment-service')->postJson(protectedOcrUrl(), $body)->assertOk();
        $input = DB::table('chat_message_inputs')->where('id', $first->json('data.input_id'));
        $input->update(['idempotency_key' => 'parked-input']);
        DB::listen(function (QueryExecuted $query) use ($input, $body): void {
            if (str_starts_with($query->sql, 'select * from "chat_message_inputs" where "project_id"') && in_array($body['idempotency_key'], $query->bindings, true)) {
                $input->update(['idempotency_key' => $body['idempotency_key']]);
            }
        });

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), $body)
            ->assertOk()
            ->assertExactJson($first->json());
        $this->assertDatabaseCount('chat_message_inputs', 1);
        Queue::assertNothingPushed();
    });

    it('rechecks the original pin inside the preparation transaction', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $source = protectedOcrPdf($this);
        DB::listen(function (QueryExecuted $query) use ($source): void {
            if (str_starts_with($query->sql, 'select * from "chat_attachments"') && ! str_contains($query->sql, 'for update')) {
                $source->update(['original_sha256' => hash('sha256', 'Changed original')]);
            }
        });

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$source->id]))
            ->assertConflict()
            ->assertJsonPath('error.code', 'attachment_checksum_mismatch');
        $this->assertDatabaseCount('chat_message_inputs', 0);
        Queue::assertNothingPushed();
    });

    it('requires an ordered list rather than a keyed attachment object', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $body = protectedOcrBody($this, ['first' => protectedOcrPdf($this)->id]);
        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), $body)
            ->assertUnprocessable()
            ->assertJsonValidationErrors('attachment_ids', 'error.details');
        expect(fn () => app(MessagePreparation::class)->prepare($body))->toThrow(function (WikiException $exception): void {
            expect($exception->errorCode)->toBe('invalid_attachment_ids');
        });
        $this->assertDatabaseCount('chat_message_inputs', 0);
    });

    it('admits several supported originals in the requested order', function (): void {
        config(['chat_attachments.protected_ocr_enabled' => true]);
        $first = protectedOcrCandidate($this, 'csv', 'text/csv', 'first.csv', "a,b\n1,2\n");
        $second = protectedOcrPdf($this);

        $prepared = $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$first->id, $second->id]))
            ->assertOk()
            ->assertJsonPath('data.manifest.0.attachment_id', $first->id)
            ->assertJsonPath('data.manifest.1.attachment_id', $second->id);

        $private = protectedOcrPrivateFiles($prepared->json('data.input_id'));
        expect($private[0]['attachment_id'])->toBe($first->id)
            ->and($private[1]['attachment_id'])->toBe($second->id);

        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$second->id, $first->id]))
            ->assertConflict()
            ->assertJsonPath('error.code', 'idempotency_conflict');
        $this->withToken('attachment-service')->postJson(protectedOcrUrl(), protectedOcrBody($this, [$second->id, $first->id], ['idempotency_key' => 'reordered']))
            ->assertOk()
            ->assertJsonPath('data.manifest.0.attachment_id', $second->id);
    });
});
