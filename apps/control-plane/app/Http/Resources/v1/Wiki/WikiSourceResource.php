<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Wiki;

use App\Models\FileConversionJob;
use App\Services\Wiki\UsageRecorder;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class WikiSourceResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        $job = FileConversionJob::query()->where('file_id', $this->id)->first();
        $recoverable = $job !== null && $job->next_retry_at !== null && in_array($job->status, ['running', 'outcome_unknown', 'failed'], true) && ! ($job->metadata['technical_retry_exhausted'] ?? false) && $this->conversion_status !== 'completed' && $this->withdrawn_at === null && ! in_array($this->lifecycle, ['outbox', 'deleting', 'deleted'], true);
        $errorCode = $this->conversion_status === 'completed' ? null : $job?->error_code;
        if ($errorCode !== null && ! preg_match('/^[a-z][a-z0-9_]{0,119}$/D', $errorCode)) {
            $errorCode = 'conversion_failed';
        }

        return ['file_id' => $this->id, 'workspace_id' => $this->workspace_id, 'original_name' => $this->original_name, 'mime_type' => $this->mime_type, 'byte_size' => $this->byte_size, 'lifecycle' => $this->lifecycle, 'source_revision' => $this->source_revision, 'conversion' => ['status' => $this->conversion_status, 'error_code' => $errorCode, 'recoverable' => $recoverable, 'next_retry_at' => $recoverable ? $job->next_retry_at->toISOString() : null], 'indexing' => ['status' => $this->indexing_status], 'canonical_raw_path' => $this->canonical_raw_path, 'billing' => ['status' => 'inactive'], 'usage_cost' => app(UsageRecorder::class)->project('upload', $this->id), 'status_url' => url('/api/v1/workspaces/'.$this->workspace_id.'/files/sources/'.$this->id)];
    }
}
