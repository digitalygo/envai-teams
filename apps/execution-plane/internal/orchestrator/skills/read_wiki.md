# How to read the wiki

The managed wiki uses a database catalog and immutable documentary RAW sources. Markdown content lives in the existing FFS, never in category index or log files.

1. Use `wiki_list_categories` for names and descriptions.
2. Use `wiki_get_category_index` for deterministic entries. Choose raw, artifact, or both. Ranges start at 1 and include both endpoints. `all: true` retrieves every eligible entry without AI selection. Keep the catalog revision when paging and restart if it changes.
3. `wiki_query_category_index` optionally scores relevance with Decisions. Scores are probabilistic; inspect completeness and evaluated counts. GET can retrieve entries excluded by the classifier.
4. Read sources with `wiki_read_source` and artifacts with `wiki_read_artifact`. Artifacts are optional derived material, not the documentary authority. Cite pertinent sources and distinguish inferences from documented facts.

Sources in inbox, outbox or deleted states are not accessible to ordinary retrieval. A source withdrawn since a previous read cannot be read again. Information already present in a conversation may still influence an answer; do not claim a semantic erasure guarantee.

Follow artifact search continuations until `is_complete` is true. Never treat a partial search or provider failure as proof no relevant source exists.

Legacy wiki pages outside managed namespaces remain readable through the legacy tools when the workspace has not activated a managed wiki. Never use legacy paths to bypass the catalog or lifecycle gates.
