<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiOperation;
use App\Models\WikiOperationFile;
use App\Models\WikiWebhookEvent;
use Illuminate\Support\Facades\DB;

final class OperationCompletion
{
    public function __construct(private WikiState $state, private UsageRecorder $usage, private WebhookEvents $events) {}

    public function finish(WikiActor $actor, array $arguments): array
    {
        return DB::transaction(function () use ($actor, $arguments): array {
            $state = $this->state->lock($actor->workspaceId);
            $completed = WikiOperation::query()->whereKey($actor->proof['operation_id'] ?? '')->where('user_id', $actor->userId)->where('workspace_id', $actor->workspaceId)->where('claim_token', $actor->proof['claim_token'] ?? '')->where('fence', $actor->proof['fence'] ?? -1)->whereIn('status', ['completed', 'failed'])->first();
            if ($completed !== null) {
                $event = WikiWebhookEvent::query()->where('transition_key', $completed->id.':terminal')->firstOrFail();

                return json_decode($event->payload, true, 512, JSON_THROW_ON_ERROR);
            }
            $operation = $actor->operation();
            if ($operation === null) {
                throw new WikiException('forbidden_wiki_action', 403);
            }
            $files = WikiOperationFile::query()->where('operation_id', $operation->id)->get();
            if ($files->whereIn('status', ['pending', 'running'])->isNotEmpty()) {
                throw new WikiException('operation_files_incomplete');
            }
            $phases = [];
            foreach ($operation->kind === 'sync' ? ['inbox', 'outbox'] : [$operation->kind] as $phase) {
                if (! isset($operation->phase_results[$phase]['snapshot_at'])) {
                    throw new WikiException('phase_not_attempted');
                }
                $items = $files->where('phase', $phase);
                $failed = $items->whereIn('status', ['failed', 'deferred'])->count();
                $phaseError = ($arguments['phases'][$phase]['status'] ?? $operation->phase_results[$phase]['status'] ?? null) === 'failed';
                $phases[$phase] = ['status' => $failed > 0 || $phaseError ? 'failed' : ($items->isEmpty() ? 'skipped_empty' : 'completed'), 'selected' => $items->count(), 'succeeded' => $items->where('status', 'succeeded')->count(), 'withdrawn' => $items->where('status', 'withdrawn')->count(), 'failed' => $failed, 'files' => $items->map(fn ($file) => ['file_id' => $file->file_id, 'status' => $file->status, 'error_code' => $file->error_code])->values()->all()];
            }
            $failed = collect($phases)->contains(fn ($phase) => $phase['status'] === 'failed') || ($arguments['status'] ?? null) === 'failed';
            $this->usage->closeScope('wiki_operation', $operation->id);
            $cost = $this->usage->project('wiki_operation', $operation->id);
            $claimedOperation = $actor->operation();
            $operation->update(['status' => $failed ? 'failed' : 'completed', 'phase_results' => $phases, 'finished_at' => now(), 'lease_expires_at' => null, 'error_code' => $arguments['error_code'] ?? null]);
            $state->update(['active_operation_id' => null]);
            $this->events->terminal($operation, $cost);
            $actor->assertUnexpired($claimedOperation);

            return ['operation_id' => $operation->id, 'status' => $operation->status, 'phases' => $phases, 'finished_at' => $operation->finished_at->toISOString(), 'billing' => ['status' => 'inactive'], 'usage_cost' => $cost];
        });
    }
}
