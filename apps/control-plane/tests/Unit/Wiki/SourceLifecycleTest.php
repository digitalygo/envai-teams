<?php

declare(strict_types=1);

use App\Models\FileConversionJob;
use App\Models\WikiCategoryEntry;
use App\Models\WikiSource;
use App\Models\WikiWebhookEvent;
use App\Models\Workspace;
use App\Services\Wiki\CatalogService;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\SourceLifecycleService;
use App\Services\Wiki\SourceStagingService;
use App\Services\Wiki\WikiActor;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Storage;
use Illuminate\Support\Str;
use Tests\Support\MemoryManagedFilesystem;
use Tests\Support\WikiFixtures;

beforeEach(function (): void {
    Storage::fake('wiki-test');
    $this->workspace = Workspace::factory()->create();
    $this->filesystem = new MemoryManagedFilesystem;
    app()->instance(ManagedFilesystem::class, $this->filesystem);
    $this->source = WikiFixtures::source($this->workspace);
    Storage::disk('wiki-test')->put($this->source->storage_key, 'text');
    $this->service = app(SourceLifecycleService::class);
});

it('confirms assigned inbox path only after reference and verified move and emits once', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $assignment = WikiFixtures::assign($operation, $this->source);
    $actor = WikiFixtures::actor($operation);
    expect(fn () => $this->service->confirmInbox($actor, 'inbox/not-assigned.md'))->toThrow(WikiException::class, 'file not assigned');
    expect(fn () => $this->service->confirmInbox($actor, $assignment->assigned_path))->toThrow(WikiException::class, 'raw reference missing');
    app(CatalogService::class)->createWithRaw($this->workspace->id, $this->source->id, 'Topic', 'Topic description', 'Source');
    expect($this->service->resolve($actor, ['path' => $assignment->assigned_path]))->toMatchArray(['file_id' => $this->source->id, 'has_reference' => true]);
    expect($this->service->confirmInbox($actor, $assignment->assigned_path)['status'])->toBe('succeeded');
    expect($this->source->fresh()->lifecycle)->toBe('raw')->and($this->source->fresh()->ffs_revision)->toBe(2);
    expect(WikiWebhookEvent::query()->first()->event_type)->toBe('wiki.inbox.file.processed');
    expect($this->service->confirmInbox($actor, $assignment->assigned_path)['status'])->toBe('succeeded');
    expect($this->filesystem->mutationCalls)->toBe(1)->and(WikiWebhookEvent::query()->count())->toBe(1);
});

it('lets staging win a race after FFS commit without resurrecting indexed RAW', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $assignment = WikiFixtures::assign($operation, $this->source);
    $actor = WikiFixtures::actor($operation);
    app(CatalogService::class)->createWithRaw($this->workspace->id, $this->source->id, 'Topic', 'Topic description', 'Source');
    $this->filesystem->duringMutation = fn () => app(SourceStagingService::class)->withdraw($this->workspace->id, $this->source->id);
    expect($this->service->confirmInbox($actor, $assignment->assigned_path)['status'])->toBe('withdrawn');
    expect($this->source->fresh()->lifecycle)->toBe('outbox')->and($this->source->fresh()->ffs_revision)->toBe(2);
    expect(WikiWebhookEvent::query()->count())->toBe(0)->and(WikiCategoryEntry::query()->count())->toBe(0);
    expect($this->service->confirmInbox($actor, $assignment->assigned_path)['status'])->toBe('withdrawn');
    expect(fn () => $this->service->resolve($actor, ['file_id' => $this->source->id]))->toThrow(WikiException::class, 'source withdrawn');
});

it('rejects stale worker finalization even when remote storage already committed', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $assignment = WikiFixtures::assign($operation, $this->source);
    app(CatalogService::class)->createWithRaw($this->workspace->id, $this->source->id, 'Topic', 'Topic description', 'Source');
    $this->filesystem->duringMutation = fn () => $operation->update(['fence' => 2, 'claim_token' => 'new-worker']);
    expect(fn () => $this->service->confirmInbox(WikiFixtures::actor($operation), $assignment->assigned_path))->toThrow(WikiException::class, 'lease lost');
    expect($this->source->fresh()->lifecycle)->toBe('inbox')->and(WikiWebhookEvent::query()->count())->toBe(0);
});

it('deletes both representations with resumable checkpoints before a single deleted event', function (): void {
    app(SourceStagingService::class)->withdraw($this->workspace->id, $this->source->id);
    $operation = WikiFixtures::operation($this->workspace, 'outbox');
    $assignment = WikiFixtures::assign($operation, $this->source->fresh());
    $actor = WikiFixtures::actor($operation);
    $this->filesystem->failMutation = true;
    expect(fn () => $this->service->confirmOutbox($actor, $this->source->id))->toThrow(WikiException::class, 'storage outcome unknown');
    Storage::disk('wiki-test')->assertMissing($this->source->storage_key);
    expect($this->source->fresh()->lifecycle)->toBe('deleting')->and($this->source->fresh()->original_deleted_at)->not->toBeNull()->and(WikiWebhookEvent::query()->count())->toBe(0);
    $this->filesystem->failMutation = false;
    expect($this->service->confirmOutbox($actor, $this->source->id)['status'])->toBe('succeeded');
    expect($this->source->fresh()->lifecycle)->toBe('deleted')->and($this->source->fresh()->markdown_deleted_at)->not->toBeNull();
    expect($this->service->confirmOutbox($actor, $this->source->id)['status'])->toBe('succeeded');
    expect(WikiWebhookEvent::query()->count())->toBe(1)->and(WikiWebhookEvent::query()->first()->event_type)->toBe('wiki.outbox.file.deleted');
});

it('removes derived summary content when source deletion completes', function (): void {
    $inbox = WikiFixtures::operation($this->workspace);
    $inboxAssignment = WikiFixtures::assign($inbox, $this->source);
    $inboxAssignment->update(['source_summary' => ['status' => 'ready', 'owner_nonce' => 'wsn_'.Str::ulid(), 'source_checksum' => $this->source->ffs_checksum, 'source_revision' => 1, 'model' => 'scaledown/summarize', 'prompt_version' => 'wiki-summary-v1', 'invocation_id' => 'ainv_fixture', 'description' => 'Derived description', 'description_sha256' => hash('sha256', 'Derived description'), 'error_code' => null]]);
    $inbox->update(['status' => 'completed']);
    app(SourceStagingService::class)->withdraw($this->workspace->id, $this->source->id);
    $outbox = WikiFixtures::operation($this->workspace, 'outbox');
    WikiFixtures::assign($outbox, $this->source->fresh());
    expect($this->service->confirmOutbox(WikiFixtures::actor($outbox), $this->source->id)['status'])->toBe('succeeded');
    expect($inboxAssignment->fresh()->source_summary)->toBeNull();
});

it('blocks final deletion while a conversion owns a live claim and rejects unwithdrawn sources', function (): void {
    $operation = WikiFixtures::operation($this->workspace, 'outbox');
    WikiFixtures::assign($operation, $this->source);
    $actor = WikiFixtures::actor($operation);
    expect(fn () => $this->service->confirmOutbox($actor, $this->source->id))->toThrow(WikiException::class, 'source not withdrawn');
    app(SourceStagingService::class)->withdraw($this->workspace->id, $this->source->id);
    FileConversionJob::query()->create(['file_id' => $this->source->id, 'status' => 'running', 'converter' => 'native', 'converter_version' => '1', 'mutation_id' => 'convert-test', 'lease_expires_at' => now()->addMinute()]);
    expect(fn () => $this->service->confirmOutbox($actor, $this->source->id))->toThrow(WikiException::class, 'conversion pending');
});

it('repairs database acknowledgement from persisted receipt after a crash', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $assignment = WikiFixtures::assign($operation, $this->source);
    app(CatalogService::class)->createWithRaw($this->workspace->id, $this->source->id, 'Topic', 'Topic description', 'Source');
    $fail = true;
    WikiSource::saving(function ($source) use (&$fail): void {
        if ($source->lifecycle === 'raw' && $fail) {
            $fail = false;
            throw new RuntimeException('simulated_database_crash');
        }
    });
    expect(fn () => $this->service->confirmInbox(WikiFixtures::actor($operation), $assignment->assigned_path))->toThrow(RuntimeException::class, 'simulated_database_crash');
    expect($this->source->fresh()->lifecycle)->toBe('inbox');
    expect($this->service->confirmInbox(WikiFixtures::actor($operation), $assignment->assigned_path)['status'])->toBe('succeeded');
    expect($this->filesystem->mutationCalls)->toBe(1)->and(WikiWebhookEvent::query()->count())->toBe(1);
});

it('resumes the same queued conversion barrier and fences old creates before deleted event', function (): void {
    $this->source->update(['ffs_handle' => null, 'ffs_revision' => null, 'ffs_checksum' => null, 'lifecycle' => 'uploaded', 'conversion_status' => 'queued']);
    FileConversionJob::query()->create(['file_id' => $this->source->id, 'converter' => 'native', 'converter_version' => '1', 'mutation_id' => 'conversion-not-started']);
    app(SourceStagingService::class)->withdraw($this->workspace->id, $this->source->id);
    $operation = WikiFixtures::operation($this->workspace, 'outbox');
    WikiFixtures::assign($operation, $this->source);
    $actor = WikiFixtures::actor($operation);
    $this->filesystem->barrierQueued = true;
    expect(fn () => $this->service->confirmOutbox($actor, $this->source->id))->toThrow(WikiException::class, 'conversion pending');
    expect(fn () => $this->service->confirmOutbox($actor, $this->source->id))->toThrow(WikiException::class, 'conversion pending');
    expect($this->filesystem->barrierRequests[0])->toBe($this->filesystem->barrierRequests[1]);
    expect(WikiWebhookEvent::query()->count())->toBe(0);
    $this->filesystem->barrierQueued = false;
    expect($this->service->confirmOutbox($actor, $this->source->id)['status'])->toBe('succeeded');
    expect($this->source->fresh()->metadata['conversion_creation_fenced'])->toBeTrue()->and($this->source->fresh()->lifecycle)->toBe('deleted');
    expect(array_unique($this->filesystem->barrierRequests))->toHaveCount(1);
});

it('discovers a conversion commit receipt before deletion even when its projection was lost', function (): void {
    $this->source->update(['ffs_handle' => null, 'ffs_revision' => null, 'ffs_checksum' => null]);
    $job = FileConversionJob::query()->create(['file_id' => $this->source->id, 'converter' => 'native', 'converter_version' => '1', 'mutation_id' => 'conversion-lost-projection']);
    $receipt = $this->filesystem->mutate($this->workspace->id, ['mutation_id' => $job->mutation_id, 'operation' => 'create', 'kind' => 'raw', 'path' => 'inbox/'.$this->source->id.'.md', 'content' => 'text'], 'old-converter', $job->id);
    app(SourceStagingService::class)->withdraw($this->workspace->id, $this->source->id);
    $operation = WikiFixtures::operation($this->workspace, 'outbox');
    WikiFixtures::assign($operation, $this->source);
    expect($this->service->confirmOutbox(WikiFixtures::actor($operation), $this->source->id)['status'])->toBe('succeeded');
    expect($this->source->fresh()->ffs_handle)->toBe($receipt['handle'])->and($this->filesystem->documents[$receipt['handle']]['deleted'])->toBeTrue();
    expect(WikiWebhookEvent::query()->count())->toBe(1);
});

it('rejects superseded and expired file attempts before managed storage access', function (): void {
    $operation = WikiFixtures::operation($this->workspace);
    $assignment = WikiFixtures::assign($operation, $this->source);
    $id = 'wfat_'.Str::ulid();
    DB::table('wiki_file_attempts')->insert(['id' => $id, 'operation_id' => $operation->id, 'file_id' => $this->source->id, 'phase' => 'inbox', 'model' => 'configured-primary', 'fence' => 1, 'status' => 'running', 'lease_expires_at' => now()->addMinute(), 'created_at' => now(), 'updated_at' => now()]);
    $assignment->update(['active_attempt_id' => $id, 'attempt_fence' => 1]);
    $actor = new WikiActor($this->workspace->project_id, WikiFixtures::key($this->workspace)[0]->id, null, $this->workspace->id, [...WikiFixtures::actor($operation)->proof, 'file_id' => $this->source->id, 'attempt_id' => $id, 'attempt_fence' => 1]);
    expect($actor->role())->toBe('inbox')->and($actor->holder())->toBe($id);
    expect($actor->assigned($this->source->id, 'inbox')->id)->toBe($assignment->id);
    expect(fn () => $actor->assigned('different-file', 'inbox'))->toThrow(WikiException::class, 'file not assigned');
    $assignment->update(['active_attempt_id' => null]);
    expect(fn () => $actor->operation())->toThrow(WikiException::class, 'file attempt superseded');
    $assignment->update(['active_attempt_id' => $id]);
    DB::table('wiki_file_attempts')->where('id', $id)->update(['lease_expires_at' => now()->subSecond()]);
    expect(fn () => $actor->operation())->toThrow(WikiException::class, 'file attempt superseded');
    expect($this->filesystem->mutationCalls)->toBe(0);
});
