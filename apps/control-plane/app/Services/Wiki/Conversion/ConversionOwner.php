<?php

declare(strict_types=1);

namespace App\Services\Wiki\Conversion;

use App\Models\Chat;
use App\Models\ChatAttachment;
use App\Models\ConversionSource;
use App\Models\FileConversionJob;
use App\Models\WikiSource;
use App\Services\Tenancy\TenantMutationGuard;
use App\Services\Wiki\WikiState;

final class ConversionOwner
{
    public static function find(FileConversionJob $job): ConversionSource
    {
        return $job->chat_attachment_id !== null ? ChatAttachment::query()->findOrFail($job->chat_attachment_id) : WikiSource::query()->findOrFail($job->file_id);
    }

    public static function lock(ConversionSource $source, bool $allowDeletedParent = false): void
    {
        if (! $allowDeletedParent && $source->project_id !== null) {
            app(TenantMutationGuard::class)->lockProject($source->project_id);
        }

        if ($source instanceof ChatAttachment) {
            if ($allowDeletedParent) {
                Chat::withTrashed()
                    ->whereKey($source->chat_id)
                    ->where('project_id', $source->project_id)
                    ->where('workspace_id', $source->workspace_id)
                    ->lockForUpdate()
                    ->firstOrFail();

                return;
            }
            Chat::query()
                ->whereKey($source->chat_id)
                ->where('project_id', $source->project_id)
                ->where('workspace_id', $source->workspace_id)
                ->whereHas('workspace', fn ($query) => $query->where('project_id', $source->project_id)->whereHas('project', fn ($project) => $project->whereNull('deleted_at')->whereHas('company', fn ($company) => $company->whereNull('deleted_at'))))
                ->lockForUpdate()
                ->firstOrFail();
        } else {
            app(WikiState::class)->lock($source->workspace_id);
        }
    }

    public static function scopeId(ConversionSource $source): string
    {
        return $source->metadata['current_usage_scope'] ?? $source->id;
    }
}
