<?php

declare(strict_types=1);

namespace App\Http\Resources\v1\Wiki;

use App\Auth\ProjectKeyPrincipal;
use App\Models\User;
use App\Models\WikiOperationFile;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectContext;
use App\Services\Wiki\UsageRecorder;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

final class WikiOperationResource extends JsonResource
{
    public function toArray(Request $request): array
    {
        $data = ['operation_id' => $this->id, 'workspace_id' => $this->workspace_id, 'kind' => $this->kind, 'status' => $this->status, 'phase' => $this->phase, 'phases' => (object) $this->phase_results, 'started_at' => $this->started_at?->toISOString(), 'finished_at' => $this->finished_at?->toISOString(), 'batch_sizes' => ['inbox' => $this->inbox_batch_size, 'outbox' => $this->outbox_batch_size], 'billing' => ['status' => 'inactive'], 'usage_cost' => app(UsageRecorder::class)->project('wiki_operation', $this->id)];
        $reportedProblems = $this->reportedProblems($request);

        if ($reportedProblems !== []) {
            $data['reported_problems'] = $reportedProblems;
        }

        return $data;
    }

    private function reportedProblems(Request $request): array
    {
        $workspace = $request->route('workspace');
        $context = app(ProjectContext::class);

        if (
            ! $request->isMethod('GET')
            || ! ($workspace instanceof Workspace)
            || $workspace->id !== $this->workspace_id
            || ! $context->isResolved()
            || $context->projectIdOrNull() !== $workspace->project_id
            || ! $this->principalMatchesContext($request->user(), $context)
        ) {
            return [];
        }

        return WikiOperationFile::query()
            ->join('wiki_operations as operations', 'operations.id', '=', 'wiki_operation_files.operation_id')
            ->where('operations.id', $this->id)
            ->where('operations.project_id', $context->projectId())
            ->where('operations.workspace_id', $workspace->id)
            ->where('wiki_operation_files.operation_id', $this->id)
            ->where('wiki_operation_files.workspace_id', $workspace->id)
            ->where('wiki_operation_files.phase', 'inbox')
            ->where('wiki_operation_files.status', 'failed')
            ->where('wiki_operation_files.error_code', 'managed_inbox_reported_problem')
            ->whereNotNull('wiki_operation_files.error_message')
            ->where('wiki_operation_files.error_message', '<>', '')
            ->orderBy('wiki_operation_files.ordinal')
            ->orderBy('wiki_operation_files.file_id')
            ->get(['wiki_operation_files.file_id', 'wiki_operation_files.error_message'])
            ->map(fn (WikiOperationFile $file): array => ['file_id' => $file->file_id, 'message' => $file->error_message])
            ->all();
    }

    private function principalMatchesContext(mixed $principal, ProjectContext $context): bool
    {
        if ($principal instanceof ProjectKeyPrincipal) {
            return $context->isProjectKey()
                && $context->projectIdOrNull() === $principal->projectId()
                && $context->apiKeyId() === $principal->apiKeyId();
        }

        if (! ($principal instanceof User)) {
            return false;
        }

        return $context->isHuman()
            && $context->actorUserId() === (string) $principal->getKey();
    }
}
