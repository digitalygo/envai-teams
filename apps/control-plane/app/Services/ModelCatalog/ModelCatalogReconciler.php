<?php

declare(strict_types=1);

namespace App\Services\ModelCatalog;

use App\Services\ModelCatalog\Data\ModelCatalogEntry;
use App\Services\ModelCatalog\Data\ModelCatalogSnapshot;
use App\Services\ModelCatalog\Data\ModelCatalogSyncResult;
use App\Services\ModelCatalog\Exceptions\ModelCatalogSyncException;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\DB;

final class ModelCatalogReconciler
{
    /**
     * @var list<string>
     */
    private const UPDATED_COLUMNS = [
        'provider',
        'display_name',
        'released_at',
        'description',
        'canonical_slug',
        'hugging_face_id',
        'context_length',
        'max_completion_tokens',
        'pricing',
        'catalog_metadata',
        'architecture',
        'supported_parameters',
        'default_parameters',
        'reasoning',
        'knowledge_cutoff',
        'upstream_expiration_date',
        'alias_target',
        'is_moderated',
        'upstream_available',
        'last_seen_at',
        'synced_at',
        'upstream_payload_hash',
        'updated_at',
    ];

    public function __construct(
        private readonly int $shrinkThresholdPercent,
        private readonly string $lockKey,
        private readonly int $lockSeconds,
    ) {}

    public static function fromConfig(): self
    {
        return new self(
            (int) config('envai.model_catalog.shrink_threshold_percent', 20),
            (string) config('envai.model_catalog.lock_key', 'envai:model-catalog:openrouter-sync'),
            (int) config('envai.model_catalog.lock_seconds', 900),
        );
    }

    /**
     * @param  callable(): ModelCatalogSnapshot  $fetchSnapshot
     * @param  callable(): ModelCatalogSnapshot  $fetchConfirmation
     */
    public function reconcile(callable $fetchSnapshot, callable $fetchConfirmation): ModelCatalogSyncResult
    {
        $lock = Cache::lock($this->lockKey, $this->lockSeconds);

        if (! $lock->get()) {
            return ModelCatalogSyncResult::overlapping();
        }

        try {
            $snapshot = $this->confirmShrink($fetchSnapshot(), $fetchConfirmation);

            return DB::transaction(function () use ($snapshot): ModelCatalogSyncResult {
                $this->assertFresh($snapshot);

                return $this->apply($snapshot);
            });
        } finally {
            $lock->release();
        }
    }

    /**
     * @param  callable(): ModelCatalogSnapshot  $fetchConfirmation
     */
    private function confirmShrink(ModelCatalogSnapshot $snapshot, callable $fetchConfirmation): ModelCatalogSnapshot
    {
        $availableIds = DB::table('models')->where('upstream_available', true)->pluck('id')->all();

        if ($availableIds === []) {
            return $snapshot;
        }

        $snapshotIds = $snapshot->ids();
        $removed = array_diff($availableIds, $snapshotIds);

        if ((count($removed) / count($availableIds)) * 100 <= $this->shrinkThresholdPercent) {
            return $snapshot;
        }

        $confirmed = $fetchConfirmation();

        if (! $this->sameIds($snapshotIds, $confirmed->ids())) {
            throw ModelCatalogSyncException::unconfirmedShrink();
        }

        return $confirmed;
    }

    /**
     * @param  list<string>  $left
     * @param  list<string>  $right
     */
    private function sameIds(array $left, array $right): bool
    {
        sort($left);
        sort($right);

        return $left === $right;
    }

    private function assertFresh(ModelCatalogSnapshot $snapshot): void
    {
        $watermark = DB::table('models')->max('synced_at');

        if ($watermark === null) {
            return;
        }

        if ($snapshot->capturedAt->lessThanOrEqualTo(CarbonImmutable::parse((string) $watermark))) {
            throw ModelCatalogSyncException::staleSnapshot();
        }
    }

    private function apply(ModelCatalogSnapshot $snapshot): ModelCatalogSyncResult
    {
        $timestamp = CarbonImmutable::now()->format('Y-m-d H:i:s.uP');
        $ids = $snapshot->ids();
        $existing = DB::table('models')->whereIn('id', $ids)->pluck('id')->all();

        $rows = array_map(
            fn (ModelCatalogEntry $entry): array => $this->row($entry, $timestamp),
            $snapshot->entries,
        );

        DB::table('models')->upsert($rows, ['id'], self::UPDATED_COLUMNS);

        $unavailable = DB::table('models')
            ->whereNotIn('id', $ids)
            ->update([
                'upstream_available' => false,
                'synced_at' => $timestamp,
                'updated_at' => $timestamp,
            ]);

        return new ModelCatalogSyncResult(
            created: count($ids) - count($existing),
            updated: count($existing),
            unavailable: $unavailable,
            overlapping: false,
        );
    }

    /**
     * @return array<string, mixed>
     */
    private function row(ModelCatalogEntry $entry, string $timestamp): array
    {
        return [
            'id' => $entry->id,
            'provider' => $entry->provider,
            'display_name' => $entry->displayName,
            'released_at' => $entry->releasedAt->format('Y-m-d H:i:s'),
            'description' => $entry->description,
            'canonical_slug' => $entry->canonicalSlug,
            'hugging_face_id' => $entry->huggingFaceId,
            'context_length' => $entry->contextLength,
            'max_completion_tokens' => $entry->maxCompletionTokens,
            'pricing' => $this->encode($entry->pricing),
            'catalog_metadata' => $this->encode($entry->catalogMetadata),
            'architecture' => $this->encode($entry->architecture),
            'supported_parameters' => $this->encode($entry->supportedParameters),
            'default_parameters' => $this->encode($entry->defaultParameters),
            'reasoning' => $this->encode($entry->reasoning),
            'knowledge_cutoff' => $entry->knowledgeCutoff,
            'upstream_expiration_date' => $entry->upstreamExpirationDate,
            'alias_target' => $this->encode($entry->aliasTarget),
            'is_moderated' => $entry->isModerated,
            'upstream_available' => true,
            'last_seen_at' => $timestamp,
            'synced_at' => $timestamp,
            'upstream_payload_hash' => $entry->payloadHash,
            'created_at' => $timestamp,
            'updated_at' => $timestamp,
        ];
    }

    /**
     * @param  array<array-key, mixed>|null  $value
     */
    private function encode(?array $value): ?string
    {
        if ($value === null) {
            return null;
        }

        return json_encode($value, JSON_THROW_ON_ERROR);
    }
}
