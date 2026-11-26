<?php

declare(strict_types=1);

namespace App\Services\ChatAttachments;

use App\Models\ChatAttachment;
use App\Models\FileConversionAttempt;
use App\Models\FileConversionJob;
use App\Services\Wiki\Conversion\ConversionClaims;
use App\Services\Wiki\Conversion\ConversionException;
use App\Services\Wiki\Conversion\ConversionOwner;
use App\Services\Wiki\Conversion\ConvertedDocument;
use App\Services\Wiki\RawObjectStore;
use App\Services\Wiki\UsageRecorder;
use Illuminate\Support\Facades\DB;

final class AttachmentPublisher
{
    public function publish(ChatAttachment $source, FileConversionJob $claim, ConvertedDocument $document): void
    {
        if ($document->bytes() > config('chat_attachments.max_derived_bytes')) {
            throw new ConversionException('attachment_derivative_resource_limit');
        }
        $key = 'chat-attachments/'.$source->project_id.'/'.$source->workspace_id.'/'.$source->chat_id.'/'.$source->id.'/derived/'.$document->checksum().'.md';
        app(ConversionClaims::class)->renew($claim);
        DB::transaction(function () use ($source, $claim, $document, $key): void {
            ConversionOwner::lock($source);
            $current = ChatAttachment::query()->lockForUpdate()->findOrFail($source->id);
            $job = FileConversionJob::query()->lockForUpdate()->findOrFail($claim->id);
            app(ConversionClaims::class)->assertCurrent($claim, $job);
            $stored = app(RawObjectStore::class)->store($source->storage_disk, $key, $document->path, $document->checksum(), $document->bytes(), 'text/markdown; charset=utf-8');
            $withdrawn = app(ConversionClaims::class)->withdrawn($current);
            $current->update(['lifecycle' => $withdrawn ? $current->lifecycle : 'ready', 'conversion_status' => 'completed', 'source_revision' => $current->source_revision + 1, 'metadata' => [...$current->metadata, 'derived' => ['key' => $key, 'version_id' => $stored['version_id'], 'sha256' => $document->checksum(), 'bytes' => $document->bytes(), 'conversion' => $document->metadata]]]);
            $job->update(['status' => $withdrawn ? 'withdrawn' : 'completed', 'output_checksum' => $document->checksum(), 'metadata' => [...$job->metadata, 'result' => $document->metadata], 'claim_token' => null, 'lease_expires_at' => null]);
            FileConversionAttempt::query()->where('conversion_job_id', $job->id)->where('status', 'result_received')->update(['status' => 'completed', 'output_checksum' => $document->checksum()]);
            app(UsageRecorder::class)->closeScope('upload', ConversionOwner::scopeId($current));
        });
    }
}
