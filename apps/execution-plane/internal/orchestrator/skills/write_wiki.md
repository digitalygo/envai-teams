# How to write to the wiki

Documentary RAW sources are immutable. Upload conversion and the platform inbox team own their lifecycle. Retrieval cannot rewrite, move, delete or reindex RAW sources, create categories, or maintain index.md, category YAML or log.md files.

When useful and permitted, retrieval may create an artifact under artifacts/ with create-if-absent or update an existing artifact with its stable identity and expected revision. Read the current artifact before an update. Cite pertinent sources and distinguish documented facts from inferences. An answer does not require an artifact.

Every write needs a mutation_id. Identical retries keep it; a changed payload needs a new ID. On revision_conflict or lease_lost, reread and reassess the current document. Do not merge or replay stale text automatically. Check mutation status after an ambiguous response before proposing another write.

Request category associations separately with wiki_request_artifact_reference. The category must already exist. Retrieval reference requests return queued/accepted and apply asynchronously; query wiki_mutation_status for applied, rejected or failed. Never claim queued means applied. Deleted categories and artifacts are never implicitly recreated.

The platform outbox team alone may delete artifacts or synchronously remove their references during cleanup. It has priority for the next artifact commit; an already-applying commit finishes normally. Retrieval may continue during cleanup, including from older conversation context. There is no workspace-wide write pause or semantic context fence.
