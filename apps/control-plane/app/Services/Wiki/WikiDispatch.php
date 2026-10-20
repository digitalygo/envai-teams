<?php

declare(strict_types=1);

namespace App\Services\Wiki;

use App\Models\WikiCategoryEntry;

final class WikiDispatch
{
    public function __construct(private WikiState $state, private CatalogService $catalog, private SourceLifecycleService $sources, private SourceSummaryService $summaries, private ArtifactService $artifacts, private OperationCompletion $completion) {}

    public function execute(WikiActor $actor, string $action, array $arguments): array
    {
        if ($action === 'finish_operation') {
            return $this->completion->finish($actor, $arguments);
        }
        $actor->operation();

        return match ($action) {
            'list_categories' => $this->catalog->categories($actor->workspaceId, $actor->role() === 'inbox'),
            'get_category_index' => $this->catalog->index($actor->workspaceId, $arguments['category_id'], $arguments),
            'resolve_source' => $this->sources->resolve($actor, $arguments),
            'begin_source_summary' => $this->summaries->begin($actor, $arguments),
            'complete_source_summary' => $this->summaries->complete($actor, $arguments),
            'fail_source_summary' => $this->summaries->fail($actor, $arguments),
            'create_category_with_raw' => $this->rawReference($actor, $arguments, true),
            'upsert_raw_reference' => $this->rawReference($actor, $arguments, false),
            'confirm_inbox_file' => $this->sources->confirmInbox($actor, $arguments['path']),
            'confirm_outbox_file' => $this->sources->confirmOutbox($actor, $arguments['file_id']),
            'resolve_artifact' => $this->artifacts->resolve($actor, $arguments),
            'register_artifact_mutation' => $this->artifacts->register($actor, $arguments),
            'project_artifact' => $this->artifacts->project($actor, $arguments['mutation_id']),
            'request_artifact_reference' => $this->artifacts->requestReference($actor, $arguments),
            'remove_artifact_reference' => $this->artifacts->removeReference($actor, $arguments['artifact_id'], $arguments['category_id']),
            'mutation_status' => $this->artifacts->mutationStatus($actor, $arguments['mutation_id']),
            'finish_operation' => $this->completion->finish($actor, $arguments),
            default => throw new WikiException('unknown_wiki_action', 422),
        };
    }

    private function rawReference(WikiActor $actor, array $arguments, bool $create): array
    {
        return $actor->transaction(function () use ($actor, $arguments, $create): array {
            $this->state->lock($actor->workspaceId);
            $fileId = (string) $arguments['file_id'];
            $assignment = $actor->assigned($fileId, 'inbox');
            $categoryId = $create ? null : (string) $arguments['category_id'];
            if ($create && $assignment->classification_status !== 'new_category') {
                throw new WikiException('classification_category_mismatch');
            }
            if (! $create && ($assignment->classification_status !== 'assigned' || $assignment->category_id === null || $assignment->category_id !== $categoryId)) {
                throw new WikiException('classification_category_mismatch');
            }
            $provided = $create ? ($arguments['entry_description'] ?? null) : ($arguments['description'] ?? null);
            $description = $this->summaries->authoritativeDescription($actor, $fileId, $provided);
            $result = $create ? $this->catalog->createWithRaw($actor->workspaceId, $fileId, $arguments['name'], $arguments['description'], $description) : $this->catalog->upsertRaw($actor->workspaceId, $categoryId, $fileId, $description);
            $entry = WikiCategoryEntry::query()->where('workspace_id', $actor->workspaceId)->whereKey($result['entry_id'])->first();
            if ($entry === null || $entry->type !== 'raw' || $entry->target_id !== $fileId || $entry->category_id !== $result['category_id'] || trim($entry->description) !== $description) {
                throw new WikiException('raw_reference_missing');
            }

            return [...$result, 'file_id' => $fileId, 'entry_type' => 'raw', 'description' => $description];
        });
    }
}
