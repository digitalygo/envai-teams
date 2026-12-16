<?php

declare(strict_types=1);

use App\Models\ApiKey;
use App\Models\ImageGenerationAttemptRecord;
use App\Models\ImageGenerationDeliveryEvent;
use App\Models\ImageGenerationProviderEvent;
use App\Models\ImageGenerationRequestRecord;
use App\Models\ImageUploadRecord;
use App\Models\MediaStorageObject;
use App\Models\Project;
use App\Services\AI\Enums\ClientWebhookDeliveryStatus;
use Illuminate\Database\QueryException;
use Illuminate\Support\Collection;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Schema;
use Illuminate\Support\Str;

function retentionProvenance(): array
{
    $project = Project::factory()->create();
    $apiKey = ApiKey::factory()->for($project)->create();

    return [
        'project_id' => (string) $project->getKey(),
        'api_key_id' => (string) $apiKey->getKey(),
    ];
}

function retentionMigration(): object
{
    $files = glob(database_path('migrations/*_add_generation_scoped_retention_graph.php'));

    expect($files)->toHaveCount(1);

    return require $files[0];
}

function retentionForeignKey(string $table, string $column): ?array
{
    foreach (Schema::getForeignKeys($table) as $foreignKey) {
        if (in_array($column, $foreignKey['columns'], true)) {
            return $foreignKey;
        }
    }

    return null;
}

function retentionColumns(string $table): Collection
{
    return collect(Schema::getColumns($table))->keyBy('name');
}

describe('generation-scoped retention schema', function (): void {
    it('extends image_uploads with the binding and encryption columns', function (): void {
        expect(Schema::hasTable('image_uploads'))->toBeTrue();

        $columns = retentionColumns('image_uploads');

        expect($columns['request_id']['type'])->toBe('character varying(30)');
        expect($columns['request_id']['nullable'])->toBeTrue();
        expect($columns['bound_at']['type'])->toContain('with time zone');
        expect($columns['bound_at']['nullable'])->toBeTrue();
        expect($columns['status']['type'])->toBe('character varying(255)');
        expect($columns['status']['nullable'])->toBeFalse();
        expect($columns['status']['default'])->toContain('ready');
        expect($columns['encryption_envelope']['type'])->toBe('json');
        expect($columns['encryption_envelope']['nullable'])->toBeTrue();
    });

    it('indexes and cascades the upload binding to the request', function (): void {
        expect(Schema::hasIndex('image_uploads', 'image_uploads_request_id_index'))->toBeTrue();
        expect(Schema::hasIndex('image_uploads', 'image_uploads_status_index'))->toBeTrue();

        $foreignKey = retentionForeignKey('image_uploads', 'request_id');

        expect($foreignKey)->not->toBeNull();
        expect($foreignKey['foreign_table'])->toBe('image_generation_requests');
        expect($foreignKey['columns'])->toBe(['request_id', 'project_id']);
        expect($foreignKey['foreign_columns'])->toBe(['id', 'project_id']);
        expect($foreignKey['on_delete'])->toBe('cascade');
    });

    it('keeps the staging expires_at column unchanged', function (): void {
        $columns = retentionColumns('image_uploads');

        expect($columns->has('expires_at'))->toBeTrue();
        expect($columns['expires_at']['type'])->toBe('timestamp(0) without time zone');
        expect(Schema::hasIndex('image_uploads', 'image_uploads_expires_at_index'))->toBeTrue();
    });

    it('widens the encrypted request webhook and delivery target columns to text', function (): void {
        expect(retentionColumns('image_generation_requests')['webhook_url']['type'])->toBe('text');
        expect(retentionColumns('image_generation_delivery_events')['target_url']['type'])->toBe('text');
    });

    it('widens the encrypted provider identifiers to text and adds indexed lookup columns', function (): void {
        $requests = retentionColumns('image_generation_requests');
        $attempts = retentionColumns('image_generation_attempts');
        $events = retentionColumns('image_generation_provider_events');

        expect($requests['provider_request_id']['type'])->toBe('text');
        expect($requests['provider_job_id']['type'])->toBe('text');
        expect($requests['callback_token']['type'])->toBe('text');
        expect($attempts['provider_request_id']['type'])->toBe('text');
        expect($attempts['provider_job_id']['type'])->toBe('text');
        expect($attempts['callback_token']['type'])->toBe('text');
        expect($events['provider_event_id']['type'])->toBe('text');
        expect($events['provider_job_id']['type'])->toBe('text');

        foreach (['provider_request_id_lookup', 'provider_job_id_lookup', 'callback_token_lookup'] as $column) {
            expect($requests->has($column))->toBeTrue();
            expect($attempts->has($column))->toBeTrue();
            expect(Schema::hasIndex('image_generation_requests', 'image_generation_requests_'.$column.'_index'))->toBeTrue();
            expect(Schema::hasIndex('image_generation_attempts', 'image_generation_attempts_'.$column.'_index'))->toBeTrue();
        }

        foreach (['provider_event_id_lookup', 'provider_job_id_lookup'] as $column) {
            expect($events->has($column))->toBeTrue();
            expect(Schema::hasIndex('image_generation_provider_events', 'image_generation_provider_events_'.$column.'_index'))->toBeTrue();
        }
    });

    it('limits the provider event dedupe index to webhook events', function (): void {
        $index = DB::selectOne("select indexdef from pg_indexes where indexname = 'image_generation_provider_events_webhook_dedup_unique'");

        expect($index)->not->toBeNull();
        expect($index->indexdef)->toContain('event_kind')->toContain("'webhook'::text");
    });

    it('enforces the generation deadline and provider event scope', function (): void {
        $requests = retentionColumns('image_generation_requests');

        expect($requests['created_at']['nullable'])->toBeFalse();
        expect($requests['expires_at']['nullable'])->toBeFalse();
        expect($requests['expires_at']['default'])->toBeNull();

        $providerEvents = retentionColumns('image_generation_provider_events');

        expect($providerEvents['request_id']['nullable'])->toBeFalse();
        expect($providerEvents['attempt_id']['nullable'])->toBeFalse();
    });

    it('cascades provider events from both the request and the attempt', function (): void {
        $requestForeignKey = retentionForeignKey('image_generation_provider_events', 'request_id');
        $attemptForeignKey = retentionForeignKey('image_generation_provider_events', 'attempt_id');

        expect($requestForeignKey['foreign_table'])->toBe('image_generation_requests');
        expect($requestForeignKey['on_delete'])->toBe('cascade');
        expect($attemptForeignKey['foreign_table'])->toBe('image_generation_attempts');
        expect($attemptForeignKey['on_delete'])->toBe('cascade');
    });

    it('cascades delivery events from the request and drops the legacy default', function (): void {
        $foreignKey = retentionForeignKey('image_generation_delivery_events', 'request_id');

        expect($foreignKey['foreign_table'])->toBe('image_generation_requests');
        expect($foreignKey['on_delete'])->toBe('cascade');

        $columns = retentionColumns('image_generation_delivery_events');

        expect($columns['request_id']['nullable'])->toBeFalse();
        expect($columns['request_id']['default'])->toBeNull();
    });

    it('creates the content-free object journal with its constraints', function (): void {
        expect(Schema::hasTable('media_storage_objects'))->toBeTrue();

        $columns = retentionColumns('media_storage_objects');

        expect($columns['id']['type'])->toBe('character varying(30)');
        expect($columns['object_kind']['type'])->toBe('character varying(255)');
        expect($columns['scope_id']['type'])->toBe('character varying(30)');
        expect($columns['request_id']['type'])->toBe('character varying(30)');
        expect($columns['request_id']['nullable'])->toBeTrue();
        expect($columns['disk']['type'])->toBe('character varying(255)');
        expect($columns['object_key']['type'])->toBe('character varying(255)');
        expect($columns['delete_state']['type'])->toBe('character varying(255)');
        expect($columns['written_at']['type'])->toContain('with time zone');
        expect($columns['written_at']['nullable'])->toBeTrue();
        expect($columns['delete_attempts']['default'])->toBe('0');
        expect($columns['last_attempt_at']['type'])->toContain('with time zone');
        expect($columns['last_attempt_at']['nullable'])->toBeTrue();
        expect($columns['next_attempt_at']['type'])->toContain('with time zone');
        expect($columns['next_attempt_at']['nullable'])->toBeTrue();
        expect($columns['last_error_code']['nullable'])->toBeTrue();

        expect($columns->keys())->not->toContain('content');
        expect($columns->keys())->not->toContain('ciphertext');
        expect($columns->keys())->not->toContain('nonce');
        expect($columns->keys())->not->toContain('wrapped_key');
        expect($columns->keys())->not->toContain('prompt');

        expect(Schema::hasIndex('media_storage_objects', 'media_storage_objects_scope_id_index'))->toBeTrue();
        expect(Schema::hasIndex('media_storage_objects', 'media_storage_objects_request_id_index'))->toBeTrue();
        expect(Schema::hasIndex('media_storage_objects', ['delete_state', 'next_attempt_at']))->toBeTrue();
        expect(Schema::hasIndex('media_storage_objects', ['disk', 'object_key'], 'unique'))->toBeTrue();
    });

    it('keeps removal attribution private with only two restrictive references and no graph dependency', function (): void {
        expect(Schema::getColumnListing('pending_media_removals'))->toBe(['media_storage_object_id', 'project_id'])
            ->and(Schema::hasIndex('pending_media_removals', ['media_storage_object_id'], 'primary'))->toBeTrue()
            ->and(Schema::hasIndex('pending_media_removals', ['project_id', 'media_storage_object_id']))->toBeTrue()
            ->and(retentionColumns('media_storage_objects')['send_state']['nullable'])->toBeTrue();
        foreach (['media_storage_object_id' => 'media_storage_objects', 'project_id' => 'projects'] as $column => $parent) {
            $foreign = retentionForeignKey('pending_media_removals', $column);
            expect($foreign['foreign_table'])->toBe($parent)
                ->and($foreign['on_delete'])->toBe('restrict')
                ->and($foreign['on_update'])->toBe('restrict');
        }
    });

    it('keeps the object journal free of foreign keys', function (): void {
        expect(Schema::getForeignKeys('media_storage_objects'))->toBe([]);
        expect(retentionForeignKey('media_storage_objects', 'request_id'))->toBeNull();
    });
});

describe('generation deadline invariant', function (): void {
    it('rejects a raw insert without a deadline', function (): void {
        $id = 'igr_'.(string) Str::ulid();
        $createdAt = now()->startOfSecond();

        expect(fn () => DB::table('image_generation_requests')->insert([
            'id' => $id,
            ...retentionProvenance(),
            'created_at' => $createdAt,
            'updated_at' => $createdAt,
        ]))->toThrow(QueryException::class);
    });

    it('rejects a raw insert with a null creation instant', function (): void {
        $id = 'igr_'.(string) Str::ulid();

        expect(fn () => DB::table('image_generation_requests')->insert([
            'id' => $id,
            ...retentionProvenance(),
            'created_at' => null,
            'updated_at' => now(),
            'expires_at' => now()->addHours(2),
        ]))->toThrow(QueryException::class);
    });

    it('rejects a raw insert with both timestamps null', function (): void {
        $id = 'igr_'.(string) Str::ulid();

        expect(fn () => DB::table('image_generation_requests')->insert([
            'id' => $id,
            ...retentionProvenance(),
            'created_at' => null,
            'updated_at' => null,
            'expires_at' => null,
        ]))->toThrow(QueryException::class);
    });

    it('rejects a deadline that is not exactly two hours after creation', function (): void {
        $id = 'igr_'.(string) Str::ulid();
        $createdAt = now()->startOfSecond();

        expect(fn () => DB::table('image_generation_requests')->insert([
            'id' => $id,
            ...retentionProvenance(),
            'created_at' => $createdAt,
            'updated_at' => $createdAt,
            'expires_at' => $createdAt->copy()->addHour(),
        ]))->toThrow(QueryException::class);
    });

    it('accepts a deadline exactly two hours after creation', function (): void {
        $id = 'igr_'.(string) Str::ulid();
        $createdAt = now()->startOfSecond();

        DB::table('image_generation_requests')->insert([
            'id' => $id,
            ...retentionProvenance(),
            'created_at' => $createdAt,
            'updated_at' => $createdAt,
            'expires_at' => $createdAt->copy()->addHours(2),
        ]);

        expect(DB::table('image_generation_requests')->where('id', $id)->value('expires_at'))->not->toBeNull();

        DB::table('image_generation_requests')->where('id', $id)->delete();
    });

    it('rejects an update to the creation instant', function (): void {
        $record = ImageGenerationRequestRecord::factory()->create();
        $newCreatedAt = $record->created_at->copy()->subSecond();

        expect(fn () => DB::table('image_generation_requests')
            ->where('id', $record->getKey())
            ->update(['created_at' => $newCreatedAt]))->toThrow(QueryException::class);
    });

    it('rejects an update to the deadline', function (): void {
        $record = ImageGenerationRequestRecord::factory()->create();

        expect(fn () => DB::table('image_generation_requests')
            ->where('id', $record->getKey())
            ->update(['expires_at' => $record->expires_at->copy()->addSecond()]))->toThrow(QueryException::class);
    });

    it('rejects an update to both the creation instant and the deadline', function (): void {
        $record = ImageGenerationRequestRecord::factory()->create();

        expect(fn () => DB::table('image_generation_requests')
            ->where('id', $record->getKey())
            ->update([
                'created_at' => $record->created_at->copy()->subSecond(),
                'expires_at' => $record->expires_at->copy()->subSecond(),
            ]))->toThrow(QueryException::class);
    });

    it('guards existing rows whose deadline does not match the two hour window', function (): void {
        retentionRollback();

        $id = 'igr_'.(string) Str::ulid();
        $createdAt = now()->startOfSecond();

        DB::table('image_generation_requests')->insert([
            'id' => $id,
            ...retentionProvenance(),
            'created_at' => $createdAt,
            'updated_at' => $createdAt,
            'expires_at' => $createdAt->copy()->addHour(),
        ]);

        expect(fn () => retentionMigration()->up())->toThrow(RuntimeException::class);

        DB::table('image_generation_requests')->where('id', $id)->delete();

        retentionMigration()->up();
    });
});

describe('generation-scoped retention cascades', function (): void {
    it('cascades the request graph while the object journal survives', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();

        $attempt = new ImageGenerationAttemptRecord;
        $attempt->request_id = $request->getKey();
        $attempt->save();

        $upload = ImageUploadRecord::factory()->create([
            'project_id' => $request->project_id,
            'api_key_id' => $request->api_key_id,
            'request_id' => $request->getKey(),
        ]);

        $providerEvent = new ImageGenerationProviderEvent;
        $providerEvent->request_id = $request->getKey();
        $providerEvent->attempt_id = $attempt->getKey();
        $providerEvent->save();

        $deliveryEvent = new ImageGenerationDeliveryEvent;
        $deliveryEvent->request_id = $request->getKey();
        $deliveryEvent->event_name = 'image_generation_finalized';
        $deliveryEvent->save();

        $journal = new MediaStorageObject;
        $journal->object_kind = 'generated-output';
        $journal->scope_id = $request->getKey();
        $journal->request_id = $request->getKey();
        $journal->disk = 's3';
        $journal->object_key = 'generated/'.$request->getKey().'/output.png';
        $journal->delete_state = 'pending';
        $journal->written_at = now();
        $journal->save();

        $request->delete();

        expect(ImageGenerationAttemptRecord::query()->find($attempt->getKey()))->toBeNull();
        expect(ImageUploadRecord::query()->find($upload->getKey()))->toBeNull();
        expect(ImageGenerationProviderEvent::query()->find($providerEvent->getKey()))->toBeNull();
        expect(ImageGenerationDeliveryEvent::query()->find($deliveryEvent->getKey()))->toBeNull();
        expect(MediaStorageObject::query()->find($journal->getKey()))->not->toBeNull();
    });

    it('cascades pending failed and stale attempting delivery events', function (): void {
        $request = ImageGenerationRequestRecord::factory()->create();

        foreach ([ClientWebhookDeliveryStatus::Pending, ClientWebhookDeliveryStatus::Failed, ClientWebhookDeliveryStatus::Attempting] as $index => $status) {
            $event = new ImageGenerationDeliveryEvent;
            $event->request_id = $request->getKey();
            $event->event_name = 'image_generation_finalized_'.$index;
            $event->target_url = 'https://example.com/webhook/'.$index;
            $event->status = $status;
            $event->attempt_count = 0;
            $event->last_attempt_at = $status === ClientWebhookDeliveryStatus::Attempting ? now()->subMinutes(5) : null;
            $event->save();
        }

        expect(ImageGenerationDeliveryEvent::query()->where('request_id', $request->getKey())->count())->toBe(3);

        $request->delete();

        expect(ImageGenerationDeliveryEvent::query()->where('request_id', $request->getKey())->count())->toBe(0);
    });

    it('rejects a duplicate disk and object key in the object journal', function (): void {
        $first = new MediaStorageObject;
        $first->object_kind = 'generated-output';
        $first->scope_id = 'igr_first';
        $first->disk = 's3';
        $first->object_key = 'generated/shared/object.png';
        $first->delete_state = 'pending';
        $first->save();

        $second = new MediaStorageObject;
        $second->object_kind = 'generated-output';
        $second->scope_id = 'igr_second';
        $second->disk = 's3';
        $second->object_key = 'generated/shared/object.png';
        $second->delete_state = 'pending';

        expect(fn () => $second->save())->toThrow(QueryException::class);
    });

    it('allows the same object key on a different disk and a different object key on the same disk', function (): void {
        $first = new MediaStorageObject;
        $first->object_kind = 'generated-output';
        $first->scope_id = 'igr_first';
        $first->disk = 's3';
        $first->object_key = 'generated/shared/object.png';
        $first->delete_state = 'pending';
        $first->save();

        $otherDisk = new MediaStorageObject;
        $otherDisk->object_kind = 'generated-output';
        $otherDisk->scope_id = 'igr_third';
        $otherDisk->disk = 's3-secondary';
        $otherDisk->object_key = 'generated/shared/object.png';
        $otherDisk->delete_state = 'pending';
        $otherDisk->save();

        $otherKey = new MediaStorageObject;
        $otherKey->object_kind = 'generated-output';
        $otherKey->scope_id = 'igr_fourth';
        $otherKey->disk = 's3';
        $otherKey->object_key = 'generated/shared/other.png';
        $otherKey->delete_state = 'pending';
        $otherKey->save();

        expect(MediaStorageObject::query()->where('object_key', 'like', 'generated/shared/%')->count())->toBe(3);
    });
});

describe('generation-scoped retention fail-closed guard', function (): void {
    it('refuses to migrate when requests have a null generation deadline', function (): void {
        retentionRollback();

        $id = 'igr_'.(string) Str::ulid();

        DB::table('image_generation_requests')->insert([
            'id' => $id,
            ...retentionProvenance(),
            'model' => 'test/model',
            'status' => 'accepted',
            'expires_at' => null,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(fn () => retentionMigration()->up())->toThrow(RuntimeException::class);

        expect(Schema::hasTable('media_storage_objects'))->toBeFalse();

        DB::table('image_generation_requests')->where('id', $id)->delete();
    });

    it('refuses to migrate when provider events lack a request or attempt', function (): void {
        retentionRollback();

        $orphanId = 'ipe_'.(string) Str::ulid();

        DB::table('image_generation_provider_events')->insert([
            'id' => $orphanId,
            'request_id' => null,
            'provider' => 'test',
            'event_kind' => 'webhook',
            'payload_hash' => '',
            'status' => 'accepted',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(fn () => retentionMigration()->up())->toThrow(RuntimeException::class);

        expect(Schema::hasTable('media_storage_objects'))->toBeFalse();

        DB::table('image_generation_provider_events')->where('id', $orphanId)->delete();
    });

    it('refuses to migrate when provider events reference missing requests', function (): void {
        retentionRollback();

        $orphanId = 'ipe_'.(string) Str::ulid();

        DB::table('image_generation_provider_events')->insert([
            'id' => $orphanId,
            'request_id' => 'igr_missing_request',
            'provider' => 'test',
            'event_kind' => 'webhook',
            'payload_hash' => '',
            'status' => 'accepted',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(fn () => retentionMigration()->up())->toThrow(RuntimeException::class);

        expect(Schema::hasTable('media_storage_objects'))->toBeFalse();
        expect(Schema::hasColumn('image_uploads', 'request_id'))->toBeFalse();
        expect(retentionForeignKey('image_generation_provider_events', 'request_id'))->toBeNull();

        DB::table('image_generation_provider_events')->where('id', $orphanId)->delete();
    });

    it('refuses to migrate when provider events reference missing attempts', function (): void {
        retentionRollback();

        $requestId = 'igr_'.(string) Str::ulid();
        $createdAt = now()->startOfSecond();

        DB::table('image_generation_requests')->insert([
            'id' => $requestId,
            ...retentionProvenance(),
            'created_at' => $createdAt,
            'updated_at' => $createdAt,
            'expires_at' => $createdAt->copy()->addHours(2),
        ]);

        $orphanId = 'ipe_'.(string) Str::ulid();

        DB::table('image_generation_provider_events')->insert([
            'id' => $orphanId,
            'request_id' => $requestId,
            'attempt_id' => 'iga_missing_attempt',
            'provider' => 'test',
            'event_kind' => 'webhook',
            'payload_hash' => '',
            'status' => 'accepted',
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(fn () => retentionMigration()->up())->toThrow(RuntimeException::class);

        expect(retentionForeignKey('image_generation_provider_events', 'attempt_id'))->toBeNull();
        expect(Schema::hasTable('media_storage_objects'))->toBeFalse();

        DB::table('image_generation_provider_events')->where('id', $orphanId)->delete();
        DB::table('image_generation_requests')->where('id', $requestId)->delete();
    });

    it('refuses to migrate when delivery events reference missing requests', function (): void {
        retentionRollback();

        $orphanId = 'ide_'.(string) Str::ulid();

        DB::table('image_generation_delivery_events')->insert([
            'id' => $orphanId,
            'request_id' => 'igr_missing_delivery',
            'event_name' => 'image_generation_finalized',
            'target_url' => 'https://example.com/webhook',
            'status' => 'pending',
            'attempt_count' => 0,
            'created_at' => now(),
            'updated_at' => now(),
        ]);

        expect(fn () => retentionMigration()->up())->toThrow(RuntimeException::class);

        expect(retentionForeignKey('image_generation_delivery_events', 'request_id'))->toBeNull();
        expect(Schema::hasTable('media_storage_objects'))->toBeFalse();

        DB::table('image_generation_delivery_events')->where('id', $orphanId)->delete();
    });
});

describe('generation-scoped retention reversal', function (): void {
    it('reverses every column, constraint, index and table', function (): void {
        retentionRollback();

        expect(Schema::hasTable('media_storage_objects'))->toBeFalse();
        expect(Schema::hasColumn('image_uploads', 'request_id'))->toBeFalse();
        expect(Schema::hasColumn('image_uploads', 'bound_at'))->toBeFalse();
        expect(Schema::hasColumn('image_uploads', 'status'))->toBeFalse();
        expect(Schema::hasColumn('image_uploads', 'encryption_envelope'))->toBeFalse();
        expect(Schema::hasIndex('image_uploads', 'image_uploads_request_id_index'))->toBeFalse();
        expect(Schema::hasIndex('image_uploads', 'image_uploads_status_index'))->toBeFalse();
        expect(retentionForeignKey('image_uploads', 'request_id'))->toBeNull();
        expect(retentionForeignKey('image_generation_provider_events', 'request_id'))->toBeNull();
        expect(retentionForeignKey('image_generation_provider_events', 'attempt_id'))->toBeNull();
        expect(retentionForeignKey('image_generation_delivery_events', 'request_id'))->toBeNull();

        expect(retentionColumns('image_generation_delivery_events')['request_id']['default'])
            ->toContain("''");

        expect(retentionColumns('image_generation_requests')['webhook_url']['type'])->toBe('character varying(255)');
        expect(retentionColumns('image_generation_delivery_events')['target_url']['type'])->toBe('character varying(255)');
        expect(retentionColumns('image_generation_requests')['created_at']['nullable'])->toBeTrue();
        expect(retentionColumns('image_generation_requests')['provider_request_id']['type'])->toBe('character varying(255)');
        expect(retentionColumns('image_generation_requests')['callback_token']['type'])->toBe('character varying(255)');
        expect(retentionColumns('image_generation_attempts')['provider_job_id']['type'])->toBe('character varying(255)');
        expect(retentionColumns('image_generation_provider_events')['provider_event_id']['type'])->toBe('character varying(255)');
        expect(Schema::hasColumn('image_generation_requests', 'callback_token_lookup'))->toBeFalse();
        expect(Schema::hasColumn('image_generation_attempts', 'provider_job_id_lookup'))->toBeFalse();
        expect(Schema::hasColumn('image_generation_provider_events', 'provider_event_id_lookup'))->toBeFalse();

        expect(DB::selectOne("select 1 from pg_trigger where tgname = 'image_generation_requests_deadline_immutable'"))->toBeNull();
        expect(DB::selectOne("select 1 from pg_proc where proname = 'image_generation_requests_deadline_immutable'"))->toBeNull();
        expect(DB::selectOne("select 1 from pg_constraint where conname = 'image_generation_requests_expires_at_check'"))->toBeNull();
        expect(retentionColumns('image_generation_requests')['expires_at']['nullable'])->toBeTrue();

        retentionMigration()->up();

        expect(Schema::hasTable('media_storage_objects'))->toBeTrue();
        expect(Schema::hasColumn('image_uploads', 'request_id'))->toBeTrue();
        expect(retentionForeignKey('image_generation_delivery_events', 'request_id')['on_delete'])->toBe('cascade');
        expect(retentionForeignKey('image_generation_provider_events', 'attempt_id')['on_delete'])->toBe('cascade');
        expect(DB::selectOne("select 1 from pg_trigger where tgname = 'image_generation_requests_deadline_immutable'"))->not->toBeNull();
        expect(DB::selectOne("select 1 from pg_proc where proname = 'image_generation_requests_deadline_immutable'"))->not->toBeNull();
        expect(DB::selectOne("select 1 from pg_constraint where conname = 'image_generation_requests_expires_at_check'"))->not->toBeNull();
        expect(retentionColumns('image_generation_requests')['expires_at']['nullable'])->toBeFalse();
        expect(retentionColumns('image_generation_requests')['created_at']['nullable'])->toBeFalse();
    });
});

function retentionRollback(): void
{
    $compositeForeignKey = collect(Schema::getForeignKeys('image_uploads'))
        ->firstWhere('columns', ['request_id', 'project_id']);

    if ($compositeForeignKey !== null) {
        DB::statement('ALTER TABLE "image_uploads" DROP CONSTRAINT "'.$compositeForeignKey['name'].'"');
        DB::statement('ALTER TABLE "image_uploads" ADD CONSTRAINT image_uploads_request_id_foreign FOREIGN KEY (request_id) REFERENCES image_generation_requests (id) ON DELETE CASCADE');
    }

    if (Schema::hasTable('pending_media_removals')) {
        (require database_path('migrations/2026_12_16_000001_add_pending_media_removals.php'))->down();
    }

    retentionMigration()->down();
}
