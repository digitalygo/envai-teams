<?php

declare(strict_types=1);

use App\Models\WikiOperationFile;
use App\Models\Workspace;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\SourceSummaryService;
use App\Services\Wiki\WikiException;
use Illuminate\Database\Eloquent\JsonEncodingException;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    $this->workspace = Workspace::factory()->create();
    $this->source = WikiFixtures::source($this->workspace);
    $this->operation = WikiFixtures::operation($this->workspace);
    $this->assignment = WikiFixtures::assign($this->operation, $this->source);
    $this->actor = WikiFixtures::actor($this->operation);
    $this->service = app(SourceSummaryService::class);
    $this->arguments = ['file_id' => $this->source->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true];
});

it('creates a checkpoint exactly once and never authorizes repeated inference', function (): void {
    $first = $this->service->begin($this->actor, $this->arguments);
    expect($first)->toMatchArray(['status' => 'submitting', 'invoke' => true, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'source_checksum' => $this->source->ffs_checksum])
        ->and($first['owner_nonce'])->toMatch('/^wsn_[0-7][0-9a-hjkmnp-tv-z]{25}$/i')
        ->and($this->assignment->fresh()->source_summary['status'])->toBe('submitting');
    $second = $this->service->begin($this->actor, $this->arguments);
    expect($second['invoke'])->toBeFalse()
        ->and($second['owner_nonce'])->toBe($first['owner_nonce'])
        ->and($this->assignment->fresh()->source_summary['description'])->toBeNull();
});

it('completes a ready summary with bound owner source model prompt invocation and immutable description', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $complete = ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_fixture', 'description' => '  Authoritative catalog description.  ', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')];
    $ready = $this->service->complete($this->actor, $complete);
    expect($ready)->toMatchArray(['status' => 'ready', 'description' => 'Authoritative catalog description.', 'invocation_id' => 'ainv_fixture'])
        ->and($this->service->authoritativeDescription($this->actor, $this->source->id, 'Authoritative catalog description.'))->toBe('Authoritative catalog description.');
    $again = $this->service->complete($this->actor, $complete);
    expect($again['status'])->toBe('ready')->and($again['description'])->toBe('Authoritative catalog description.');
    expect(fn () => $this->service->complete($this->actor, [...$complete, 'description' => 'Rewritten by subagent']))->toThrow(WikiException::class, 'summary ready conflict');
});

it('rejects incomplete or mismatched ownership source and binding', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $base = ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_fixture', 'description' => 'Description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')];
    expect(fn () => $this->service->complete($this->actor, [...$base, 'owner_nonce' => 'wsn_'.Str::ulid()]))->toThrow(WikiException::class, 'summary owner mismatch');
    expect(fn () => $this->service->complete($this->actor, [...$base, 'source_checksum' => str_repeat('b', 64)]))->toThrow(WikiException::class, 'summary source changed');
    expect(fn () => $this->service->complete($this->actor, [...$base, 'model' => 'other/model']))->toThrow(WikiException::class, 'summary binding mismatch');
    expect(fn () => $this->service->complete($this->actor, [...$base, 'prompt_version' => 'other-prompt']))->toThrow(WikiException::class, 'summary binding mismatch');
    expect(fn () => $this->service->complete($this->actor, [...$base, 'description' => '']))->toThrow(WikiException::class, 'summary description invalid');
    expect(fn () => $this->service->complete($this->actor, [...$base, 'description' => str_repeat('x', (int) config('wiki.summary_max_description_chars') + 1)]))->toThrow(WikiException::class, 'summary description invalid');
    expect(fn () => $this->service->complete($this->actor, [...$base, 'description' => "Description\0hidden"]))->toThrow(WikiException::class, 'summary description invalid');
    expect(fn () => $this->service->complete($this->actor, [...$base, 'description' => "bad\xC3\x28"]))->toThrow(WikiException::class, 'summary description invalid');
    expect(fn () => $this->service->complete($this->actor, [...$base, 'invocation_id' => '']))->toThrow(WikiException::class, 'summary invocation invalid');
    $this->source->update(['ffs_checksum' => hash('sha256', 'changed source')]);
    expect(fn () => $this->service->complete($this->actor, $base))->toThrow(WikiException::class, 'summary source changed');
    $this->source->update(['ffs_checksum' => $checkpoint['source_checksum'], 'source_revision' => 2]);
    expect(fn () => $this->service->complete($this->actor, $base))->toThrow(WikiException::class, 'summary source changed');
});

it('rejects completion after source withdrawal or an expired operation fence', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $complete = ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_fixture', 'description' => 'Description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')];
    app(SourceStagingService::class)->withdraw($this->workspace->id, $this->source->id);
    expect(fn () => $this->service->complete($this->actor, $complete))->toThrow(WikiException::class, 'source withdrawn');
    $this->operation->update(['fence' => 2]);
    expect(fn () => $this->service->complete($this->actor, $complete))->toThrow(WikiException::class, 'lease lost');
});

it('records failed and unknown outcomes idempotently and never downgrades ready', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $failure = ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'status' => 'outcome_unknown', 'invocation_id' => 'ainv_fixture', 'error_code' => 'provider_outcome_unknown', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')];
    expect($this->service->fail($this->actor, $failure))->toMatchArray(['status' => 'outcome_unknown', 'error_code' => 'provider_outcome_unknown']);
    expect($this->service->fail($this->actor, $failure)['status'])->toBe('outcome_unknown');
    expect(fn () => $this->service->fail($this->actor, [...$failure, 'error_code' => 'different']))->toThrow(WikiException::class, 'summary state conflict');
    expect($this->service->begin($this->actor, $this->arguments)['invoke'])->toBeFalse();

    $second = WikiFixtures::source($this->workspace);
    $secondAssignment = WikiFixtures::assign($this->operation, $second, 2);
    $secondBegin = $this->service->begin($this->actor, ['file_id' => $second->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true]);
    $this->service->complete($this->actor, ['file_id' => $second->id, 'owner_nonce' => $secondBegin['owner_nonce'], 'source_checksum' => $secondBegin['source_checksum'], 'invocation_id' => 'ainv_second', 'description' => 'Ready description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]);
    expect($this->service->fail($this->actor, ['file_id' => $second->id, 'owner_nonce' => $secondBegin['owner_nonce'], 'source_checksum' => $secondBegin['source_checksum'], 'status' => 'failed', 'error_code' => 'summary_failed', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]))->toMatchArray(['status' => 'ready', 'description' => 'Ready description']);
    expect($secondAssignment->fresh()->source_summary['status'])->toBe('ready');
});

it('rejects tampered persisted checkpoints and unsafe roles', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $this->service->complete($this->actor, ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_fixture', 'description' => 'Description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]);
    $tampered = $this->assignment->fresh()->source_summary;
    $tampered['description'] = 'Tampered description';
    $this->assignment->update(['source_summary' => $tampered]);
    expect(fn () => $this->service->begin($this->actor, $this->arguments))->toThrow(WikiException::class, 'summary checkpoint invalid');
    expect(fn () => $this->service->authoritativeDescription($this->actor, $this->source->id, null))->toThrow(WikiException::class, 'summary checkpoint invalid');
    $this->assignment->update(['source_summary' => [...$tampered, 'source_checksum' => 'not-a-checksum']]);
    expect(fn () => $this->service->begin($this->actor, $this->arguments))->toThrow(WikiException::class, 'summary checkpoint invalid');

    $otherWorkspace = Workspace::factory()->create();
    $outbox = WikiFixtures::operation($otherWorkspace, 'outbox');
    $outboxSource = WikiFixtures::source($otherWorkspace);
    WikiFixtures::assign($outbox, $outboxSource);
    $outboxActor = WikiFixtures::actor($outbox);
    expect(fn () => $this->service->begin($outboxActor, ['file_id' => $outboxSource->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true]))->toThrow(WikiException::class, 'forbidden wiki action');
});

it('exposes the dedicated bounded summary configuration', function (): void {
    $model = (string) config('wiki.summary_model');
    $prompt = (string) config('wiki.summary_prompt_version');
    expect($model)->toBe('scaledown/summarize')
        ->and($prompt)->not->toBeEmpty()->and(strlen($prompt))->toBeLessThanOrEqual(64)
        ->and((int) config('wiki.summary_max_description_chars'))->toBeGreaterThan(0)
        ->and((int) config('wiki.summary_max_description_chars'))->toBeLessThanOrEqual(20000);
});

it('does not create a submitting intent without a summarizer and still reuses ready work', function (): void {
    expect(fn () => $this->service->begin($this->actor, [...$this->arguments, 'invocable' => false]))->toThrow(WikiException::class, 'summary provider unavailable');
    expect($this->assignment->fresh()->source_summary)->toBeNull();
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $this->service->complete($this->actor, ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_fixture', 'description' => 'Ready description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]);
    $ready = $this->service->begin($this->actor, [...$this->arguments, 'invocable' => false]);
    expect($ready['status'])->toBe('ready')->and($ready['invoke'])->toBeFalse()->and($ready['description'])->toBe('Ready description');
});

it('rejects unapproved summary models and empty prompt configuration', function (): void {
    config(['wiki.summary_model' => 'scaledown/extract']);
    expect(fn () => $this->service->begin($this->actor, $this->arguments))->toThrow(WikiException::class, 'summary configuration invalid');
    config(['wiki.summary_model' => 'scaledown/summarize', 'wiki.summary_prompt_version' => '   ']);
    expect(fn () => $this->service->begin($this->actor, $this->arguments))->toThrow(WikiException::class, 'summary configuration invalid');
});

it('requires a valid ready description hash revision UTF-8 and no NUL', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $this->service->complete($this->actor, ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_fixture', 'description' => 'Description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]);
    $ready = $this->assignment->fresh()->source_summary;
    $invalid = [
        'missing hash' => [...$ready, 'description_sha256' => null],
        'wrong hash' => [...$ready, 'description_sha256' => hash('sha256', 'other')],
        'missing revision' => [...$ready, 'source_revision' => null],
        'zero revision' => [...$ready, 'source_revision' => 0],
    ];
    foreach ($invalid as $checkpointData) {
        $this->assignment->update(['source_summary' => $checkpointData]);
        expect(fn () => $this->service->begin($this->actor, $this->arguments))->toThrow(WikiException::class, 'summary checkpoint invalid');
    }
    expect(fn () => DB::transaction(fn () => $this->assignment->update(['source_summary' => [...$ready, 'description' => "bad\xC3\x28", 'description_sha256' => hash('sha256', "bad\xC3\x28")]])))->toThrow(JsonEncodingException::class);
    expect(fn () => DB::transaction(fn () => $this->assignment->update(['source_summary' => [...$ready, 'description' => "bad\0description", 'description_sha256' => hash('sha256', "bad\0description")]])))->toThrow(QueryException::class);
    $this->assignment->update(['source_summary' => $ready]);
    expect($this->service->authoritativeDescription($this->actor, $this->source->id, 'Description'))->toBe('Description');
});

it('applies configured model and prompt binding to the authoritative description', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $this->service->complete($this->actor, ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_fixture', 'description' => 'Description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]);
    config(['wiki.summary_prompt_version' => 'other-prompt']);
    expect(fn () => $this->service->authoritativeDescription($this->actor, $this->source->id, 'Description'))->toThrow(WikiException::class, 'summary binding mismatch');
    config(['wiki.summary_prompt_version' => 'wiki-summary-v1', 'wiki.summary_model' => 'scaledown/extract']);
    expect(fn () => $this->service->authoritativeDescription($this->actor, $this->source->id, 'Description'))->toThrow(WikiException::class, 'summary configuration invalid');
});

it('keeps configuration changes fail-closed without authorizing new inference', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    config(['wiki.summary_prompt_version' => 'other-prompt']);
    expect(fn () => $this->service->begin($this->actor, ['file_id' => $this->source->id, 'model' => config('wiki.summary_model'), 'prompt_version' => 'other-prompt', 'invocable' => true]))->toThrow(WikiException::class, 'summary binding mismatch');
    expect($this->assignment->fresh()->source_summary['status'])->toBe('submitting')
        ->and($this->assignment->fresh()->source_summary['owner_nonce'])->toBe($checkpoint['owner_nonce']);
});

it('rejects fail replay with a different invocation id and applies withdrawal precedence', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $failure = ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'status' => 'failed', 'invocation_id' => 'ainv_a', 'error_code' => 'summary_failed', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')];
    expect($this->service->fail($this->actor, $failure)['status'])->toBe('failed');
    expect($this->service->fail($this->actor, $failure)['status'])->toBe('failed');
    expect(fn () => $this->service->fail($this->actor, [...$failure, 'invocation_id' => 'ainv_b']))->toThrow(WikiException::class, 'summary state conflict');

    $withdrawn = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($this->operation, $withdrawn, 2);
    $withdrawnBegin = $this->service->begin($this->actor, ['file_id' => $withdrawn->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true]);
    app(SourceStagingService::class)->withdraw($this->workspace->id, $withdrawn->id);
    expect(fn () => $this->service->fail($this->actor, ['file_id' => $withdrawn->id, 'owner_nonce' => $withdrawnBegin['owner_nonce'], 'source_checksum' => $withdrawnBegin['source_checksum'], 'status' => 'failed', 'error_code' => 'summary_failed', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]))->toThrow(WikiException::class, 'source withdrawn');
});

it('rejects cross-workspace access and clears every assignment for a deleted source', function (): void {
    $otherWorkspace = Workspace::factory()->create();
    $otherOperation = WikiFixtures::operation($otherWorkspace);
    $otherActor = WikiFixtures::actor($otherOperation);
    expect(fn () => $this->service->begin($otherActor, $this->arguments))->toThrow(WikiException::class, 'file not assigned');

    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $this->service->complete($this->actor, ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_first', 'description' => 'First description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]);
    $this->operation->update(['status' => 'completed']);
    $secondOperation = WikiFixtures::operation($this->workspace);
    WikiFixtures::assign($secondOperation, $this->source);
    $secondActor = WikiFixtures::actor($secondOperation);
    $secondCheckpoint = $this->service->begin($secondActor, ['file_id' => $this->source->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version'), 'invocable' => true]);
    $this->service->complete($secondActor, ['file_id' => $this->source->id, 'owner_nonce' => $secondCheckpoint['owner_nonce'], 'source_checksum' => $secondCheckpoint['source_checksum'], 'invocation_id' => 'ainv_second', 'description' => 'Second description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]);
    $this->service->clearForSource($this->workspace->id, $this->source->id);
    expect($this->assignment->fresh()->source_summary)->toBeNull()
        ->and(WikiOperationFile::query()->where('operation_id', $secondOperation->id)->where('file_id', $this->source->id)->value('source_summary'))->toBeNull();
});
