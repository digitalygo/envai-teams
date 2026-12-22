---
type: security
priority: critical
area: images
---

# Generation-scoped media retention and privacy boundary

## Purpose & Context

Envai keeps generated media and every input, lifecycle record, and provider payload that belongs to a generation for one bounded window, then makes the generation unreadable and removes it. The deletion unit is a single generation, not an individual upload, attempt, artifact, or webhook. All durable media content shares one immutable deadline so that no fragment outlives the generation it belongs to.

The obligation has two parts. Content must be physically removed from Envai-controlled stores within the window, and content that may still exist in PostgreSQL backups, WAL, or S3 remnants must become undecipherable when the window closes. Hard deletion alone cannot reach those copies, so every durable media record and object is encrypted before it is written and the only generation-level unwrapping key lives in volatile Redis with an absolute two-hour TTL.

This directive governs current image generation and every later media capability. It does not add audio or video support now. Future media capabilities inherit this policy by default, and a later directive may only narrow or extend it explicitly.

Related directives:

- [Company and project tenancy directive](../auth/DRC-envai-company-project-tenancy.md) defines project ownership of uploads and generations, key attribution, and the content-free billing aggregate that this directive permits to outlive the generation graph.
- `substrate/directives/images/DRC-canonical-image-generation-contract.md` defines the canonical request and the staged upload contract that binds to a generation.
- `substrate/directives/images/DRC-async-image-generation-lifecycle.md` defines the persisted request, attempt, provider event, and delivery records that this directive bounds.
- `substrate/directives/providers/DRC-ai-provider-driver-architecture.md` defines the storage and finalization services that write durable content.

## Actors and Roles

- **API client**: submits prompts, input assets including staged uploads, and a webhook target. Within the active window it can read status and download results. At or after expiry it receives 404 for every read, status, and download operation and has no recovery path.
- **Submission Action**: creates the generation record, sets the immutable `expires_at`, binds staged uploads once, and admits the generation clock. It never stores a draft prompt outside an accepted generation.
- **Encryption layer**: encrypts every durable generation field and object before the database or S3 write, and wraps the generation data key. It never writes plaintext content to a durable store or to a queue payload.
- **Key custodian**: the shared Redis instance that holds per-generation unwrapping keys under a separate logical connection and key prefix, with an absolute TTL and no refresh on read.
- **Result finalizer and lifecycle services**: persist results, artifacts, and events inside the active window only. At or after expiry they no-op and never recreate data.
- **Purge scheduler**: runs the minute purge, hard-deletes the request graph transactionally, and drives physical object deletion from the content-free `media_storage_objects` journal.
- **Object journal worker**: retries idempotent S3 deletes, raises alerts on persistent failure, and never stores content, keys, or ciphertext outside the managed bucket.
- **Operations**: monitor purge coverage, journal backlog, and key-store availability. They operate Redis without persistence and without backups.

### Threat model

- **Postgres backup or WAL reader**: can read ciphertext and wrapped keys after the window, but holds no unwrapping key, so the content stays undecipherable.
- **S3 remnant reader**: may reach a failed-delete or versioned object after the window, but holds only ciphertext with no key.
- **Stolen plaintext or key before expiry**: outside the guarantee. This directive does not claim protection for a compromise that happens inside the live window.
- **Insider with live memory access before expiry**: outside the guarantee.

## Implementation Requirements

### Deletion unit and the generation clock

- The deletion unit is one generation. Uploads, attempts, provider events, delivery records, prompts, and generated outputs are not deleted on their own timers once bound to a generation.
- `image_generation_requests.expires_at` is the single authoritative generation deadline. Attempts, provider events, deliveries, and bound uploads inherit it through their request relation and the shared guards, and no child table carries its own mutable `expires_at` column.
- The generation timer `t0` is server-side acceptance time, recorded as the generation `created_at` at database insert. It is never the provider submit time, the provider completion time, the webhook arrival time, or a client-supplied timestamp.
- `image_generation_requests.expires_at` is immutable and equals `t0` plus two hours. Once written it must not be extended, refreshed, or recomputed by any code path.
- A generation is active if and only if `now < expires_at`, evaluated from the authoritative request row. Every read guard, job, webhook handler, poller, finalizer, and delivery path evaluates this bound against one shared clock source and resolves child deadlines through the request relation.
- The persisted `created_at` is authoritative. Application nodes must not compensate for clock drift in a way that extends the window.

### Project and key attribution and billing aggregates

- Uploads and generations belong to the project of the caller, and every generation request records the `project_id` and `api_key_id` that admitted it, along with an optional hash of the client's opaque `Idempotency-Key` header (`idempotency_key_hash`, indexed as unique with `project_id` on the live request row). These values are non-content routing and authorization metadata. They may be indexed, they are not encrypted content, they live only inside the generation graph, and they are hard-deleted with it at `expires_at`. `api_key_id` and `idempotency_key_hash` must not be copied to `media_storage_objects` or to any structure that outlives the graph, `media_storage_objects` itself must not store `project_id`, and no plaintext or prompt-derived fingerprint column or permanent deduplication state is stored. The only project link permitted to outlive the graph for unresolved removal obligations is the narrow `e320` private two-reference association defined under deletion mechanics below (alongside the separate planned summary projection where explicitly noted).
- On the existing image generation `POST`, omitting `Idempotency-Key` keeps the unchanged new-operation semantics. When `Idempotency-Key` is provided and matches a live active generation of the same project (`now < expires_at` with its Redis unwrapping key available), the submission path decrypts and compares the existing generation-encrypted `request_payload`: an identical payload returns the original generation and preserves its origin `api_key_id` (even when retried with a different valid key of the same project) without dispatching a new attempt or incurring another provider charge, whereas a different payload returns 409. Idempotency is strictly bounded to the live generation graph's lifetime; an expired or key-lost live row cannot be decrypted or replayed, and once purge hard-deletes the graph the hashed identifier is forgotten so the same header can identify a new operation.
- A generation binds only staged uploads of its own project. Cross-project binding is rejected, and quota is aggregated per project.
- The only media accounting that survives purge is an aggregate keyed by project, key, UTC day of admission, currency, and cost category, holding exact decimal totals and counters of priced and unknown observations. It contains no generation, request, attempt, provider, or webhook identifier, no per-generation log, and no individual event disguised as an aggregate.
- The aggregate is updated while the graph is alive, in the same transaction as finalization or observation, applying only the difference against a contribution marker kept on the graph. Duplicate callbacks, fallback, and polling never count twice, and unobserved costs stay unknown.
- Purge uses only already stored non-content metadata. It never decrypts content after expiry or key loss and is never delayed to reconstruct a bill. Any individual media log follows the same purge, and removing only its identifier does not make it retainable.
- Deleting a project, workspace, chat, or company never accelerates, delays, or extends the media deadline. The generation still expires and purges at `expires_at` regardless of storage or child/parent state in either order, with authorized atomic accounting.

### Planned permanent image-generation summary projection (not yet implemented)

- As a narrow approved exception for the future console image dashboard (not yet implemented or runtime-verified), a separate PostgreSQL projection of typed columns only may outlive the two-hour generation purge without an automatic time-based TTL while the owning project and company remain active.
- The projection will have no foreign key to the ephemeral generation graph and will store only: local generation ID, `project_id`, canonical public `model`, registered `provider`, last known canonical `status`, documented timestamps (acceptance `created_at`, first observable submit `submitted_at`, completion `completed_at`, and media `expires_at`), and derivable durations. The read-only summary JSON will be rendered solely from these typed columns.
- The permanent archive will never store per-generation costs, `api_key_id`, `idempotency_key_hash`, prompts or prompt variants, file or upload references, URLs (signed, bucket, webhook target, or provider), request/effective/result/error/provider/delivery payloads, provider job or request IDs, or free text.
- Live generation cost will never be copied into the summary projection; it may be read from the active generation graph only while `now < expires_at` and the Redis unwrapping key is available, and will be `null` after expiry or key loss. Previously purged generations will not be recoverable and no backfill will be performed.
- Access to the summary list and history detail will be restricted to verified human sessions (`UserPrincipal`) authorized on the live project, with no new project API key (`ProjectKeyPrincipal`) list or history right. Existing status and download routes will continue to return `404` at and after `expires_at`, and key-loss fail-closed behavior on active content remains unchanged.
- Deleting a company or project will cut access to the summary projection immediately and trigger bounded, idempotent batch cleanup of its summary rows without waiting for S3 reclamation, and in-flight jobs or finalizers must not recreate rows for a deleted tenant. Existing PostgreSQL backups and WAL archives are not claimed to undergo immediate physical purge on deletion; restore procedures must respect tenant deletion tombstones so revoked access and deleted summary rows are not re-exposed.

### Managed storage and bucket policy

- All media bytes live in one private Contabo AWS-S3-compatible bucket. The disk is selected by the `FILESYSTEM_DISK` environment value through a single configuration source, and every storage path reads that selector instead of a hardcoded disk name.
- Objects are partitioned by managed path prefixes, for example `uploads/`, `generated/`, and `journal/`. Code must only write under the managed prefixes and must reject unmanaged paths.
- The bucket is private by policy. The application must not set a public ACL, must not emit a public object URL, and must not rely on `url()` for delivery.
- Bucket versioning and object lock must remain disabled. A versioned or locked object can survive beyond the window, which breaks the guarantee.
- The S3 client must be ACL-free. Initialization middleware removes generated ACL fields before signing, and requests that attempt to set public ACLs, grants, or ACL-management calls fail before transport.
- Delivery keeps flowing through the application signed route so the attachment disposition, `X-Content-Type-Options: nosniff`, and CSP headers remain authoritative. A signed download URL is valid for the active window only.
- The same bucket, private policy, and prefix discipline apply to every future media capability. Adding objects to a second bucket or a public bucket requires a superseding directive.

### Staged uploads and single-generation binding

- A staged upload is accepted before any generation exists. While unbound it keeps its own staging `expires_at`, two hours after upload, measured from the server-side upload acceptance time.
- A staged upload can bind to exactly one generation. Binding is atomic and idempotent per `(generation, upload)` pair.
- Binding occurs during generation acceptance, before the generation is dispatched. Binding sets the request foreign key on the upload, and the immutable parent request `expires_at` becomes the upload's effective deadline. The staging column is reused, not renamed, and no second generation deadline is copied onto the upload.
- Binding starts a fresh two-hour generation deadline measured from generation acceptance, not from upload time. A generation accepted at upload age one hour and fifty minutes still gets a full two hours.
- Duplicate references to the same upload inside one generation deduplicate to one binding. Repeated `upload_id` occurrences in `input_images`, `input_image`, `mask_image`, or `objects_image` must not create multiple bindings or multiple deadline extensions.
- A second generation cannot reuse a bound upload. It must upload the asset again. There is no shared or long-lived asset pool.
- An unbound upload that reaches two hours is deleted with the same physical-removal and encryption rules as generation content.
- Envai keeps no server-side prompt drafts. Prompt content enters durable storage only as part of an accepted generation and inherits that generation `expires_at`.

### Content in scope of the shared deadline

Every item below shares the generation `expires_at` and is encrypted before any durable write. The storage and deletion sections define the mechanics.

- The prompt and every prompt variant retained for the generation.
- All input kinds: `url`, `base64`, and `upload_id` sources, including fetched or transcoded bytes.
- Staged uploads bound to the generation, and their metadata.
- `request_payload` and `effective_payload` snapshots.
- `result_payload`, `error_payload`, and `result_files` references.
- Attempt rows, including losing attempts, their payloads, and their provider identifiers.
- Provider event payloads and provider event metadata.
- Delivery payloads and the delivery target URL.
- Callback-recoverable data, meaning any value derived from a provider callback that is persisted locally.
- Generated outputs and every losing-attempt output artifact, including objects that are never referenced by the winning result.

Chat persistence is outside this directive. Workspace wiki, skills, memory, and other non-media state are outside this directive.

### Encryption envelope and volatile key custody

- Encrypt every durable generation field and object before the database or S3 write. Durable stores hold ciphertext, nonces, authenticated metadata, and wrapped data keys only.
- Use one generation data key per generation. Encrypt it under a generation unwrapping key held only in Redis, and store only the wrapped data key and its metadata durably.
- The per-generation unwrapping key lives in the existing shared Redis under a separate logical connection and key prefix. Do not add a Redis service, a second datastore, or a durable key service.
- The key TTL is absolute and equals the generation window. Reading or unwrapping a key must never extend its TTL. There is no refresh path.
- Redis runs without RDB, AOF, volumes, snapshots, or backups, consistent with the existing policy that all Redis is pure cache.
- Complete loss of the Redis key is an accepted early-loss condition. If the key disappears, active generations become unrecoverable before `expires_at`, and the system fails closed instead of falling back to a durable key.
- Generation keys, ciphertext, and decrypted content must never appear in queue payloads, logs, metrics, traces, or error messages.
- Queue payloads carry identifiers only. A job that needs content loads and unwraps it inside the worker while the generation is active.

### Boundary behavior at and after expiry

- When `now >= expires_at`, every read, status, download, and artifact route returns 404 with no recovery path and no body that reveals whether the generation existed.
- Jobs, polling, fallback, finalization, and delivery no-op once the generation is expired. They must never recreate records, artifacts, key material, or journal entries.
- No grace period exists. Every access, read, job, finalization, and delivery path stops exactly at `expires_at`, and no in-flight transaction, retry, or clock adjustment extends it. Physical S3 reclamation is the only work that may continue past `expires_at`, and it does so only because key expiry already makes every remnant undecipherable.
- A webhook is processed only when it matches a live, active attempt. Matched-live processing follows the normal idempotent path.
- An unknown, unmatched, expired, or late webhook returns a generic 200 acknowledgement. The handler must not create a request row, an attempt row, a provider event row, a payload hash, or any payload copy. There is no orphan webhook retention.
- Every provider webhook request passes through one uniform provider webhook rate limit, applied identically to matched, unknown, unmatched, expired, and late callbacks. The limiter is counted without generation or match state, and its response must not reveal whether the callback matched or whether the generation existed.
- Generation identifiers are opaque, server-generated ULIDs with no sequential, ordered, or guessable component. No sequential, incrementing, or client-supplied identifier is ever used for a generation, so generic 200 and 404 responses cannot be linked or enumerated.
- The acknowledge-and-drop response must be indistinguishable across unknown and expired callbacks so it does not confirm generation existence.
- A purge that runs at the boundary must be safe to run concurrently with a webhook that arrives in the same instant. One side wins on a transactional guard, and the loser no-ops.

### Deletion mechanics and the object journal

- At and after expiry, the purge hard-deletes the generation graph in PostgreSQL: the request row, its attempt rows, provider event rows, delivery rows, and any content-bearing child rows. Deletion is a real `DELETE`, not a soft delete or a status flag.
- Physical S3 deletion runs from a durable, content-free journal named `media_storage_objects`. It records the object key, the generation identifier, the write timestamp, and the delete state. It never records content, keys, ciphertext, or provider payloads.
- `media_storage_objects` has no cascade foreign key to the generation graph. A journal row must survive request-graph deletion until the physical object absence is confirmed, so it is not removed with the cascading purge and only its own worker deletes it.
- Every object written for a generation joins the journal at write time, including generated outputs, losing-attempt outputs, bound uploads, and transcoded intermediate assets.
- Journal deletion is idempotent and retried with backoff. A persistent failure raises an alert and keeps the journal entry. It must never keep plaintext or content rows alive.
- A journal entry is deleted immediately after the object is confirmed absent or the delete is confirmed. The journal never becomes a per-generation audit trail after completion.
- The journal is the only content-free removal queue that may outlive the content rows, and it is content-free by construction. Under the accepted, narrowly scoped `e320` authorization (approved implementation contract for local implementation and verification; not yet deployed or activated) and the implemented `e353` ordinary-route decision (implemented in code with no deployment and no real covered enrollment or live storage qualification), the separate `e320` private identifying two-reference association linking `project_id` to the exact unresolved `media_storage_objects` journal row is retained and may also outlive the generation graph strictly until confirmed physical removal or absence closure, even past the cleanup overrun alert threshold (`deadline_at`, default 60 seconds).
- The `e320` association is created atomically at reservation before any storage I/O (including uploads, generation outputs, losing-attempt outputs, and intermediate or staging assets) and is removed atomically together with the `media_storage_objects` row only after physical removal or absence is confirmed. It stores only the two references (`project_id` and the unresolved journal row reference), carries no `api_key_id`, generation, request, attempt, provider, or webhook ID, content, cost, or storage coordinates, and has no secondary uses (no API, Console, reporting, telemetry, billing, log, or metric exposure; restricted solely to authorized Laravel reservation, confirmation/reclamation, and project/company cleanup closure paths, with targeted operational access limited to incident investigation).
- Under `e320` and `e353`, failed or unknown storage writes never prove removal, and overrun past the cleanup alert threshold triggers continued retries and alerts rather than TTL completion or early deletion of the association or journal row. On the ordinary route, deletion revokes access immediately, media purge shares immutable deadlines regardless of storage or child state in both orders with authorized atomic accounting, known technical `media_storage_objects` rows continue to be retried even without project evidence with no global wait, and there is no default live qualification. For `PROJECT` or `COMPANY` cleanup intents only (preserving workspace and chat cleanup), without independent positive proof of whole-scope coverage (including after `deadline_at` or when the known journal is empty), the affected `PROJECT` intent remains `pending` with `finished_at` `null` and its `COMPANY` intent awaits it (including when an expected child intent is absent) while media purge and storage/journal retry continue; `processing` is transient only, and existing `completed` intents are not reopened. No data backfill, retroclassification, or broadened coverage or enrollment is performed (requiring independent positive coverage proof rather than inferring coverage from an empty journal or bucket), `e259` remains inactive, and the two-hour media retention boundary, cryptographic boundary, and tenant isolation are never weakened.
- After completion and removal of the journal row (and, for `e320`-covered linked rows, atomic removal of its `e320` association; reclaiming unlinked legacy rows remains ordinary journal-only removal retried even without project evidence with no global wait and proves no tenant coverage, with no retroclassification or broadened enrollment), only aggregate content-free operational counters remain, such as backlog size, delete attempts, and failure counts. No per-generation audit record is retained.
- Key expiry is the cryptographic boundary. After the key TTL passes, even an incomplete physical delete, a backup copy, or an S3 remnant is undecipherable because no unwrapping key exists.
- Deletion failure must never cause a content-bearing row to be retained. When the database delete commits, the content is gone from the query surface regardless of the journal state.

### Operations, logging, and purge schedule

- The purge runs at least once per minute and must not overlap with itself. Use a lock or an equivalent guard so two purge runs cannot process the same generation concurrently.
- Purge runs are bounded and incremental. A large backlog must not extend any individual generation deadline, because the deadline is `expires_at`, not purge progress.
- Logs record generation identifiers, timings, outcomes, retry counts, and alert state only. Logs must not contain prompts, inputs, generated content, keys, wrapped keys, ciphertext, or provider payloads.
- Alert on journal backlog, repeated delete failure, and key-store loss. Key-store loss is an availability event, not a confidentiality event.
- Metrics must not embed content, key material, or per-generation secrets.

### Future media capabilities

- A future audio or video capability inherits the deletion unit, the acceptance clock, the immutable two-hour `expires_at`, the shared-deadline content scope, the encryption envelope, the volatile key custody, the boundary behavior, and the purge and journal mechanics without a new directive.
- A future media directive may change window length, codec handling, or provider-specific constraints, but it must state explicitly why the change is safe for the guarantee. Silence means this policy applies.
- No future media capability may reintroduce public objects, versioning, object lock, durable keys, or orphan callback retention.
- This directive does not authorize building audio or video support now.

## Inputs & Outputs

### Inputs to the retention boundary

| Input | Source | Constraint |
| --- | --- | --- |
| generation acceptance | Submission Action | Records `created_at` (`t0` is this instant) and optional hashed `Idempotency-Key` routing metadata (`unique(project_id, hash)`) bounded to the live graph |
| staged upload acceptance | Upload endpoint | Starts a two-hour staging timer |
| `upload_id` binding | Generation acceptance | Atomic, once per generation, grants a fresh generation deadline |
| provider callback | Provider webhook route | Processed only when matched to a live active attempt, under the uniform provider webhook rate limit |
| purge trigger | Scheduler | Runs at least once per minute without overlap |
| key-store state | Shared Redis | Absolute TTL, no refresh, no persistence |

### Outputs from the retention boundary

| Output | Destination | Retention |
| --- | --- | --- |
| encrypted generation content | PostgreSQL and S3 | Until `expires_at`, then hard-deleted |
| wrapped data key and envelope metadata | PostgreSQL and S3 | Until `expires_at`, then hard-deleted |
| generation unwrapping key | Shared Redis separate connection and prefix | Absolute TTL equal to the window, no refresh |
| content-free `media_storage_objects` entry | PostgreSQL | Until physical object absence is confirmed, then deleted immediately |
| status and download responses | API client | 404 at and after `expires_at` |
| generic webhook acknowledgement | Unknown or expired callbacks | Immediate, no persistence, same rate limit as matched callbacks |

## Edge / Failure Cases

- **Webhook arrives at the expiry boundary**: the transactional guard decides a winner. If purge wins, the webhook returns generic 200 and persists nothing. There is no grace window for the loser.
- **Unknown or expired webhook**: generic 200, no row, no hash, no payload, no payload log. It passes through the same uniform provider webhook rate limit as matched traffic, and the limiter never reveals the callback status.
- **Physical S3 delete is retried after `expires_at`**: the retry is reclamation only. The key is already gone, so the remnant is undecipherable, and the journal entry is removed as soon as the object is confirmed absent.
- **Redis loses a generation key early**: active reads fail closed, the generation becomes unrecoverable before `expires_at`, and no durable fallback key exists.
- **Redis restarts without persistence**: same as key loss. The system must not attempt to recover keys from a durable store.
- **Purge runs while a finalizer is mid-flight**: key expiry makes unwrapping fail, the finalizer no-ops, and the purge deletes the graph. No partial plaintext rows survive.
- **S3 delete fails**: the `media_storage_objects` entry stays, an alert fires, retries continue, and no content row is retained to compensate.
- **Database delete fails**: the transaction rolls back, the generation stays expired, and reads still return 404 because the read guard uses `expires_at`, not row presence.
- **Duplicate `upload_id` in one generation**: one binding, one deadline, no extra staging extension.
- **Second generation references a bound upload**: rejected or forced to reupload. It never inherits the first generation binding.
- **Staged upload is never bound**: it is deleted at two hours with the same physical-removal rules.
- **Prompt supplied without generation acceptance**: nothing durable is written. There are no server-side prompt drafts.
- **Bucket has versioning or object lock enabled**: the guarantee is violated. Deployment validation must fail closed.
- **Client requests a download after expiry**: 404 without body detail, no signed URL, no recovery.
- **Image generation `POST` with `Idempotency-Key`**: within the active window, the same project and header with the same decrypted `request_payload` return the original generation and origin `api_key_id` without re-dispatching or re-billing (even across different keys of the project), while a different payload returns 409; an expired or key-lost live graph cannot be decrypted or replayed, and after purge hard-deletes the graph the header is forgotten and starts a new generation.
- **Purge lock cannot be acquired**: the run skips and retries on the next minute rather than overlapping.
- **`media_storage_objects` row orphaned by a database restore**: it is content-free and must be reconciled, not decrypted.

## Acceptance Criteria

- [ ] The deletion unit is one generation, and no upload, attempt, artifact, or event carries an independent retention timer once bound.
- [ ] The boundary covers every media generation, current and future, while chat persistence and other non-media state stay outside it.
- [ ] `t0` is the server-side generation acceptance time, and `expires_at = created_at + 2 hours` is immutable.
- [ ] `image_generation_requests.expires_at` is the single authoritative generation deadline; attempts, provider events, deliveries, and bound uploads inherit it through request relations and guards, and no child carries a duplicated mutable `expires_at` column.
- [ ] No grace period exists at `expires_at`: access, read, finalization, and delivery stop exactly at the deadline, and no in-flight transaction, retry, or clock adjustment extends it.
- [ ] Physical S3 reclamation may retry after `expires_at` only because key expiry already makes the ciphertext inaccessible, and reclamation never restores access or extends content retention.
- [ ] Generation identifiers are opaque, server-generated ULIDs, with no sequential, incrementing, or client-supplied identifier.
- [ ] Every provider webhook request passes through one uniform provider webhook rate limit applied identically to matched, unknown, unmatched, expired, and late callbacks, and the limiter never reveals match or generation status.
- [ ] Every read guard evaluates `now < expires_at` before serving content, status, or downloads.
- [ ] All media bytes live in one private Contabo AWS-S3-compatible bucket selected by `FILESYSTEM_DISK` through a single configuration source.
- [ ] Writes are restricted to managed path prefixes and the application never emits a public object URL or public ACL.
- [ ] Bucket versioning and object lock are disabled and deployment validation fails closed when they are enabled.
- [ ] A staged upload keeps its staging `expires_at` while unbound, and binding sets the request foreign key and makes the immutable parent deadline its effective deadline without a column rename.
- [ ] Binding grants a fresh two-hour generation deadline measured from generation acceptance.
- [ ] Duplicate references to the same upload inside one generation produce one binding, and a different generation must upload again.
- [ ] No server-side prompt draft is persisted outside an accepted generation.
- [ ] The prompt, all input kinds, bound uploads, request and effective payloads, result and error payloads, attempts, provider event payloads, delivery payloads and target, callback-recoverable data, and generated and losing-attempt outputs share the generation `expires_at`.
- [ ] Every durable generation field and object is encrypted before the database or S3 write, and durable stores hold ciphertext and wrapped data keys only.
- [ ] The per-generation unwrapping key lives only in the existing shared Redis under a separate logical connection and key prefix; no second datastore is added.
- [ ] The key TTL is absolute, is never refreshed on read, and Redis runs without RDB, AOF, volumes, or backups.
- [ ] Key loss is accepted as early inaccessibility and no durable fallback key exists.
- [ ] At and after `expires_at`, every read, status, and download route returns 404 with no recovery path.
- [ ] Jobs, polling, fallback, finalization, and delivery no-op for expired generations and never recreate records, artifacts, or keys.
- [ ] Unknown, unmatched, and expired webhooks return generic 200 and persist no row, no hash, and no payload, under the same uniform provider webhook rate limit as matched callbacks.
- [ ] No orphan webhook retention exists anywhere in the lifecycle.
- [ ] Purge hard-deletes the generation request graph in PostgreSQL rather than soft-deleting or flagging it.
- [ ] Physical S3 deletion runs from a durable content-free `media_storage_objects` journal with idempotent retries and alerts; it has no cascade foreign key to the generation graph, it survives request-graph deletion, and each row is deleted immediately after the object absence is confirmed.
- [ ] After completion only aggregate content-free operational counters and the project, key, day, currency billing aggregate remain, and no per-generation audit record survives the generation (the planned typed no-TTL summary projection for verified human sessions, once implemented, will store only local generation ID, `project_id`, canonical `model`, `provider`, `status`, lifecycle timestamps, and derivable durations, excluding costs, keys, idempotency hashes, prompts, URLs, and payloads).
- [ ] When implemented, the planned summary projection will cut access immediately on company or project deletion, remove summary rows via bounded idempotent cleanup without waiting on S3, prevent in-flight jobs from recreating rows for a deleted tenant, and require backup restores to respect tenant deletion tombstones without claiming immediate physical purge of existing backups.
- [ ] `project_id`, `api_key_id`, and the optional hashed `Idempotency-Key` routing metadata on the generation graph expire and are hard-deleted with it (with no plaintext or prompt-derived fingerprint column and no permanent deduplication state), `media_storage_objects` itself holds no `project_id`, `api_key_id`, or `idempotency_key_hash`, and the billing aggregate holds no generation, request, or provider identifier.
- [ ] Under the accepted `e320` authorization (approved implementation contract, not yet deployed or activated) and the implemented `e353` decision (implemented in code with no deployment and no real covered enrollment), the `e320` private identifying two-reference association linking `project_id` to the exact unresolved `media_storage_objects` row is retained, created atomically at reservation before any storage I/O, survives request-graph or parent deletion until confirmed physical removal or absence (even past the cleanup overrun alert threshold), and is removed atomically with the journal row only after confirmation.
- [ ] The `e320` association stores no `api_key_id`, generation/request/attempt/provider/webhook ID, content, cost, or storage coordinates, has no secondary uses (API, Console, reporting, telemetry, billing, logs, or metrics), enforces no TTL completion and no early deletion, performs no data backfill, retroclassification, or broadened coverage/enrollment of unlinked historical rows, keeps `e259` inactive, and does not weaken the two-hour retention or cryptographic boundary; failed or unknown writes never prove removal.
- [ ] On the ordinary route under `e353`, deletion revokes access immediately, purge shares immutable deadlines regardless of storage or child state in both orders with authorized atomic accounting, known technical `media_storage_objects` rows retry even without project evidence with no global wait, there is no default live qualification, the positive whole-scope coverage guard applies to `PROJECT` or `COMPANY` intents only (preserving workspace and chat cleanup), without independent positive coverage proof the affected `PROJECT` intent remains `pending` (`finished_at` `null`) and its `COMPANY` intent awaits it (including when an expected child intent is absent) while purge and retry continue (including after `deadline_at` or when the known journal is empty), `processing` is transient only, and existing `completed` intents are not reopened.
- [ ] Optional `Idempotency-Key` on image generation `POST` compares against the existing generation-encrypted `request_payload` while the graph is live (`now < expires_at` and key available), returns the original generation and origin `api_key_id` without re-dispatching or provider re-billing on a matching payload (even with another valid project key), returns 409 on payload mismatch, cannot decrypt or replay an expired or key-lost graph, and forgets the identifier after purge so the header can identify a new operation.
- [ ] The billing aggregate is updated only by the difference against a graph-held marker in the finalize or observation transaction, never double counts duplicate callbacks, and never delays or decrypts at purge.
- [ ] A deletion failure never retains plaintext or content-bearing rows, and key expiry is the cryptographic boundary.
- [ ] The guarantee excludes copies downloaded before expiry, external provider or recipient retention, stolen plaintext or key before expiry, and live-memory forensics.
- [ ] Envai-controlled backup and S3 remnants are undecipherable after key expiry.
- [ ] Queue payloads carry identifiers only, and logs contain no content, keys, or ciphertext.
- [ ] The purge runs at least once per minute without overlapping.
- [ ] Boundary tests cover the exact instant before, at, and after `expires_at` for read, webhook, poll, finalize, and delete paths.
- [ ] No schema backfill is performed because the system is not deployed.

## Constraints / Non-goals

- This directive does not add audio or video generation. It states the policy that future media inherits.
- This directive does not cover chat persistence, workspace wiki, skills, or memory state.
- This directive does not guarantee protection for copies downloaded before expiry, content retained by an external provider or recipient, plaintext or keys stolen before expiry, or live-memory forensics.
- This directive does not authorize a second Redis service, a durable key service, KMS, Vault, or database-wrapped permanent keys.
- This directive does not authorize public objects, per-object ACLs, bucket versioning, or object lock.
- This directive does not define concrete migration files or exact column names; the schema shape is fixed by the lifecycle directive and the retention plan.
- This directive performs no schema backfill, no data change on existing records, and no broadened coverage or enrollment; the `e320` authorization (an approved implementation contract only, not yet deployed or activated) and the implemented `e353` ordinary-route decision (no deployment and no real covered enrollment) retain the `e320` pair, keep `e259` inactive, do not reopen existing `completed` intents, and introduce no API, OpenAPI, SDK, or expectation changes.
- This directive does not cover pricing or non-media telemetry. Billing is limited to the content-free aggregate defined in the project and key attribution section and in [Company and project tenancy directive](../auth/DRC-envai-company-project-tenancy.md), and the planned typed no-TTL summary projection (not yet implemented) will never store per-generation costs, keys, idempotency hashes, prompts, URLs, or payloads.

## Open Questions

None.
