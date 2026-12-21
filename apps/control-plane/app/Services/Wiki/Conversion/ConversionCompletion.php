<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use App\Models\ChatAttachment;
use App\Models\ConversionSource;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Services\ChatAttachments\AttachmentPublisher;
use App\Services\ChatAttachments\AttachmentService;
use App\Services\Tenancy\WorkspaceContentGuard;
use App\Services\Wiki\ManagedFilesystem;
use App\Services\Wiki\UsageRecorder;
use App\Services\Wiki\WikiException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final class ConversionCompletion
{
    private array $registeredWorkspaces = [];

    public function __construct(private ManagedFilesystem $filesystem, private ConversionClaims $claims, private UsageRecorder $usage, private ConversionAttempts $attempts) {}

    public function receipt(ConversionSource $source, FileConversionJob $job): ?array
    {
        if ($source instanceof ChatAttachment) {
            return null;
        }
        if (! isset($this->registeredWorkspaces[$source->workspace_id])) {
            app(WorkspaceContentGuard::class)->run($source->workspace_id, fn (): array => $this->filesystem->registerScope($source->workspace_id));
            $this->registeredWorkspaces[$source->workspace_id] = true;
        }
        $receipt = $this->filesystem->receipt($source->workspace_id, $job->mutation_id);
        if ($receipt !== null && (($receipt['status'] ?? null) !== 'applied' || ($receipt['kind'] ?? null) !== 'raw' || ($receipt['deleted'] ?? null) !== false || ($receipt['path'] ?? null) !== 'inbox/'.$source->id.'.md' || ($receipt['mutation_id'] ?? null) !== $job->mutation_id || ! is_string($receipt['handle'] ?? null) || ! is_int($receipt['revision'] ?? null) || ! is_string($receipt['checksum'] ?? null) || (isset($job->metadata['result_sha256']) && ! hash_equals($job->metadata['result_sha256'], $receipt['checksum'])))) {
            throw new ConversionException('conversion_receipt_mismatch');
        }

        return $receipt;
    }

    public function publish(ConversionSource $source, FileConversionJob $claim, ConvertedDocument $document): void
    {
        if ($source instanceof ChatAttachment) {
            app(AttachmentPublisher::class)->publish($source, $claim, $document);

            return;
        }
        $receipt = $this->receipt($source, $claim);
        if ($receipt === null) {
            $expectedFence = $this->filesystem->leaseFence($source->workspace_id, 'path:inbox/'.$source->id.'.md');
            $lease = DB::transaction(function () use ($source, $claim, $document, $expectedFence): ?array {
                ConversionOwner::lock($source);
                $currentSource = $source->newQuery()->lockForUpdate()->findOrFail($source->id);
                $current = FileConversionJob::query()->lockForUpdate()->findOrFail($claim->id);
                $this->claims->assertCurrent($claim, $current);
                if ($this->claims->withdrawn($currentSource)) {
                    return null;
                }
                $metadata = $current->metadata;
                if (($metadata['lease_holder'] ?? null) !== $claim->claim_token) {
                    $metadata['lease_request_id'] = 'wl_'.Str::ulid();
                    $metadata['lease_holder'] = $claim->claim_token;
                    $metadata['expected_fence'] = $expectedFence;
                }
                $current->update(['metadata' => [...$metadata, 'result' => $document->metadata, 'result_sha256' => $document->checksum()]]);
                $this->claims->assertCurrent($claim, $current);

                return [$metadata['lease_request_id'], $metadata['expected_fence']];
            });
            if ($lease === null) {
                $this->withdraw($source, $claim);

                return;
            }
            if ($document->bytes() > $this->memorySafeDocumentLimit()) {
                throw new ConversionException('ffs_document_resource_limit', true);
            }
            $this->claims->renew($claim);
            $path = $document->path;
            $content = file_get_contents($path);

            if (! is_string($content)) {
                throw new ConversionException('document_unreadable');
            }

            $receipt = app(WorkspaceContentGuard::class)->run($source->workspace_id, fn (): array => $this->filesystem->mutate($source->workspace_id, ['mutation_id' => $claim->mutation_id, 'operation' => 'create', 'kind' => 'raw', 'path' => 'inbox/'.$source->id.'.md', 'content' => $content], $claim->claim_token, $claim->id, 'lifecycle', $lease[0], $lease[1]));
        }
        $this->completeReceipt($source, $claim, $receipt, $document->metadata);
    }

    public function completeReceipt(ConversionSource $source, FileConversionJob $claim, array $receipt, array $metadata = []): void
    {
        $withdrawn = DB::transaction(function () use ($source, $claim, $receipt, $metadata): bool {
            ConversionOwner::lock($source);
            $currentSource = $source->newQuery()->lockForUpdate()->findOrFail($source->id);
            $current = FileConversionJob::query()->lockForUpdate()->findOrFail($claim->id);
            FileConversionAttempt::query()->where('conversion_job_id', $claim->id)->lockForUpdate()->get();
            $this->attempts->cancelUnsubmitted($current);
            $this->usage->closeScope('upload', ConversionOwner::scopeId($source));
            $this->claims->assertCurrent($claim, $current);
            $withdrawn = $this->claims->withdrawn($currentSource);
            if ($currentSource->ffs_handle !== null && $currentSource->ffs_handle !== $receipt['handle']) {
                throw new ConversionException('conversion_receipt_identity_conflict');
            }
            $observedRevision = max($receipt['revision'], $currentSource->ffs_revision ?? 0);
            $alreadyDeleted = $withdrawn && $currentSource->markdown_deleted_at !== null && $currentSource->ffs_handle === $receipt['handle'];
            $current->update(['output_handle' => $receipt['handle'], 'output_revision' => $observedRevision, 'output_checksum' => $receipt['checksum'], 'status' => $withdrawn ? 'withdrawn' : 'completed', 'metadata' => [...$current->metadata, 'result' => $metadata ?: ($current->metadata['result'] ?? []), 'withdrawn_output_deleted' => $alreadyDeleted], 'claim_token' => $withdrawn ? $current->claim_token : null, 'lease_expires_at' => $withdrawn ? $current->lease_expires_at : null]);
            if (($currentSource->ffs_revision ?? 0) <= $receipt['revision']) {
                $currentSource->update(['ffs_handle' => $receipt['handle'], 'ffs_revision' => $receipt['revision'], 'ffs_checksum' => $receipt['checksum']]);
            }
            FileConversionAttempt::query()->where('conversion_job_id', $claim->id)->where('status', 'result_received')->update(['status' => 'completed', 'output_handle' => $receipt['handle'], 'output_revision' => $receipt['revision'], 'output_checksum' => $receipt['checksum']]);
            if (! $withdrawn) {
                $currentSource->update($currentSource->lifecycle === 'uploaded' ? ['conversion_status' => 'completed', 'lifecycle' => 'inbox', 'indexing_status' => 'pending', 'source_revision' => $currentSource->source_revision + 1] : ['conversion_status' => 'completed']);
            }

            return $withdrawn;
        });
        if ($withdrawn) {
            $this->cleanupWithdrawn($source, $claim->fresh());
        }
    }

    public function withdraw(ConversionSource $source, FileConversionJob $claim): void
    {
        DB::transaction(function () use ($source, $claim): void {
            ConversionOwner::lock($source);
            $source->newQuery()->lockForUpdate()->findOrFail($source->id);
            $current = FileConversionJob::query()->lockForUpdate()->findOrFail($claim->id);
            FileConversionAttempt::query()->where('conversion_job_id', $claim->id)->lockForUpdate()->get();
            $this->attempts->cancelUnsubmitted($current);
            $this->usage->closeScope('upload', ConversionOwner::scopeId($source));
            $this->claims->assertCurrent($claim, $current);
            $current->update(['status' => 'withdrawn']);
        });
        $this->cleanupWithdrawn($source, $claim->fresh());
    }

    public function cleanupWithdrawn(ConversionSource $source, FileConversionJob $job): void
    {
        if ($source instanceof ChatAttachment) {
            DB::transaction(function () use ($source, $job): void {
                ConversionOwner::lock($source);
                $source->newQuery()->lockForUpdate()->findOrFail($source->id);
                $current = FileConversionJob::query()->lockForUpdate()->findOrFail($job->id);
                $this->claims->assertCurrent($job, $current);
                $current->update(['claim_token' => null, 'lease_expires_at' => null]);
            });
            app(AttachmentService::class)->cleanup($source);

            return;
        }
        if ($job->output_handle === null || ($job->metadata['withdrawn_output_deleted'] ?? false)) {
            DB::transaction(function () use ($source, $job): void {
                ConversionOwner::lock($source);
                $source->newQuery()->lockForUpdate()->findOrFail($source->id);
                $current = FileConversionJob::query()->lockForUpdate()->findOrFail($job->id);
                $this->claims->assertCurrent($job, $current);
                $current->update(['claim_token' => null, 'lease_expires_at' => null]);
            });

            return;
        }
        $this->claims->renew($job);
        $metadata = $job->metadata;
        $metadata['cleanup_mutation_id'] ??= 'wmut_'.Str::ulid();
        $receipt = $this->filesystem->receipt($source->workspace_id, $metadata['cleanup_mutation_id']);
        try {
            if ($receipt === null) {
                $expectedFence = $this->filesystem->leaseFence($source->workspace_id, 'handle:'.$job->output_handle);
                $metadata = DB::transaction(function () use ($source, $job, $metadata, $expectedFence): array {
                    ConversionOwner::lock($source);
                    $source->newQuery()->lockForUpdate()->findOrFail($source->id);
                    $current = FileConversionJob::query()->lockForUpdate()->findOrFail($job->id);
                    $this->claims->assertCurrent($job, $current);
                    $currentMetadata = $current->metadata;
                    $currentMetadata['cleanup_mutation_id'] ??= $metadata['cleanup_mutation_id'];
                    if (($currentMetadata['cleanup_holder'] ?? null) !== $job->claim_token) {
                        $currentMetadata['cleanup_lease_request_id'] = 'wl_'.Str::ulid();
                        $currentMetadata['cleanup_expected_fence'] = $expectedFence;
                        $currentMetadata['cleanup_holder'] = $job->claim_token;
                    }
                    $current->update(['metadata' => $currentMetadata]);

                    return $currentMetadata;
                });
                $this->claims->renew($job);
                $receipt = app(WorkspaceContentGuard::class)->run($source->workspace_id, fn (): array => $this->filesystem->mutate($source->workspace_id, ['mutation_id' => $metadata['cleanup_mutation_id'], 'operation' => 'delete', 'handle' => $job->output_handle, 'expected_revision' => $job->output_revision], $job->claim_token, $job->id, 'lifecycle', $metadata['cleanup_lease_request_id'], $metadata['cleanup_expected_fence']));
            }
            if (($receipt['deleted'] ?? null) !== true || ($receipt['handle'] ?? null) !== $job->output_handle) {
                throw new ConversionException('withdrawn_output_delete_unconfirmed', true);
            }
        } catch (WikiException $exception) {
            if ($exception->errorCode !== 'not_found') {
                throw $exception;
            }
            try {
                $this->filesystem->read($source->workspace_id, $job->output_handle);
                throw new ConversionException('withdrawn_output_delete_unconfirmed', true);
            } catch (WikiException $readException) {
                if ($readException->errorCode !== 'not_found') {
                    throw $readException;
                }
            }
        }
        DB::transaction(function () use ($source, $job): void {
            ConversionOwner::lock($source);
            $currentSource = $source->newQuery()->lockForUpdate()->findOrFail($source->id);
            $current = FileConversionJob::query()->lockForUpdate()->findOrFail($job->id);
            $this->claims->assertCurrent($job, $current);
            $current->update(['metadata' => [...$current->metadata, 'withdrawn_output_deleted' => true], 'claim_token' => null, 'lease_expires_at' => null]);
            if ($currentSource->ffs_handle === $job->output_handle && $this->claims->withdrawn($currentSource)) {
                $currentSource->update(['markdown_deleted_at' => now()]);
            }
        });
    }

    private function memorySafeDocumentLimit(): int
    {
        return ConversionMemory::limit((int) config('wiki_conversion.ffs_document_max_bytes', 134217728), 16);
    }
}
