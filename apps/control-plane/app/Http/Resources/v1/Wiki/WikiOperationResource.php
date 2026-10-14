<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Wiki;

use App\Services\Wiki\UsageRecorder;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class WikiOperationResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        return ['operation_id' => $this->id, 'workspace_id' => $this->workspace_id, 'kind' => $this->kind, 'status' => $this->status, 'phase' => $this->phase, 'phases' => (object) $this->phase_results, 'started_at' => $this->started_at?->toISOString(), 'finished_at' => $this->finished_at?->toISOString(), 'batch_sizes' => ['inbox' => $this->inbox_batch_size, 'outbox' => $this->outbox_batch_size], 'billing' => ['status' => 'inactive'], 'usage_cost' => app(UsageRecorder::class)->project('wiki_operation', $this->id)];
    }
}
