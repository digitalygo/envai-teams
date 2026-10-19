<?php

declare(strict_types=1);

use App\Models\Workspace;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\SourceSummaryService;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Str;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    $this->workspace = Workspace::factory()->create();
    $this->source = WikiFixtures::source($this->workspace);
    $this->operation = WikiFixtures::operation($this->workspace);
    $this->assignment = WikiFixtures::assign($this->operation, $this->source);
    $this->actor = WikiFixtures::actor($this->operation);
    $this->service = app(SourceSummaryService::class);
    $this->arguments = ['file_id' => $this->source->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')];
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
    expect(fn () => $this->service->complete($this->actor, [...$base, 'invocation_id' => '']))->toThrow(WikiException::class, 'summary invocation invalid');
    $this->source->update(['ffs_checksum' => hash('sha256', 'changed source')]);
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
    $secondBegin = $this->service->begin($this->actor, ['file_id' => $second->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]);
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
    expect(fn () => $this->service->begin($outboxActor, ['file_id' => $outboxSource->id, 'model' => config('wiki.summary_model'), 'prompt_version' => config('wiki.summary_prompt_version')]))->toThrow(WikiException::class, 'forbidden wiki action');
});

it('exposes the dedicated bounded summary configuration', function (): void {
    $model = (string) config('wiki.summary_model');
    $prompt = (string) config('wiki.summary_prompt_version');
    expect($model)->not->toBeEmpty()->and(strlen($model))->toBeLessThanOrEqual(255)
        ->and($prompt)->not->toBeEmpty()->and(strlen($prompt))->toBeLessThanOrEqual(64)
        ->and((int) config('wiki.summary_max_description_chars'))->toBeGreaterThan(0)
        ->and((int) config('wiki.summary_max_description_chars'))->toBeLessThanOrEqual(20000);
});
