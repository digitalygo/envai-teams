<?php

declare(strict_types=1);

use App\Models\AiInvocation;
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
    $description = '  Authoritative catalog description.  ';
    $complete = ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_fixture', 'description' => $description, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')];
    $ready = $this->service->complete($this->actor, $complete);
    expect($ready)->toMatchArray(['status' => 'ready', 'description' => $description, 'invocation_id' => 'ainv_fixture'])
        ->and($this->assignment->fresh()->source_summary['description_sha256'])->toBe(hash('sha256', $description))
        ->and($this->service->authoritativeDescription($this->actor, $this->source->id, $description))->toBe($description);
    $again = $this->service->complete($this->actor, $complete);
    expect($again['status'])->toBe('ready')->and($again['description'])->toBe($description);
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

it('exposes the approved summary model and v2 prompt policy', function (): void {
    $model = (string) config('wiki.summary_model');
    $prompt = (string) config('wiki.summary_prompt_version');
    expect($model)->toBe('scaledown/summarize')
        ->and($prompt)->toBe('wiki-summary-v2')
        ->and(config()->has('wiki.summary_max_description_chars'))->toBeFalse();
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

it('reuses a legacy v1 ready checkpoint under the active v2 policy', function (): void {
    config(['wiki.summary_prompt_version' => 'wiki-summary-v1']);
    $legacyArguments = [...$this->arguments, 'prompt_version' => 'wiki-summary-v1'];
    $checkpoint = $this->service->begin($this->actor, $legacyArguments);
    $description = '  Legacy catalog description.  ';
    $this->service->complete($this->actor, ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_legacy', 'description' => $description, 'model' => config('wiki.summary_model'), 'prompt_version' => 'wiki-summary-v1']);
    config(['wiki.summary_prompt_version' => 'wiki-summary-v2']);
    $reused = $this->service->begin($this->actor, [...$this->arguments, 'invocable' => true]);
    expect($reused)->toMatchArray(['status' => 'ready', 'invoke' => false, 'model' => 'scaledown/summarize', 'prompt_version' => 'wiki-summary-v1', 'invocation_id' => 'ainv_legacy', 'description' => $description])
        ->and($this->service->authoritativeDescription($this->actor, $this->source->id, $description))->toBe($description)
        ->and($this->assignment->fresh()->source_summary['prompt_version'])->toBe('wiki-summary-v1')
        ->and($this->assignment->fresh()->source_summary['description'])->toBe($description);
    expect(fn () => $this->service->begin($this->actor, [...$this->arguments, 'prompt_version' => 'unrelated-prompt']))->toThrow(WikiException::class, 'summary binding mismatch');
});

it('rejects an unrelated requested prompt without modifying an existing intent', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    expect(fn () => $this->service->begin($this->actor, ['file_id' => $this->source->id, 'model' => config('wiki.summary_model'), 'prompt_version' => 'unrelated-prompt', 'invocable' => true]))->toThrow(WikiException::class, 'summary binding mismatch');
    expect($this->assignment->fresh()->source_summary['status'])->toBe('submitting')
        ->and($this->assignment->fresh()->source_summary['owner_nonce'])->toBe($checkpoint['owner_nonce'])
        ->and($this->assignment->fresh()->source_summary['prompt_version'])->toBe('wiki-summary-v2');
});

it('finishes legacy in-flight work with its stored provenance after the active policy changes', function (): void {
    config(['wiki.summary_prompt_version' => 'wiki-summary-v1']);
    $legacyArguments = [...$this->arguments, 'prompt_version' => 'wiki-summary-v1'];
    $checkpoint = $this->service->begin($this->actor, $legacyArguments);
    $description = " \t".str_repeat('界', 12001)."\n\n".str_repeat('é', 12001)." \n";
    config(['wiki.summary_prompt_version' => 'wiki-summary-v2']);
    $ready = $this->service->complete($this->actor, ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_legacy', 'description' => $description]);
    expect($ready)->toMatchArray(['status' => 'ready', 'model' => 'scaledown/summarize', 'prompt_version' => 'wiki-summary-v1', 'description' => $description])
        ->and($this->assignment->fresh()->source_summary['description_sha256'])->toBe(hash('sha256', $description));
    expect(fn () => $this->service->complete($this->actor, ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_legacy', 'description' => $description, 'model' => 'scaledown/summarize', 'prompt_version' => 'wiki-summary-v2']))->toThrow(WikiException::class, 'summary binding mismatch');

    config(['wiki.summary_prompt_version' => 'wiki-summary-v1']);
    $failedSource = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($this->operation, $failedSource, 2);
    $failedCheckpoint = $this->service->begin($this->actor, [...$legacyArguments, 'file_id' => $failedSource->id]);
    config(['wiki.summary_prompt_version' => 'wiki-summary-v2']);
    $failed = $this->service->fail($this->actor, ['file_id' => $failedSource->id, 'owner_nonce' => $failedCheckpoint['owner_nonce'], 'source_checksum' => $failedCheckpoint['source_checksum'], 'status' => 'outcome_unknown', 'invocation_id' => 'ainv_unknown', 'error_code' => 'provider_outcome_unknown']);
    expect($failed)->toMatchArray(['status' => 'outcome_unknown', 'model' => 'scaledown/summarize', 'prompt_version' => 'wiki-summary-v1', 'invocation_id' => 'ainv_unknown']);
    expect(fn () => $this->service->fail($this->actor, ['file_id' => $failedSource->id, 'owner_nonce' => $failedCheckpoint['owner_nonce'], 'source_checksum' => $failedCheckpoint['source_checksum'], 'status' => 'outcome_unknown', 'invocation_id' => 'ainv_unknown', 'error_code' => 'provider_outcome_unknown', 'model' => 'scaledown/summarize', 'prompt_version' => 'wiki-summary-v2']))->toThrow(WikiException::class, 'summary binding mismatch');
});

it('does not reset legacy submitting and terminal outcomes under the active v2 policy', function (): void {
    config(['wiki.summary_prompt_version' => 'wiki-summary-v1']);
    $legacyArguments = [...$this->arguments, 'prompt_version' => 'wiki-summary-v1'];
    $submitting = $this->service->begin($this->actor, $legacyArguments);
    config(['wiki.summary_prompt_version' => 'wiki-summary-v2']);
    $reusedSubmitting = $this->service->begin($this->actor, [...$this->arguments, 'invocable' => true]);
    expect($reusedSubmitting)->toMatchArray(['status' => 'submitting', 'invoke' => false, 'prompt_version' => 'wiki-summary-v1', 'owner_nonce' => $submitting['owner_nonce']]);

    foreach ([['failed', 'summary_output_too_large'], ['outcome_unknown', 'provider_outcome_unknown']] as $index => [$status, $errorCode]) {
        config(['wiki.summary_prompt_version' => 'wiki-summary-v1']);
        $source = WikiFixtures::source($this->workspace);
        WikiFixtures::assign($this->operation, $source, $index + 2);
        $checkpoint = $this->service->begin($this->actor, [...$legacyArguments, 'file_id' => $source->id]);
        $this->service->fail($this->actor, ['file_id' => $source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'status' => $status, 'error_code' => $errorCode, 'model' => 'scaledown/summarize', 'prompt_version' => 'wiki-summary-v1']);
        config(['wiki.summary_prompt_version' => 'wiki-summary-v2']);
        $reused = $this->service->begin($this->actor, [...$this->arguments, 'file_id' => $source->id, 'invocable' => true]);
        expect($reused)->toMatchArray(['status' => $status, 'invoke' => false, 'prompt_version' => 'wiki-summary-v1', 'owner_nonce' => $checkpoint['owner_nonce'], 'error_code' => $errorCode]);
    }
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
    expect($secondCheckpoint)->toMatchArray(['invoke' => false, 'status' => 'ready', 'invocation_id' => 'ainv_first', 'description' => 'First description']);
    expect($this->service->authoritativeDescription($secondActor, $this->source->id, 'First description'))->toBe('First description');
    expect(fn () => $this->service->complete($secondActor, ['file_id' => $this->source->id, 'owner_nonce' => $secondCheckpoint['owner_nonce'], 'source_checksum' => $secondCheckpoint['source_checksum'], 'invocation_id' => 'ainv_second', 'description' => 'Second description', 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]))->toThrow(WikiException::class, 'summary ready conflict');
    $this->service->clearForSource($this->workspace->id, $this->source->id);
    expect($this->assignment->fresh()->source_summary)->toBeNull()
        ->and(WikiOperationFile::query()->where('operation_id', $secondOperation->id)->where('file_id', $this->source->id)->value('source_summary'))->toBeNull();
});

it('pins fallback to Mistral and preserves historical model binding on recovery', function (): void {
    $fallback = [...$this->arguments, 'model' => 'mistralai/mistral-5-flash'];
    $checkpoint = $this->service->begin($this->actor, $fallback);
    expect($checkpoint)->toMatchArray(['invoke' => true, 'model' => 'mistralai/mistral-5-flash']);
    $complete = ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'invocation_id' => 'ainv_fallback', 'description' => "  First.\n\nSecond.  ", 'model' => 'mistralai/mistral-5-flash', 'prompt_version' => config('wiki.summary_prompt_version')];
    expect(fn () => $this->service->complete($this->actor, [...$complete, 'model' => 'scaledown/summarize']))->toThrow(WikiException::class, 'summary binding mismatch');
    expect($this->service->complete($this->actor, $complete))->toMatchArray(['status' => 'ready', 'model' => 'mistralai/mistral-5-flash', 'description' => $complete['description']]);
    expect($this->service->begin($this->actor, $this->arguments))->toMatchArray(['invoke' => false, 'status' => 'ready', 'model' => 'mistralai/mistral-5-flash']);
});

it('does not re-admit an uncertain source revision in a new operation after fallback selection', function (): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $this->service->fail($this->actor, ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'status' => 'outcome_unknown', 'invocation_id' => 'ainv_unknown', 'error_code' => 'provider_outcome_unknown', 'model' => 'scaledown/summarize', 'prompt_version' => config('wiki.summary_prompt_version')]);
    $this->operation->update(['status' => 'failed']);
    $next = WikiFixtures::operation($this->workspace);
    $assignment = WikiFixtures::assign($next, $this->source);
    $actor = WikiFixtures::actor($next);
    expect($this->service->begin($actor, [...$this->arguments, 'model' => 'mistralai/mistral-5-flash']))->toMatchArray(['invoke' => false, 'model' => 'scaledown/summarize', 'status' => 'outcome_unknown']);
    expect($assignment->fresh()->source_summary)->toBeNull()->and($this->assignment->fresh()->source_summary['invocation_id'])->toBe('ainv_unknown');
    $fresh = WikiFixtures::source($this->workspace);
    WikiFixtures::assign($next, $fresh, 2);
    expect($this->service->begin($actor, [...$this->arguments, 'file_id' => $fresh->id, 'model' => 'mistralai/mistral-5-flash']))->toMatchArray(['invoke' => true, 'model' => 'mistralai/mistral-5-flash']);
});

it('allows a new operation after a proven terminal 429 but not a failed label for uncertain 502 or foreign invocation', function (string $ledgerStatus, string $ledgerCode, bool $exactFile, bool $retry): void {
    $checkpoint = $this->service->begin($this->actor, $this->arguments);
    $invocation = AiInvocation::query()->create([
        'id' => 'ainv_'.Str::ulid(), 'attempt_id' => 'iat_'.Str::ulid(), 'logical_request_id' => 'lrq_'.Str::ulid(),
        'actor_user_id' => null, 'project_id' => $this->operation->project_id, 'api_key_id' => $this->operation->api_key_id,
        'workspace_id' => $this->workspace->id, 'origin_type' => 'wiki_operation', 'origin_id' => $this->operation->id,
        'phase' => 'inbox', 'purpose' => 'wiki_summary', 'provider' => 'openrouter', 'provider_account' => 'fixture',
        'requested_model' => 'scaledown/summarize', 'status' => $ledgerStatus, 'error_code' => $ledgerCode,
        'metadata' => ['file_id' => $exactFile ? $this->source->id : 'wsrc_'.Str::ulid()], 'usage' => [],
        'started_at' => now()->subSecond(), 'finished_at' => now(), 'owner_token' => 'owner_'.Str::ulid(), 'revision' => 1,
    ]);
    $this->service->fail($this->actor, ['file_id' => $this->source->id, 'owner_nonce' => $checkpoint['owner_nonce'], 'source_checksum' => $checkpoint['source_checksum'], 'status' => 'failed', 'invocation_id' => $invocation->id, 'error_code' => 'summary_provider_failed', 'model' => 'scaledown/summarize', 'prompt_version' => config('wiki.summary_prompt_version')]);
    $this->operation->update(['status' => 'failed']);
    $next = WikiFixtures::operation($this->workspace);
    $assignment = WikiFixtures::assign($next, $this->source);
    $result = $this->service->begin(WikiFixtures::actor($next), [...$this->arguments, 'model' => 'mistralai/mistral-5-flash']);
    expect($result['invoke'])->toBe($retry)
        ->and($result['model'])->toBe($retry ? 'mistralai/mistral-5-flash' : 'scaledown/summarize')
        ->and($assignment->fresh()->source_summary !== null)->toBe($retry)
        ->and($this->assignment->fresh()->source_summary['invocation_id'])->toBe($invocation->id);
})->with([
    'definitive 429' => ['failed', 'http_429', true, true],
    'uncertain 502' => ['outcome_unknown', 'http_502', true, false],
    'mislabelled 502' => ['failed', 'http_502', true, false],
    'wrong file' => ['failed', 'http_429', false, false],
]);
