<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiOperation;
use App\Models\WikiSource;
use App\Models\WikiWebhookEvent;
use Illuminate\Support\Str;

final class WebhookEvents
{
    public function file(WikiOperation $operation, WikiSource $source, string $transition): WikiWebhookEvent
    {
        $type = $transition === 'processed' ? 'wiki.inbox.file.processed' : 'wiki.outbox.file.deleted';
        $fields = ['file_id' => $source->id, 'source_revision' => $source->source_revision];
        $fields += $transition === 'processed' ? ['canonical_raw_path' => $source->canonical_raw_path, 'availability' => 'raw'] : ['previous_canonical_raw_path' => $source->canonical_raw_path, 'lifecycle' => 'deleted'];

        return $this->append($operation, $type, $source->id.':'.$transition, $fields);
    }

    public function terminal(WikiOperation $operation, array $usageCost): WikiWebhookEvent
    {
        return $this->append($operation, 'wiki.'.$operation->kind.'.'.$operation->status, $operation->id.':terminal', ['status' => $operation->status, 'phases' => (object) $operation->phase_results, 'finished_at' => $operation->finished_at->toISOString(), 'billing' => ['status' => 'inactive'], 'usage_cost' => $usageCost]);
    }

    private function append(WikiOperation $operation, string $type, string $transition, array $fields): WikiWebhookEvent
    {
        $existing = WikiWebhookEvent::query()->where('transition_key', $transition)->first();
        if ($existing !== null) {
            return $existing;
        }
        $id = 'evt_'.Str::ulid();
        $payload = json_encode(['event_id' => $id, 'event_type' => $type, 'schema_version' => '1', 'operation_id' => $operation->id, 'workspace_id' => $operation->workspace_id, 'occurred_at' => now()->toISOString()] + $fields, JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE | JSON_THROW_ON_ERROR);

        return WikiWebhookEvent::query()->create(['id' => $id, 'operation_id' => $operation->id, 'workspace_id' => $operation->workspace_id, 'event_type' => $type, 'transition_key' => $transition, 'payload' => $payload, 'payload_sha256' => hash('sha256', $payload), 'next_attempt_at' => now()]);
    }
}
