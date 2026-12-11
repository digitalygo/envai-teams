<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiOperation;
use App\Models\Workspace;
use App\Services\Tenancy\ProjectAccess;
use App\Services\Tenancy\ProjectContext;
use Illuminate\Support\Facades\DB;

final class OperationService
{
    public function __construct(private WikiState $state, private WebhookTarget $targets) {}

    public function accept(Workspace $workspace, string $kind, string $webhookUrl, string $idempotencyKey, ProjectContext $context): WikiOperation
    {
        $origin = WikiOrigin::fromContext($context);
        if ($origin->projectId !== $workspace->project_id) {
            throw new WikiException('forbidden_scope', 403);
        }
        try {
            app(ProjectAccess::class)->activeKey($origin->projectId, $origin->apiKeyId);
        } catch (\Throwable) {
            throw new WikiException('forbidden_scope', 403);
        }
        if (! in_array($kind, ['inbox', 'outbox', 'sync'], true)) {
            throw new WikiException('invalid_operation_kind', 422);
        }
        $this->targets->validateUrl($webhookUrl);
        $hash = hash('sha256', json_encode([$kind, $webhookUrl], JSON_THROW_ON_ERROR));

        return DB::transaction(function () use ($workspace, $origin, $kind, $webhookUrl, $idempotencyKey, $hash): WikiOperation {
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
            $operation = WikiOperation::query()->create(['workspace_id' => $workspace->id, 'project_id' => $origin->projectId, 'api_key_id' => $origin->apiKeyId, 'actor_user_id' => $origin->actorUserId, 'kind' => $kind, 'queue_sequence' => $state->next_queue_sequence, 'idempotency_key' => $idempotencyKey, 'payload_hash' => $hash, 'webhook_url' => $webhookUrl, 'inbox_batch_size' => max(1, (int) config('wiki.inbox_batch_size', 25)), 'outbox_batch_size' => max(1, (int) config('wiki.outbox_batch_size', 10))]);
            app(UsageRecorder::class)->openScope(['project_id' => $origin->projectId, 'api_key_id' => $origin->apiKeyId, 'actor_user_id' => $origin->actorUserId, 'workspace_id' => $workspace->id, 'origin_type' => 'wiki_operation', 'origin_id' => $operation->id]);

            return $operation;
        });
    }
}
