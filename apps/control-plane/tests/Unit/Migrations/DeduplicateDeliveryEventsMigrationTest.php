<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\Project;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use Illuminate\Support\Facades\DB;

const UNIQUE_INDEX_NAME = 'image_generation_delivery_events_request_id_event_name_unique';

const DEDUP_REQUEST_IDS = [
    'igr_dedup_test_1',
    'igr_dedup_test_2',
    'igr_dedup_test_3',
    'igr_dedup_test_4',
    'igr_dedup_test_5',
];

function hasUniqueConstraint(): bool
{
    $indexes = DB::select("
        SELECT indexname FROM pg_indexes
        WHERE tablename = 'image_generation_delivery_events'
          AND indexname = ?
    ", [UNIQUE_INDEX_NAME]);

    return $indexes !== [];
}

function dropUniqueConstraint(): void
{
    if (hasUniqueConstraint()) {
        DB::statement('ALTER TABLE image_generation_delivery_events DROP CONSTRAINT "'.UNIQUE_INDEX_NAME.'"');
    }
}

function addUniqueConstraint(): void
{
    if (! hasUniqueConstraint()) {
        DB::statement('ALTER TABLE image_generation_delivery_events ADD CONSTRAINT "'.UNIQUE_INDEX_NAME.'" UNIQUE (request_id, event_name)');
    }
}

beforeEach(function (): void {
    dropUniqueConstraint();

    $this->dedupProject = Project::factory()->create();
    $this->dedupApiKey = ApiKey::factory()->for($this->dedupProject)->create();

    foreach (DEDUP_REQUEST_IDS as $requestId) {
        $createdAt = now()->startOfSecond();

        DB::table('image_generation_requests')->insertOrIgnore([
            'id' => $requestId,
            'project_id' => (string) $this->dedupProject->getKey(),
            'api_key_id' => (string) $this->dedupApiKey->getKey(),
            'created_at' => $createdAt,
            'updated_at' => $createdAt,
            'expires_at' => $createdAt->copy()->addHours(2),
        ]);
    }
});

afterEach(function (): void {
    ImageGenerationDeliveryEvent::query()
        ->whereIn('request_id', DEDUP_REQUEST_IDS)
        ->delete();

    DB::table('image_generation_requests')
        ->whereIn('id', DEDUP_REQUEST_IDS)
        ->delete();

    addUniqueConstraint();
});

describe('Deduplicate delivery events migration ordering', function (): void {
    it('keeps delivered row over failed row with higher attempt_count', function (): void {
        $requestId = 'igr_dedup_test_1';
        $eventName = 'image_generation_finalized';

        $delivered = new ImageGenerationDeliveryEvent;
        $delivered->request_id = $requestId;
        $delivered->event_name = $eventName;
        $delivered->target_url = 'https://example.com/webhook';
        $delivered->payload = [];
        $delivered->attempt_count = 1;
        $delivered->status = ClientWebhookDeliveryStatus::Delivered;
        $delivered->delivered_at = now()->subHour();
        $delivered->save();

        $failed = new ImageGenerationDeliveryEvent;
        $failed->request_id = $requestId;
        $failed->event_name = $eventName;
        $failed->target_url = 'https://example.com/webhook';
        $failed->payload = [];
        $failed->attempt_count = 5;
        $failed->status = ClientWebhookDeliveryStatus::Failed;
        $failed->save();

        $kept = selectKeptId($requestId, $eventName);

        expect($kept)->toBe($delivered->id);
    });

    it('keeps latest delivered row when multiple delivered copies exist', function (): void {
        $requestId = 'igr_dedup_test_2';
        $eventName = 'image_generation_finalized';

        $first = new ImageGenerationDeliveryEvent;
        $first->request_id = $requestId;
        $first->event_name = $eventName;
        $first->target_url = 'https://example.com/webhook';
        $first->payload = [];
        $first->attempt_count = 1;
        $first->status = ClientWebhookDeliveryStatus::Delivered;
        $first->delivered_at = now()->subHours(3);
        $first->save();

        $second = new ImageGenerationDeliveryEvent;
        $second->request_id = $requestId;
        $second->event_name = $eventName;
        $second->target_url = 'https://example.com/webhook';
        $second->payload = [];
        $second->attempt_count = 2;
        $second->status = ClientWebhookDeliveryStatus::Delivered;
        $second->delivered_at = now()->subHour();
        $second->save();

        $third = new ImageGenerationDeliveryEvent;
        $third->request_id = $requestId;
        $third->event_name = $eventName;
        $third->target_url = 'https://example.com/webhook';
        $third->payload = [];
        $third->attempt_count = 1;
        $third->status = ClientWebhookDeliveryStatus::Delivered;
        $third->delivered_at = now()->subHours(2);
        $third->save();

        $kept = selectKeptId($requestId, $eventName);

        expect($kept)->toBe($second->id);
    });

    it('falls back to highest attempt_count for non-delivered duplicates', function (): void {
        $requestId = 'igr_dedup_test_3';
        $eventName = 'image_generation_finalized';

        $first = new ImageGenerationDeliveryEvent;
        $first->request_id = $requestId;
        $first->event_name = $eventName;
        $first->target_url = 'https://example.com/webhook';
        $first->payload = [];
        $first->attempt_count = 1;
        $first->status = ClientWebhookDeliveryStatus::Failed;
        $first->save();

        $second = new ImageGenerationDeliveryEvent;
        $second->request_id = $requestId;
        $second->event_name = $eventName;
        $second->target_url = 'https://example.com/webhook';
        $second->payload = [];
        $second->attempt_count = 3;
        $second->status = ClientWebhookDeliveryStatus::Failed;
        $second->save();

        $kept = selectKeptId($requestId, $eventName);

        expect($kept)->toBe($second->id);
    });

    it('keeps delivered row even when failed row was updated later', function (): void {
        $requestId = 'igr_dedup_test_4';
        $eventName = 'image_generation_finalized';

        $delivered = new ImageGenerationDeliveryEvent;
        $delivered->request_id = $requestId;
        $delivered->event_name = $eventName;
        $delivered->target_url = 'https://example.com/webhook';
        $delivered->payload = [];
        $delivered->attempt_count = 2;
        $delivered->status = ClientWebhookDeliveryStatus::Delivered;
        $delivered->delivered_at = now()->subMinutes(30);
        $delivered->save();

        $failed = new ImageGenerationDeliveryEvent;
        $failed->request_id = $requestId;
        $failed->event_name = $eventName;
        $failed->target_url = 'https://example.com/webhook';
        $failed->payload = [];
        $failed->attempt_count = 7;
        $failed->status = ClientWebhookDeliveryStatus::Failed;
        $failed->save();

        $kept = selectKeptId($requestId, $eventName);

        expect($kept)->toBe($delivered->id);
    });

    it('keeps attempted delivered row over pending fresh row', function (): void {
        $requestId = 'igr_dedup_test_5';
        $eventName = 'image_generation_finalized';

        $pending = new ImageGenerationDeliveryEvent;
        $pending->request_id = $requestId;
        $pending->event_name = $eventName;
        $pending->target_url = 'https://example.com/webhook';
        $pending->payload = [];
        $pending->attempt_count = 0;
        $pending->status = ClientWebhookDeliveryStatus::Pending;
        $pending->save();

        $delivered = new ImageGenerationDeliveryEvent;
        $delivered->request_id = $requestId;
        $delivered->event_name = $eventName;
        $delivered->target_url = 'https://example.com/webhook';
        $delivered->payload = [];
        $delivered->attempt_count = 1;
        $delivered->status = ClientWebhookDeliveryStatus::Delivered;
        $delivered->delivered_at = now();
        $delivered->save();

        $kept = selectKeptId($requestId, $eventName);

        expect($kept)->toBe($delivered->id);
    });
});

function selectKeptId(string $requestId, string $eventName): string
{
    $row = DB::table('image_generation_delivery_events')
        ->select('id')
        ->where('request_id', $requestId)
        ->where('event_name', $eventName)
        ->orderByRaw("
            CASE WHEN status = 'delivered' THEN 0 ELSE 1 END,
            delivered_at DESC NULLS LAST,
            attempt_count DESC,
            updated_at DESC
        ")
        ->first();

    expect($row)->not->toBeNull();

    return $row->id;
}
