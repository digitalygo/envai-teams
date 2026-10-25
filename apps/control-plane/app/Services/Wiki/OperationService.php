<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\AiUsageScope;
use App\Models\WikiOperation;
use App\Models\Workspace;
use Illuminate\Support\Facades\DB;

final class OperationService
{
    public function __construct(private WikiState $state, private WebhookTarget $targets) {}

    public function accept(Workspace $workspace, string $kind, string $webhookUrl, string $idempotencyKey): WikiOperation
    {
        if (! in_array($kind, ['inbox', 'outbox', 'sync'], true)) {
            throw new WikiException('invalid_operation_kind', 422);
        }
        $this->targets->validateUrl($webhookUrl);
        $hash = hash('sha256', json_encode([$kind, $webhookUrl], JSON_THROW_ON_ERROR));

        return DB::transaction(function () use ($workspace, $kind, $webhookUrl, $idempotencyKey, $hash): WikiOperation {
            $state = $this->state->lock($workspace->id);
            $existing = WikiOperation::query()->where('workspace_id', $workspace->id)->where('idempotency_key', $idempotencyKey)->first();
            if ($existing !== null) {
                if (! hash_equals($existing->payload_hash, $hash)) {
                    throw new WikiException('idempotency_conflict');
                }

                return $existing;
            }
            if (WikiOperation::query()->where('workspace_id', $workspace->id)->where('status', 'queued')->count() >= (int) config('wiki.waiting_capacity', 20)) {
                throw new WikiException('wiki_queue_full', 429, 'The workspace wiki queue is full.', ['Retry-After' => '30']);
            }
            $state->increment('next_queue_sequence');
            $operation = WikiOperation::query()->create(['user_id' => $workspace->user_id, 'workspace_id' => $workspace->id, 'kind' => $kind, 'queue_sequence' => $state->next_queue_sequence, 'idempotency_key' => $idempotencyKey, 'payload_hash' => $hash, 'webhook_url' => $webhookUrl, 'inbox_batch_size' => max(1, (int) config('wiki.inbox_batch_size', 25)), 'outbox_batch_size' => max(1, (int) config('wiki.outbox_batch_size', 10))]);
            AiUsageScope::query()->create(['user_id' => $workspace->user_id, 'workspace_id' => $workspace->id, 'origin_type' => 'wiki_operation', 'origin_id' => $operation->id]);

            return $operation;
        });
    }
}
