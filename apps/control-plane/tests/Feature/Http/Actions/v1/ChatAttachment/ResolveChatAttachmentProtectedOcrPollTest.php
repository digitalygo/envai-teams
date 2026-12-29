<?php

declare(strict_types=1);

use App\Services\ChatAttachments\ProtectedOcrWork;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\Exceptions;

require_once __DIR__.'/../../../../../Support/ChatAttachmentFixtures.php';

beforeEach(function (): void {
    setupChatAttachments($this);
    config(['chat_attachments.protected_ocr_enabled' => true]);
});

function protectedOcrPollUrl(): string
{
    return '/api/v1/internal/chat-attachments/resolve';
}

function protectedOcrPollBody($test, array $overrides = []): array
{
    return [
        'project_id' => $test->project->id,
        'api_key_id' => $test->key->id,
        'workspace_id' => $test->workspace->id,
        'chat_id' => $test->chat->id,
        'content' => [
            'input_id' => 'cmi_01J00000000000000000000000',
            'attachment_id' => 'catt_01J00000000000000000000000',
            'revision' => 3,
            'sha256' => str_repeat('a', 64),
            'bytes' => 4096,
            'purpose' => 'ocr_text',
            'turn_id' => 'cmpl_01J00000000000000000000000',
            'claim_token' => 'claim-01J00000000000000000000000',
            'fence' => 7,
            ...$overrides,
        ],
    ];
}

function bindProtectedOcrWork(object $captured): void
{
    app()->bind(ProtectedOcrWork::class, fn () => new class($captured)
    {
        public function __construct(private readonly object $captured) {}

        public function poll(array $proof): array
        {
            $this->captured->proof = $proof;

            return $this->captured->result;
        }
    });
}

function protectedOcrWorkResult(array $overrides = []): array
{
    return [
        'status' => 'pending',
        'input_id' => 'cmi_01J00000000000000000000000',
        'attachment_id' => 'catt_01J00000000000000000000000',
        'revision' => 3,
        'sha256' => str_repeat('a', 64),
        'bytes' => 4096,
        'turn_id' => 'cmpl_01J00000000000000000000000',
        ...$overrides,
    ];
}

describe('protected OCR worker polling over the existing service route', function (): void {
    it('sends the exact reserve proof and returns the worker status without text', function (string $status): void {
        $captured = (object) ['proof' => null, 'result' => protectedOcrWorkResult(['status' => $status, 'text' => 'Internal work data'])];
        bindProtectedOcrWork($captured);

        $response = $this->withToken('attachment-service')->postJson(protectedOcrPollUrl(), protectedOcrPollBody($this))
            ->assertOk()
            ->assertJsonPath('data.status', $status)
            ->assertJsonPath('data.input_id', 'cmi_01J00000000000000000000000')
            ->assertJsonPath('data.attachment_id', 'catt_01J00000000000000000000000')
            ->assertJsonPath('data.revision', 3)
            ->assertJsonPath('data.sha256', str_repeat('a', 64))
            ->assertJsonPath('data.bytes', 4096)
            ->assertJsonPath('data.turn_id', 'cmpl_01J00000000000000000000000')
            ->assertJsonMissingPath('data.text');

        expect($response->headers->get('Cache-Control'))->toContain('no-store')
            ->and(array_keys($captured->proof))->toBe(['project_id', 'api_key_id', 'workspace_id', 'chat_id', 'input_id', 'attachment_id', 'revision', 'original_sha256', 'original_bytes', 'turn_id', 'claim_token', 'fence'])
            ->and($captured->proof)->toBe([
                'project_id' => $this->project->id,
                'api_key_id' => $this->key->id,
                'workspace_id' => $this->workspace->id,
                'chat_id' => $this->chat->id,
                'input_id' => 'cmi_01J00000000000000000000000',
                'attachment_id' => 'catt_01J00000000000000000000000',
                'revision' => 3,
                'original_sha256' => str_repeat('a', 64),
                'original_bytes' => 4096,
                'turn_id' => 'cmpl_01J00000000000000000000000',
                'claim_token' => 'claim-01J00000000000000000000000',
                'fence' => 7,
            ]);
    })->with(['pending', 'failed']);

    it('returns the worker text only when the worker reports ready', function (): void {
        $result = protectedOcrWorkResult(['status' => 'ready', 'text' => 'Recognized text']);
        $captured = (object) ['proof' => null, 'result' => [...$result, 'revision' => '3', 'bytes' => '4096']];
        bindProtectedOcrWork($captured);

        $response = $this->withToken('attachment-service')->postJson(protectedOcrPollUrl(), protectedOcrPollBody($this, ['revision' => '3', 'bytes' => '4096', 'fence' => '7']))
            ->assertOk()
            ->assertExactJson(['data' => $result]);

        expect($response->headers->get('Cache-Control'))->toContain('no-store')
            ->and($captured->proof['fence'])->toBe(7);
    });

    it('never returns worker fields outside the documented contract', function (): void {
        $captured = (object) ['proof' => null, 'result' => protectedOcrWorkResult(['status' => 'pending', 'data_base64' => 'cmF3', 'attempt_id' => 'pcr_1'])];
        bindProtectedOcrWork($captured);

        $this->withToken('attachment-service')->postJson(protectedOcrPollUrl(), protectedOcrPollBody($this))
            ->assertOk()
            ->assertJsonMissingPath('data.data_base64')
            ->assertJsonMissingPath('data.attempt_id');
    });

    it('fails closed when the worker response breaks the contract', function (array $result): void {
        $captured = (object) ['proof' => null, 'result' => $result];
        bindProtectedOcrWork($captured);

        $this->withToken('attachment-service')->postJson(protectedOcrPollUrl(), protectedOcrPollBody($this))
            ->assertStatus(503)
            ->assertJsonPath('error.code', 'attachment_input_preparation_pending');
    })->with([
        'unknown status' => [protectedOcrWorkResult(['status' => 'unknown'])],
        'missing status' => [['input_id' => 'cmi_1', 'attachment_id' => 'catt_1', 'revision' => 1, 'sha256' => str_repeat('a', 64), 'bytes' => 1, 'turn_id' => 'cmpl_1']],
        'missing turn' => [protectedOcrWorkResult(['turn_id' => ''])],
        'non numeric revision' => [protectedOcrWorkResult(['revision' => 'three'])],
        'ready without text' => [protectedOcrWorkResult(['status' => 'ready'])],
        'ready from another turn' => [protectedOcrWorkResult(['status' => 'ready', 'turn_id' => 'cmpl_other', 'text' => 'Other work data'])],
        'ready from another attachment revision' => [protectedOcrWorkResult(['status' => 'ready', 'revision' => 4, 'text' => 'Other work data'])],
    ]);

    it('returns a fixed retryable error when the poll database is unavailable', function (): void {
        config(['app.debug' => true]);
        Exceptions::fake();
        $work = Mockery::mock();
        $work->shouldReceive('poll')->once()->andThrow(new QueryException(
            'synthetic-connection',
            'synthetic statement ?',
            ['synthetic-binding'],
            new RuntimeException('Synthetic database outage'),
        ));
        app()->instance(ProtectedOcrWork::class, $work);

        $this->withToken('attachment-service')->postJson(protectedOcrPollUrl(), protectedOcrPollBody($this))
            ->assertServiceUnavailable()
            ->assertExactJson(['error' => [
                'code' => 'attachment_input_preparation_pending',
                'type' => 'attachment_input_preparation_pending',
                'message' => 'attachment input preparation pending',
            ]]);

        Exceptions::assertNotReported(QueryException::class);
    });

    it('requires the service bearer and never accepts a project key', function (): void {
        $captured = (object) ['proof' => null, 'result' => protectedOcrWorkResult()];
        bindProtectedOcrWork($captured);

        $this->flushHeaders();
        $this->postJson(protectedOcrPollUrl(), protectedOcrPollBody($this))->assertForbidden();
        $this->withToken('wrong')->postJson(protectedOcrPollUrl(), protectedOcrPollBody($this))->assertForbidden();
        $this->withToken($this->token)->postJson(protectedOcrPollUrl(), protectedOcrPollBody($this))->assertForbidden();

        expect($captured->proof)->toBeNull();
    });

    it('rejects a poll without the exact turn fence parameters or with prohibited fields', function (): void {
        $captured = (object) ['proof' => null, 'result' => protectedOcrWorkResult()];
        bindProtectedOcrWork($captured);

        foreach (['turn_id', 'claim_token', 'fence'] as $missing) {
            $content = protectedOcrPollBody($this)['content'];
            unset($content[$missing]);
            $this->withToken('attachment-service')->postJson(protectedOcrPollUrl(), [...protectedOcrPollBody($this), 'content' => $content])->assertUnprocessable();
        }

        foreach (['message' => '', 'anonymize' => true, 'attachment_ids' => [], 'idempotency_key' => null, 'dictionary' => [], 'model' => 'model', 'reasoning_effort' => 'high', 'native_tasks' => false, 'strict_model' => false, 'user_id' => null] as $field => $value) {
            $this->withToken('attachment-service')->postJson(protectedOcrPollUrl(), [...protectedOcrPollBody($this), $field => $value])
                ->assertUnprocessable()
                ->assertJsonValidationErrors($field, 'error.details');
        }

        foreach (['purpose' => 'unknown', 'bytes' => 0, 'fence' => 0, 'sha256' => 'invalid'] as $field => $value) {
            $this->withToken('attachment-service')->postJson(protectedOcrPollUrl(), protectedOcrPollBody($this, [$field => $value]))
                ->assertUnprocessable()
                ->assertJsonValidationErrors('content.'.$field, 'error.details');
        }

        expect($captured->proof)->toBeNull();
    });

    it('fails closed when the protected OCR flag is off', function (): void {
        $captured = (object) ['proof' => null, 'result' => protectedOcrWorkResult()];
        bindProtectedOcrWork($captured);
        config(['chat_attachments.protected_ocr_enabled' => false]);

        $this->withToken('attachment-service')->postJson(protectedOcrPollUrl(), protectedOcrPollBody($this))
            ->assertStatus(426)
            ->assertJsonPath('error.code', 'chat_attachments_unavailable');

        expect($captured->proof)->toBeNull();
    });
});
