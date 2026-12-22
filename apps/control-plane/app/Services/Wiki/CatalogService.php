<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiArtifact;
use App\Models\WikiCategory;
use App\Models\WikiCategoryEntry;
use App\Models\WikiSource;
use Illuminate\Support\Facades\DB;

final class CatalogService
{
    public function __construct(private WikiState $state) {}

    public function categories(string $workspaceId, bool $includePending = false): array
    {
        return DB::transaction(function () use ($workspaceId, $includePending): array {
            $state = $this->state->lock($workspaceId);
            $query = WikiCategory::query()->where('workspace_id', $workspaceId)->orderBy('created_at')->orderBy('id');
            if (! $includePending) {
                $ids = $this->visibleEntries($workspaceId)->pluck('category_id')->unique();
                $query->whereIn('id', $ids);
            }

            return ['categories' => $query->get()->map(fn ($category) => ['category_id' => $category->id, 'name' => $category->name, 'description' => $category->description])->all(), 'catalog_revision' => $state->catalog_revision];
        });
    }

    public function index(string $workspaceId, string $categoryId, array $options = []): array
    {
        $type = $options['type'] ?? null;
        $all = filter_var($options['all'] ?? false, FILTER_VALIDATE_BOOLEAN);
        $from = (int) ($options['from'] ?? 1);
        $to = (int) ($options['to'] ?? 50);
        if ($type !== null && ! in_array($type, ['raw', 'artifact'], true) || $from < 1 || $to < $from || $all && (isset($options['from']) || isset($options['to']))) {
            throw new WikiException('invalid_catalog_range', 422);
        }

        return DB::transaction(function () use ($workspaceId, $categoryId, $options, $type, $all, $from, $to): array {
            $state = $this->state->lock($workspaceId);
            WikiCategory::query()->where('workspace_id', $workspaceId)->whereKey($categoryId)->firstOrFail();
            if (isset($options['catalog_revision']) && (int) $options['catalog_revision'] !== $state->catalog_revision) {
                throw new WikiException('catalog_revision_changed');
            }
            $query = $this->visibleEntries($workspaceId)->where('category_id', $categoryId);
            if ($type !== null) {
                $query->where('type', $type);
            }
            $total = $query->count();
            $query->orderBy('inserted_at')->orderBy('id');
            if (! $all) {
                $query->skip($from - 1)->take($to - $from + 1);
            }
            $sourceName = WikiSource::query()->select('original_name')
                ->whereColumn('wiki_sources.workspace_id', 'wiki_category_entries.workspace_id')
                ->whereColumn('wiki_sources.id', 'wiki_category_entries.target_id')
                ->where('wiki_category_entries.type', 'raw');
            $entries = $query->addSelect(['original_name' => $sourceName])->get()->map(function ($entry): array {
                $data = ['entry_id' => $entry->id, 'type' => $entry->type, 'target_id' => $entry->target_id, 'canonical_path' => $entry->canonical_path, 'description' => $entry->description, 'inserted_at' => $entry->inserted_at->toISOString()];
                if (is_string($entry->original_name)) {
                    $data['original_name'] = $entry->original_name;
                }

                return $data;
            })->all();
            $start = $all ? 1 : $from;

            return ['entries' => $entries, 'total_count' => $total, 'returned_count' => count($entries), 'requested_range' => $all ? null : ['from' => $from, 'to' => $to], 'actual_range' => $entries === [] ? null : ['from' => $start, 'to' => $start + count($entries) - 1], 'catalog_revision' => $state->catalog_revision, 'is_complete' => $all || $to >= $total];
        });
    }

    public function createWithRaw(string $workspaceId, string $fileId, string $name, string $description, string $entryDescription): array
    {
        $this->nonempty($name, $description, $entryDescription);

        return DB::transaction(function () use ($workspaceId, $fileId, $name, $description, $entryDescription): array {
            $state = $this->state->lock($workspaceId);
            $source = $this->eligibleSource($workspaceId, $fileId);
            $category = WikiCategory::query()->create(['workspace_id' => $workspaceId, 'created_by_user_id' => $source->created_by_user_id, 'name' => trim($name), 'description' => trim($description)]);
            $entry = $this->writeRawEntry($category, $source, $entryDescription);
            $this->state->changed($state);

            return ['category_id' => $category->id, 'entry_id' => $entry->id];
        });
    }

    public function upsertRaw(string $workspaceId, string $categoryId, string $fileId, string $description): array
    {
        $this->nonempty($description);

        return DB::transaction(function () use ($workspaceId, $categoryId, $fileId, $description): array {
            $state = $this->state->lock($workspaceId);
            $source = $this->eligibleSource($workspaceId, $fileId);
            $category = WikiCategory::query()->where('workspace_id', $workspaceId)->whereKey($categoryId)->firstOrFail();
            $entry = $this->writeRawEntry($category, $source, $description);
            $this->state->changed($state);

            return ['category_id' => $categoryId, 'entry_id' => $entry->id];
        });
    }

    public function removeEmptyCategories(string $workspaceId): void
    {
        WikiCategory::query()->where('workspace_id', $workspaceId)->whereNotIn('id', WikiCategoryEntry::query()->where('workspace_id', $workspaceId)->select('category_id'))->delete();
    }

    public function visibleEntries(string $workspaceId)
    {
        return WikiCategoryEntry::query()->where('workspace_id', $workspaceId)->where(function ($query) use ($workspaceId): void {
            $query->where(function ($raw) use ($workspaceId): void {
                $raw->where('type', 'raw')->whereIn('target_id', WikiSource::query()->where('workspace_id', $workspaceId)->where('lifecycle', 'raw')->whereNull('withdrawn_at')->select('id'));
            })->orWhere(function ($artifact) use ($workspaceId): void {
                $artifact->where('type', 'artifact')->whereIn('target_id', WikiArtifact::query()->where('workspace_id', $workspaceId)->where('status', 'live')->select('id'));
            });
        });
    }

    private function writeRawEntry(WikiCategory $category, WikiSource $source, string $description): WikiCategoryEntry
    {
        return WikiCategoryEntry::query()->updateOrCreate(['workspace_id' => $source->workspace_id, 'category_id' => $category->id, 'type' => 'raw', 'canonical_path' => $source->canonical_raw_path], ['target_id' => $source->id, 'description' => $description, 'inserted_at' => WikiCategoryEntry::query()->where('category_id', $category->id)->where('type', 'raw')->where('target_id', $source->id)->value('inserted_at') ?? now()]);
    }

    private function eligibleSource(string $workspaceId, string $fileId): WikiSource
    {
        $source = WikiSource::query()->where('workspace_id', $workspaceId)->whereKey($fileId)->lockForUpdate()->firstOrFail();
        if (! in_array($source->lifecycle, ['inbox', 'raw'], true) || $source->withdrawn_at !== null) {
            throw new WikiException('source_withdrawn');
        }

        return $source;
    }

    private function nonempty(string ...$values): void
    {
        foreach ($values as $value) {
            if (trim($value) === '') {
                throw new WikiException('empty_catalog_description', 422);
            }
        }
    }
}
