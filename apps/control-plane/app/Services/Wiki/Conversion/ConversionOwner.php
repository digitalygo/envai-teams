<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\ConversionSource;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use App\Services\Wiki\WikiState;

final class ConversionOwner
{
    public static function find(FileConversionJob $job): ConversionSource
    {
        return $job->chat_attachment_id !== null ? ChatAttachment::query()->findOrFail($job->chat_attachment_id) : WikiSource::query()->findOrFail($job->file_id);
    }

    public static function lock(ConversionSource $source): void
    {
        if ($source instanceof ChatAttachment) {
            Chat::query()->whereKey($source->chat_id)->where('workspace_id', $source->workspace_id)->where('user_id', $source->user_id)->lockForUpdate()->firstOrFail();
        } else {
            app(WikiState::class)->lock($source->workspace_id);
        }
    }

    public static function scopeId(ConversionSource $source): string
    {
        return $source->metadata['current_usage_scope'] ?? $source->id;
    }
}
