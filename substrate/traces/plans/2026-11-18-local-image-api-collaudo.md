---
document_type: mycelium-plan
plan_id: 2026-11-18-local-image-api-collaudo
status: blocked
created_at: 2026-11-18
planner: orchestrator
baseline_version: 1
execution_owner: orchestrator
execution_started_at: 2026-11-18
last_updated_at: 2026-11-19
---

# Isolated local Teams API and console for image testing

## Current execution snapshot

- **Status:** Application configuration, connectivity, storage and one selectable model are verified. Successful real-image generation remains blocked on provider-account verification; Pi maintenance stays canceled.
- **Baseline identity:** `2026-11-18-local-image-api-collaudo`, version 1, 18 November 2026.
- **Execution baseline:** Teams `alpha` at `83979ec1ce939f0313dffefcc586cac7d3426301`, matching the resolved remote default. The already approved console redirect dependency correction and its scoped directive precede this runtime plan and must be preserved.
- **Active phase:** Await operator verification of API-provider credit before a separately initiated real-image test. Preserve the configured services and the observed failed operation without automatically retrying it.
- **Last verified checkpoint:** Quality-gate-a and security-review-specialist-a PASS on the final 47-file manifest `eaf45c7c0d36f612055059d04d56dde98c88a553e6d04aec713b60166456712c`. Native callback authentication, fail-closed refresh, encrypted S3 write/read/decrypt/delete cleanup, one curated GPT Image 2 profile and full OpenAI/Replicate configuration-chain readiness are verified.
- **Last successful checks:** Independent root Make: 155 Pest tests/1037 assertions, full PHP coverage 874/984 (88.8%), 126 executed CLI cases, 17 HTTP checks and Pint 21 files. BE curation: 8 tests/101 assertions, 96.0% class coverage; callback hooks 3/20 at 88.8%, connection 43/189. Secret-import helper: 6 tests, independently traced 114/128 executable lines (89.1%). Sixteen requested services remain running; ephemeral tests are removed.
- **Open blockers:** A failed operation appeared during final verification, created at 12:29 CET with owner attribution but otherwise unestablished initiating origin. Its OpenAI attempt reports HTTP 429 and `credit_balance_exhausted`; the Replicate prediction is failed. Unknown billing and history remain preserved. No successful paid end-to-end generation is claimed. Other uncurated models and Fal/BFL prerequisites are outside this one-model handoff.
- **Required approvals and gates:** User approved a local Teams API, console, test project and key, use of updated `alpha`, and only the specific `follow-redirects 1.16.1` to `1.16.2` dependency patch. Independent deterministic checks, quality judgment, dependency preflight and security review remain required. No paid calls, existing database reset, production deployment, commit or push is authorized.
- **Next action:** Ask the operator to verify available API credit for the configured OpenAI key. Do not modify Pi, purchase credit, automatically repeat a failed submission or claim paid success. After funding is verified, a new manual or separately authorized test can establish actual generation.

## Planner baseline

### Problem statement

Provide a persistent, isolated local Teams instance the developer can open to edit project configuration and manage a project API key. Preserve existing Teams and Envai application containers, secrets and data. Leave the requested instance running after verified handoff.

### Research and evidence

- Root `AGENTS.md`, `.github/CONTRIBUTING.md`, `Makefile`, and `docs/contributing/console.md` govern the root Make/container workflow, cookie/CSRF console authentication, explicit secret declarations and seeder safety.
- The infrastructure and tenancy directives under `apps/control-plane/substrate/directives/` govern routing, database ownership, local-only fixtures, verified humans and project-scoped keys.
- The canonical Caddyfile routes image APIs to Laravel and ATP streams to Go. Human configuration CRUD and image endpoints do not require starting the Go gateway. This bounded runtime does not claim an operational chat/ATP service.
- The historical seed-only migrations now have empty `up` and `down` methods. Do not revive their old fixtures or run `DatabaseSeeder`, which would create a known demo login.
- `ApiKeyService::createForProject` is the existing issuer. A verified company admin can manage project settings without global super-admin rights.
- The patched console developer produced a separate static export and `envai-console-patched:local`, image ID `sha256:1096d6d8656a2797cf175b38decb398ee84d43c634a1c214e42cb5a404d4dd75`. Their test/build claims still require independent checks.
- Initial Trivy findings include the approved real console dependency issue and third-party cache development lockfile findings. Actual dependency graphs, final hashes, applicability and remaining uncertainties must be assessed rather than interpreting scan exit zero as a pass.

### Hypotheses, decisions, and rationale

- Use one new Compose project and fresh PostgreSQL volume, one nonpersistent Redis, Laravel app/worker/scheduler, the patched static console and the canonical edge routing. No exposed database ports, public bind or direct PHP streaming route is needed.
- Keep runtime configuration and helpers under ignored `tmp/teams-local-api-20261118/`; do not modify the product Makefile, root `.env`, existing containers or another repository. Invoke the root Makefile with an additional ignored makefile and explicit Compose overrides.
- Prefer compatible Podman operation. A cached Docker image may be exported/imported without migrating any existing environment. Any necessary fallback requires observed incompatibility evidence.
- Use a private, root-of-instance secret source for explicit environment placeholders and the Laravel `.env` mount. Never import the unrelated existing root `.env`; no Compose `env_file` or non-secret `.env` settings.
- Initialize schema through existing Laravel migrations on the verified fresh target only. Create test data through an explicit local-only Laravel seeder mounted from the ignored runtime directory. No data migration or ordinary-startup reseeding.
- Create one verified company admin, company, explicit project and official 30-day project key. Generate a strong random login password. Store credentials only in private ignored files; never print them or pass values as CLI arguments.
- Restart must not reset passwords, roles, project edits, deleted resources or key revocations. Inconsistent or unexpected bootstrap state fails closed rather than resetting data.
- No real provider credentials, live inference, remote model sync, storage writes or synthetic paid results. Missing external prerequisites remain explicit limitations.

### Planned phases

#### Phase 1: isolated runtime and explicit fixture bootstrap

- **Objective:** Start the requested API and console with protected credentials and isolated persistent data.
- **Planner predictions:** Ignored Compose/make/helper/seeder/test files under the runtime directory only; no product PHP or schema changes. Existing lockfile correction and directive are preserved.
- **Proposed steps:** Implement the private configuration, verify target identity, start only the new datastores, migrate and explicitly seed once, then start HTTP/worker/scheduler/console/edge consumers.
- **Predicted verification:** Root Make-driven configuration validation, guarded bootstrap tests with at least 80% executable delta coverage, PHP formatting, and API/login checks that print only sanitized statuses. Check loopback binding, nonpersistent Redis, private file permissions and no existing-stack mutations.
- **Completion criterion:** Independently verified local account and project key work; bootstrap is local-only and idempotent without resetting later user edits.

#### Phase 2: independent integration and dependency verification

- **Objective:** Verify the actual instance and final console dependency/artifact state.
- **Planner predictions:** Evidence under ignored `evidence/`; no credential values in evidence or traces.
- **Proposed steps:** Independently rerun console checks required by its guide, runtime delta checks, real browser login and project editing, key authorization and persistence checks. Rescan the final dependency inventories with the current vulnerability database and preserve immutable evidence.
- **Predicted verification:** Console install/lint/format/typecheck/tests/build/browser tests through root Make; runtime tests and manual browser/API checks; filesystem scan hashes and all-severity applicability assessment. No claim that an image or OS packages were scanned.
- **Completion criterion:** All mapped delta tests pass, executable delta coverage is at least 80%, no unresolved canonical HIGH/CRITICAL fixed finding, and remaining limits are explicit.

#### Phase 3: gates and handoff

- **Objective:** Close independent quality and security reviews and give usable local access instructions.
- **Planner predictions:** Frozen review inputs include the console lock correction, scoped directive and ignored executable runtime files, excluding secret values and execution traces.
- **Proposed steps:** Run deterministic verification first, delegate quality judgment, then perform threat-model-informed read-only security review. Correct only evidenced defects within the approved contract and repeat required checks/reviews. Record closure and leave only the requested instance running.
- **Predicted verification:** Exact quality and security verdicts tied to reviewed file hashes and scan evidence; final lifecycle/port checks and unrelated-change inspection.
- **Completion criterion:** Passing required gates, truthful external-service limitations, private credential file paths and exact start/stop commands, with no production or cross-repository change implied.

## Execution ledger

### Ledger rules

Only the orchestrator appends material evidence here. Developer claims are not acceptance; phases remain open until independently verified. Preserve the baseline and record variations explicitly.

### Phase 1 execution checkpoints

#### Checkpoint 2026-11-18T10:30:12+01:00: baseline validation and resumption

- **Event:** Continued the user-authorized local setup after the narrow dependency patch handoff.
- **Planner prediction:** Isolated operational setup with existing product behavior, not a new product feature.
- **Subagent claims:** Console patch resolved through Bun, 2272 tests passing, static export built and a separate patched image produced.
- **Orchestrator finding:** Current tracked product diff is exactly one console package resolution and integrity change. The new security directive is task-owned. The runtime namespace is not yet created.
- **Independently verified facts:** `git status`, `git diff`, branch/default resolution and HEAD checked; host port 8121 has no listener. Legacy seed-only migration bodies and official key issuer inspected. The companion BE worktree has existing image-migration work and will not be modified.
- **Decision and impact:** Proceed with one operational writer. No backend race: this is isolated configuration plus single-writer migration execution, not competing architecture implementations.
- **Next action:** Delegate phase 1 under the acceptance contract above.

#### Checkpoint 2026-11-18: operational implementation independently verified

- **Event:** Phase 1 completed after sequential A, B and C implementation handoffs; rejected intermediate implementations were not accepted as closure.
- **Planner prediction:** Isolated local data, official project key and no startup reseeding.
- **Subagent claims:** A initially reported a working runtime; B corrected secret handling and source mounts; C corrected engine ownership, actual database identity and media configuration.
- **Orchestrator finding:** A left empty mount placeholders outside the ignored directory and used secret-bearing curl arguments; B still inherited the wrong default engine and left plaintext local media configuration. Bounded diagnosis preceded the C correction. All useful data and credentials were preserved, with no blanket rollback.
- **Independently verified facts:** All 15 final runtime files matched `evidence/runtime/c-owned.sha256`; no host source placeholders remain. Seven services are running in the dedicated Podman namespace. Private directory and file modes are 0700 and 0600. Normal startup uses retained-volume labels and a read-only PostgreSQL cluster/database fingerprint and neither migrates nor seeds.
- **Decision and impact:** Preserve the final implementation as the correction baseline, not as a security-approved completion. Real generation is not enabled.
- **Next action:** Complete independent integration verification and gates.

### Phase 2 execution checkpoints

#### Checkpoint 2026-11-18: independent tests, browser and filesystem preflight completed

- **Event:** Phase 2 verification completed; no paid provider or real storage call was made.
- **Planner prediction:** Root Make-driven tests, real browser editing, broad dependency inventory scan and honest coverage limits.
- **Subagent claims:** Developer checks were inspected but not used as independent acceptance.
- **Orchestrator finding:** The canonical console manifest is unchanged and its sole dependency correction resolves and installs `follow-redirects 1.16.2`. Source Caddy routing is unchanged. Cache development lock metadata is not the canonical deployed dependency graph.
- **Independently verified facts:** Root Make runtime checks passed: 33 tests/331 assertions, 35 lifecycle checks, 17 live HTTP checks, Pint and 409/461 PHP lines covered (88.7%). Three upstream auth suites passed 67 tests/241 assertions. Console install/lint/format/typecheck and 2272 tests passed, with 97.05% line coverage; production build and 226 browser tests passed. A real browser logged in, changed the project description, observed it after reload, restored it and viewed the existing key list without revealing a token. Original console output was preserved and restored.
- **Decision and impact:** Filesystem scan completed with Trivy 0.76.2 and the current 18 November DB. Final report SHA-256 is `4990934d8ee542013e22440d937424a7c4f5a84cf154b3693d6fc212a5965a2f`; canonical HIGH is fixed. Four cached upstream development-lock HIGH records are inventory artifacts, not resolved runtime dependencies, independently confirmed against the canonical graph. Development-only inventory filtering and two lower-severity applicability uncertainties remain explicit. No image, OS or secret-scan claim is made.
- **Next action:** Independent quality judgment and security review.

### Phase 3 execution checkpoints

#### Checkpoint 2026-11-18: quality passed and security blocked

- **Event:** User resumed after a pause; baseline, code hashes, private file modes and running namespace were rechecked at 12:03:37+01:00. Quality judgment returned PASS; security returned BLOCKED with three concrete findings.
- **Planner prediction:** Critical-path independent reviews, no completion claim while blocking findings remain.
- **Subagent claims:** `quality-gate-a`: PASS. `security-review-specialist-a`: BLOCKED, with complete review and matching hashes at both boundaries. No fallback was invoked to overrule that valid verdict.
- **Orchestrator finding:** The findings concern inherited exported secrets taking precedence over the private Compose env file, `unless-stopped` recovery bypassing Make's pre-listener database check, and PHP multipart plaintext staging outside tmpfs. No credential leak or historical database use was demonstrated.
- **Independently verified facts:** Reviewed code manifest SHA-256 is `1283d703615e71bbdd739f0fb2ec62c1e8d0f66320305f148113beab0feb591a`; console lock is `bc1c48440194388adba81677e572a39d1b6e149484e22893a5f5ff97faf6fdd2`; scoped directive is `133f446a991376543d4d5ccb6977cfb6e75694abc1c1eff1ed6feb1adc03c452`. Read-only review context and sanitized deterministic evidence are under `tmp/teams-local-api-20261118/evidence/`.
- **Decision and impact:** Inherited-secret isolation and memory-backed upload staging are compatible defect corrections. Disabling automatic restarts changes recovery behavior, while preserving automatic recovery with equivalent guards is more involved; obtain an explicit developer decision rather than silently changing that workflow. The existing security verdict remains blocking.
- **Next action:** Ask the single restart-workflow question and then delegate bounded correction, repeat affected independent tests, quality and security review.

#### Checkpoint 2026-11-18: compatible automatic-recovery corrections accepted

- **Event:** The local workflow and automatic restarts were preserved. The request to ignore security was not used as a waiver or as a passing review.
- **Planner prediction:** Compatible defect corrections may proceed without changing the approved workflow; security blocking findings require correction and re-review.
- **Subagent claims:** A new bounded backend A task cleared inherited secret variables, added native Laravel connection/reconnect and queue-loop identity checks, and pinned native PHP temporary files to bounded tmpfs. A subsequent task pinned the configuration-cache path after a concrete stale-cache bypass was identified.
- **Orchestrator finding:** The final implementation does not disable `unless-stopped`, add a service, alter source providers or schema, reset data, or introduce a manual recovery requirement. The ignored read-only provider wrapper preserves the canonical five providers and adds the local guard. All three PHP services pin `APP_CONFIG_CACHE` to an absent file under the read-only classes mount, preventing a stale writable bootstrap cache from bypassing that wrapper.
- **Independently verified facts:** Final root Make runs passed Pint on 14 files, 41 runtime tests/433 assertions, 44 executed lifecycle checks and 17 live HTTP checks. Complete PHP coverage is 484/549, 88.1%, including uncovered CLI/bootstrap entrypoints in the denominator. The first correction also independently passed all three existing auth suites, 67 tests/241 assertions. Native synthetic multipart ingress, actual first/reconnect events, invalid cached-connection purge and fresh Laravel stale-cache control/pinned/mismatched cases were exercised. Developer-only additional checks are recorded separately and are not substituted for these independent runs.
- **Decision and impact:** Accepted as bounded corrections under the existing local contract. Automatic recovery remains available; real provider/storage integration remains outside the delivered setup.
- **Next action:** Final independent gates and continuity check.

#### Checkpoint 2026-11-18T13:00:39+01:00: gates and local setup closed

- **Event:** Phase 3 completed after the final coherent correction passed both gate stages.
- **Planner prediction:** No closure with a blocking quality or security verdict; reviews must match the final code.
- **Subagent claims:** Final `quality-gate-a`: PASS. Final `security-review-specialist-a`: PASS, with all 19 manifest entries matching at both review boundaries; no in-scope blocking finding remains. Prior BLOCKED findings remain recorded as corrected, not waived.
- **Orchestrator finding:** Final runtime manifest SHA-256 is `21fb0679b447270fa9b3b947e8308ecddd73281a7397a7c4e46ddca9fa718082`. Console lock and scoped directive hashes remain unchanged. Fresh corrected Trivy report SHA-256 is `c664c22557576137b2aaf7cfe3e894898956f1863e4b0ab6616034697f3fcfa9`; all six dependency hashes match. The four cache HIGH records remain verified inventory metadata, not the canonical deployment graph. HtmlSanitizer meta-refresh and Caddy OpenTelemetry applicability remain explicit lower-severity uncertainties; the scan does not cover image OS packages.
- **Independently verified facts:** The final manifest matched again after review; all seven requested Podman services were running with only `127.0.0.1:8121` published. Secret directory and file modes remained 0700/0600. No verifier or test container remained. The leader explicitly signed out the owned browser verification session and closed its disposable tab. No paid provider, actual media upload, S3 write, external email, production deployment, commit or push occurred.
- **Decision and impact:** Local setup is complete and left running as requested. This does not close the separate real-image end-to-end integration prerequisites.
- **Next action:** User handoff and append the compact summary to the existing local-stack operation record.

### Provider configuration follow-up checkpoints

#### Checkpoint 2026-11-18: user credentials received without disclosure

- **Event:** The user confirms adding provider keys to the canonical private file after being instructed not to post values in chat.
- **Planner prediction:** Original setup intentionally excluded real provider credentials; this is a later scoped authorization and does not change that historical baseline.
- **Subagent claims:** Locators identify seven supported variable names and the current empty Compose overrides; no secret contents were read by research agents.
- **Orchestrator finding:** Metadata-only Dotenv parsing inside the existing control-plane container confirms OpenAI, Vertex, Fal, Replicate, Recraft and BytePlus keys are present. Black Forest Labs remains absent. All three original core secrets match the running process and no assignment is duplicated. S3 credential names are absent.
- **Independently verified facts:** Canonical private modes are 0700/0600. Branches and HEAD remain approved. All 14 services remain running after the previous recovery. No actual credential, individual credential hash, provider request or paid call was emitted.
- **Decision and impact:** Wire only the supplied provider key variables into the three PHP services and sanitize inherited overrides, preserving encrypted but unconfigured S3, internal-only PHP networks, current identities and inactive model catalog. Pure configuration readiness is not verification against upstream accounts.
- **Next action:** Single-writer configuration task and regression verification; no schema, dependency, business logic or frontend changes.

#### Checkpoint 2026-11-18: provider key loading accepted with verifier boundary restored

- **Event:** User-provided API keys applied without exposing values or contacting upstream providers. Final quality and security PASS after a concrete verifier mount finding was corrected.
- **Planner prediction:** The later authorization permits six supplied credentials only in the three PHP services, while preserving the closed network and offline storage.
- **Subagent claims:** A wires the seven canonical placeholders and inherited-variable sanitization and updates fake test isolation. B terminates before delivering a verifier fix; no files changed. Sequential fallback C mounts only owner credential, project key and marker in a private tmpfs for the verifier and moves the canonical env metadata check to the authorized host Make context.
- **Orchestrator finding:** Six API credentials are present and match the private file, process and Laravel configuration in control plane, worker and scheduler; Black Forest Labs is empty. Core values are unchanged. Pure readiness finds OpenAI/Vertex/Recraft/BytePlus locally configured, Fal missing FAL_WEBHOOK_USER_ID and Replicate missing REPLICATE_WEBHOOK_SECRET. No claim is made about real account validity or public callback reachability.
- **Independently verified facts:** The initial mount exposed provider-bearing control-plane.env to an auxiliary verifier; its BLOCKED was retained. The corrected verifier has exact three-file read-only mounts beneath 0700 tmpfs, no canonical/application env, no provider environment and only the internal network. The orchestrator reran 45 tests/549 assertions, 65 Make cases, 17 live HTTP checks and Pint; complete PHP coverage 483/548 (88.1%). A separate ephemeral mount-visibility probe emitted only seven true booleans, then was removed. No persistent container identity changed during this correction; the original apply recreated only three PHP services and preserved eleven others.
- **Decision and impact:** Quality-gate-a PASS and security-review-specialist-a PASS on manifest `b906500889d23007f804aa1934c97d093636df9f582454e1ca69db7c6fdf1ab3`, matching at both boundaries. Fresh filesystem report `013a6483f3b8b7dd5d0b16ff79f30ebdcf6d018e0c330a6d71d63e92f5bdc977` uses the current Trivy 0.76.2 DB and unchanged six dependency hashes. Cache development-lock inventory distinction and lower-severity uncertainties remain explicit; no image OS scan claim. Private files were not rewritten and no provider/S3/inference request occurred.
- **Next action:** Request storage configuration and continue the broader BE integration plan's outstanding prerequisites; no automatic model activation or paid test.

### Contabo storage follow-up checkpoints

#### Checkpoint 2026-11-18T17:00:00+01:00: storage inputs and execution baseline revalidated

- **Event:** User identifies endpoint `https://eu2.contabostorage.com`, bucket `cristian-prati-dev`, and confirms entering both S3 credentials in the canonical private file.
- **Planner prediction:** Original runtime intentionally kept storage empty and PHP offline; later configuration requires a bounded follow-up rather than rewriting that baseline.
- **Subagent claims:** Four locator and four analyzer delegations identify the applicable storage/privacy authorities, the runtime preflight dependency on the offline guard, and the explicit connectivity approval boundary.
- **Orchestrator finding:** Replace the offline-only storage configuration guard with an authorized private Contabo configuration guard; retain database identity, encryption, no public URLs, verifier isolation and internal-only networks. Region `eu2` and path-style addressing match the located Contabo usage; no credential or policy validity is inferred from configuration.
- **Independently verified facts:** Chezmoi and fast-forward sync succeed. Teams branch/default and HEAD are unchanged. All 19 reviewed runtime hashes match `b906500889d23007f804aa1934c97d093636df9f582454e1ca69db7c6fdf1ab3`; all 14 retained services run. Root Make metadata-only parsing confirms both S3 names present, original core values unchanged, no duplicate assignment and file mode 0600. Live Podman network inspection confirms internal-only isolation. Status baseline is recorded in the ignored status directory.
- **Decision and impact:** Proceed with a single configuration writer, fake isolated tests and independent gates. No private file rewrite, dependency/schema/source change, S3 request, public exposure, network change or paid work is authorized by this slice.
- **Next action:** Delegate minimal runtime plumbing and tests; verify actual loaded configuration, then ask the separate connectivity question.

#### Checkpoint 2026-11-18: Contabo configuration loading accepted; connectivity decision pending

- **Event:** The bounded configuration step is complete. Broader live image integration remains blocked rather than being reported ready.
- **Planner prediction:** V-004 permits configuration loading only and retains the earlier connectivity and paid-call boundaries.
- **Subagent claims:** A fails with provider 402 before editing; B returns after seven partial edits without completing checks; C finishes the existing edits, applies only the three PHP definitions and supplies sanitized evidence. All prior useful progress and user credentials are preserved.
- **Orchestrator finding:** Seven ignored runtime files change. Explicit AWS placeholders and inherited-variable exclusion protect the canonical source. The real startup preflight validates the authorized private/encrypted target instead of requiring empty storage. Tests force fake AWS values in every adapter. An optional `LOCAL_CONFIG_ONLY=1` narrows apply to the three PHP services without weakening database guards or changing default startup. Tests run in a disposable PHP container against the verified dedicated testing database.
- **Independently verified facts:** Root Make `LOCAL_CONFIG_ONLY=1 local-pint local-test local-test-make local-verify` passes: 47 tests/688 assertions, complete runtime PHP coverage 489/554 (88.2%), 77 Make cases and 17 local HTTP checks. Root Make `s3-post s3-isolation s3-inventory` independently proves exact AWS/core/provider input-process-config matches, encryption/private visibility/IMDS settings, internal-only PHP networking, no AWS/provider/canonical env in auxiliary services or verifier, exact verifier file isolation and all 14 services running. Only the three PHP definitions are recreated; eleven others retain identities and start times. No ephemeral resources remain. The developer's separate 34-row BE helper was inspected but not rerun or used as independent acceptance; no BE delta exists.
- **Decision and impact:** Quality-gate-a PASS and security-review-specialist-a PASS on the 23-file runtime-plus-audit package `79568bfb27e6fbf67161059be3774a0ec7dccf815c2c705a2918f34fa9b2cbef`, verified before/after both reviews. Runtime-only manifest is `a01f6934a4c5d815994315e5ab70cc4e30c633ef119ab7d814949a0c167681c5`. Fresh Trivy report `90177d54a8965714c9f0d5791005f4e7c7808fd2dd84c2060cf751b2638d4407` uses the current 18 November DB and unchanged six dependency hashes; the prior inventory distinction and lower-severity uncertainties remain explicit. No private file rewrite, S3 request, provider request, model activation, public endpoint or paid generation occurred.
- **Next action:** Obtain the scoped connectivity decision, then validate bucket policy and access without inference before preparing callbacks and the remaining integration prerequisites.

### Connectivity approval and blocked handoff

#### Checkpoint 2026-11-18: connectivity authorized; documentation pair exhausted without edits

- **Event:** User explicitly answers yes to outbound Internet for the three Teams PHP services and a temporary HTTPS tunnel restricted to callbacks, with all other API/console access local and no paid generation.
- **Planner prediction:** The preceding checkpoint required this scoped decision before connectivity work. Its authorization is now resolved, not a waiver of native authentication, privacy or verification.
- **Subagent claims:** Four locator and five analysis/research delegations identify the relevant rules, native callback paths, relative internal artifact signatures and the Cloudflare local metrics hostname-discovery mechanism. Documentation-writer-a terminates with provider 402, requesting 919636 maximum tokens versus 80000 affordable. Sequential documentation-writer-b also terminates with provider 402, requesting 128000 versus 58859 affordable. Neither produces a file.
- **Orchestrator finding:** The mandatory durable scoped directive cannot be handed off through either approved specialist. No alternate role or self-implementation is used to evade pair exhaustion. Further runtime implementation stops; a harness-token or credit adjustment requires its own operator decision.
- **Independently verified facts:** Chezmoi exits zero; Teams fast-forward sync is already up to date and the companion branch approval remains recorded. All 23 files in package `79568bfb27e6fbf67161059be3774a0ec7dccf815c2c705a2918f34fa9b2cbef` match the accepted baseline. Fourteen retained services are running. Actual companion runtime files were read and preserved; an analyzer's claim that those ignored files are absent is rejected. Native BE IDs are lowercase `img_` plus ULID, not numeric. No new directive, network, tunnel, provider metadata request or bucket request is applied.
- **Decision and impact:** Preserve the existing completed S3/provider configuration and record the new approval in this ledger while explicitly leaving its authoritative directive pending. Provider failures are task-local billing errors, not offline evidence permitting automatic routing bypass.
- **Next action:** Ask whether the operator authorizes correcting the Pi subagent output-token limit, or waits for provider credit/configuration repair, then resume from this checkpoint.

#### Checkpoint 2026-11-18: output-limit fix authorized; canonical deployment approval required

- **Event:** User explicitly authorizes correcting the Pi subagent output-token limit and then resuming the networking work.
- **Planner prediction:** Repair the provider-reservation blocker without changing selected models or application credentials.
- **Subagent claims:** Dotfiles codebase and trace locators confirm that managed model overrides omit output caps, that native model metadata can request very large ceilings, and that no documented local-only exception permits applying unmerged managed source.
- **Orchestrator finding:** Native Pi `models-configuration.md` supports `maxTokens` on per-model overrides. The five current OpenRouter overrides have routing settings but no output limit. The source is the clean, synchronized dotfiles `main` at `~/.local/share/chezmoi`; its AGENTS/CONTRIBUTING mandate publication/integration before real-home deployment. Fixing only the deployed copy would bypass managed source and be overwritten; applying unmerged source is explicitly prohibited.
- **Independently verified facts:** Chezmoi exits zero and dotfiles fast-forward sync is current. Dotfiles default/current branch both resolve to `main`. The managed non-secret `models.json`, native model/configuration references, package checks and current subagent model assignments were inspected. Dotfiles directive and expectation directories are verified absent. No model override, runtime, credential, extension, Git publication or live-home apply was changed.
- **Decision and impact:** A bounded output cap can address the reservation failure, but commit/push/merge of the managed correction requires explicit publication authorization. Preserve the already granted Pi and networking approvals; this is a new publication boundary, not a repeated configuration question.
- **Next action:** Ask permission to commit, push and merge only the dotfiles output-limit correction, then implement, verify and deploy through the canonical workflow.

#### Checkpoint 2026-11-18: Pi source fix prepared; publication and dependency gates remain

- **Event:** The authorized output-default correction is prepared in the managed dotfiles source, not applied to the live harness.
- **Planner prediction:** Bounded model metadata changes should preserve all model identities and application runtimes, then be deployed through the canonical accepted-source workflow.
- **Subagent claims:** A fails with provider 402 before edits; B adds five native output defaults and regression tests; C removes only task-generated Python bytecode. No agent publishes Git changes or applies live configuration.
- **Orchestrator finding:** Five existing OpenRouter overrides now have `maxTokens: 16384` in source, with every unrelated setting unchanged. A minimal scoped directive records the approved decision. The fix is a native per-response default and also affects direct use of those same models, not a reduced context window or a new provider.
- **Independently verified facts:** Dotfiles `npm run check` passes; 39 model tests pass again with 115/115 added/modified nonblank test lines covered under conservative V8 analysis. Quality-gate-a PASS applies to source preparation only, package `60257ca12dd963d4a8bf1b04d03ada8a9031103ea459e73329baf4d674f207a3`. All five live model overrides are still uncapped. Fourteen BE/Teams services remain running and untouched. No application provider key is reused for the harness.
- **Decision and impact:** Actual deployment remains blocked on publication authorization and the mandatory dependency preflight: fresh dotfiles Trivy report `10a90f1985a4da5f4446bf187535a7d6d8cacaad5f569e169cc26f9e8a928e0c` identifies five HIGH and one CRITICAL in canonical Browser Use MCP dependencies, with available fixes. These are not ignored; remediation is outside the output-only contract and needs an explicit decision. No dependency, CI policy, network or tunnel change is made.
- **Next action:** Ask one consolidated decision for bounded MCP dependency correction and canonical dotfiles commit/push/merge, then deploy and resume the already authorized connectivity work.

#### Checkpoint 2026-11-19: user cancels Pi changes; bounded restoration verified

- **Event:** User explicitly declines Pi modifications. This cancels the harness side task, not the previously accepted Envai and Teams configuration.
- **Planner prediction:** The proposed output-cap repair required further publication approval. It is withdrawn instead of published or expanded to dependency maintenance.
- **Subagent claims:** A separate primary backend cleanup restores only the three task-owned tracked dotfiles to `2a44266`, removes the task-owned cap directive, and removes the five rejected defaults from the live models file. No fallback is triggered by the cancellation.
- **Orchestrator finding:** During cancellation checks the live models file unexpectedly matches the prepared cap configuration, contrary to the earlier verified unchanged state. Its deployment mechanism is not established and is not attributed speculatively. The exact five-field task-owned difference is restored as well as the source, rather than repeating the stale claim that live state never changed.
- **Independently verified facts:** The three tracked files match their original Git bytes, the rejected directive is absent, dotfiles `git status` is clean, and live `models.json` matches the original source byte-for-byte with all five added defaults absent. Independent `npm run test:models` passes all 20 original tests with zero failures/skips. The accepted 23-file Teams runtime package remains unchanged and all 14 BE/Teams services remain running. No global sync, dependency update, commit, push, merge, application restart or credential change occurs.
- **Decision and impact:** Pi repair and associated MCP/publication work are canceled, not completed. Existing dependency findings remain unresolved and are not waived or marked fixed. The scoped rejection is recorded in `apps/control-plane/substrate/directives/infrastructure/DRC-local-image-collaudo-harness-boundary.md`, outside the untouched dotfiles repository. Restoring the accepted code baseline leaves no executable delta; coverage and implementation gates for this cancellation are N/A, with original regression tests and source equality as evidence.
- **Documentation validation:** Native directive schema/format and Markdown checks pass. Quality-gate-a PASS applies only to the scoped rejection record, SHA-256 `54af631f6135f70d013c67d650d12fe647e787ceb2463adc89b0cb831d5c4505`; it is not an approval of canceled implementation or unresolved dependency findings.
- **Next action:** Leave the harness and application state intact, respect the rejected scope, and do not claim the unfinished live image integration is ready.

#### Checkpoint 2026-11-19T09:28:03+01:00: application-only implementation resumed

- **Event:** User asks to finish the remaining image readiness work after rejecting Pi changes and receiving the application-specific prerequisite explanation.
- **Planner prediction:** The original local-only baseline is retained as history. Explicit later connectivity approval and the current app-only request authorize a bounded operational follow-up, not harness maintenance or automatic paid work.
- **Subagent claims:** Four locators and four analyzers identify native PHP SDK/control-plane callbacks, relative signed artifacts, read-only bucket checks and a minimal local provider hook for the signed BE callback. No Go/chat service is required. An analyzer statement that bucket-policy AccessDenied is harmless is not accepted: unknown remote privacy/versioning/lock state must remain a real-media readiness blocker.
- **Orchestrator finding:** Existing operational workflow is available. Extend only the existing minimal harness-boundary decision record to include the already authorized application scope, using the leader's permitted Markdown duty rather than rerouting a failed documentation delegation. No Pi change or substitute model is introduced. Treat actual application prerequisites separately from prior tooling failures.
- **Independently verified facts:** Teams remains at synchronized default `alpha`/`83979ec`; BE remains on the approved `feature/envaiteams-image-generation`/`f8f0917` with original work preserved. Fetch succeeds. All 14 retained services run and the 23-file package `79568bfb27e6fbf67161059be3774a0ec7dccf815c2c705a2918f34fa9b2cbef` matches. Dotfiles is clean. No global harness sync is performed under the explicit harness boundary. The ignored state baseline is recorded for this slice.
- **Decision and impact:** One operational writer owns the runtime profiles and focused tests. Keep internal SDK origin and local console/API access, preserve raw authenticated callback semantics, restrict temporary public ingress to exact callback POSTs and keep logs free of query secrets. Validate storage policy without modifying it. No application source, schema, dependency, data reset, commit/push or paid generation is authorized.
- **Next action:** Apply the bounded connectivity slice and independently verify it before claiming any live readiness.

#### Checkpoint 2026-11-19: application configuration verified; provider funding remains external

- **Event:** Application-only connectivity and one-model readiness are completed, while actual paid generation is not established.
- **Planner prediction:** Use isolated profiles, native SDK/control-plane behavior and authenticated callback transport; retain the Pi rejection and all original data.
- **Subagent claims:** A leaves useful partial work before a provider filter error; B completes connectivity; C corrects initial unsafe S3 absence handling and manual callback refresh. Later bounded corrections address valid security findings without changing product drivers or overriding a blocking reviewer.
- **Orchestrator finding:** Three Teams PHP services have outbound access. The digest-pinned temporary tunnel exposes the signed BE callback and Replicate only after native signing configuration is ready; Fal/BFL and unrelated API/console/artifact paths remain denied. Internal SDK origin and relative signed artifacts are unchanged. Callback apply closes and confirms gateway shutdown before every possible PHP refresh, then verifies actual consumer convergence and native readiness before reopening, including file-loss, false-success, partial failure and between-read secret edits. A brief callback pause during configuration apply is intentional; automatic restart policy is preserved.
- **Independently verified facts:** Current root Make passes 155 tests/1037 assertions at 874/984 full PHP lines (88.8%), 126 real fake-CLI cases, 17 HTTP checks and Pint. BE native callback and existing connection suites pass; curation passes 8 tests/101 assertions at 96.0%. Actual Contabo checks pass TLS/ACL/policy/versioning/object-lock checks. A tiny native encrypted fixture is written, read, decrypted and deleted under the configured managed prefix, with no new DB media row or Redis key. Real Replicate callbacks return unsigned/wrong 401 and valid unknown 200; BE signature/expiry checks and public route denials pass without logging signed URLs or keys. Sixteen requested services remain up; test containers are removed.
- **Model and credential evidence:** A guarded local-only Laravel seeder activates exactly `teams:openai/gpt-image-2`, preserving 47 other models, snapshot/provider/display metadata and indicative price `0.128000`. Strict typed enum-set validation accepts remote ordering without changing allowed values. The actual authorized in-process picker returns HTTP 200 and exactly one selectable model; this is not a browser-login claim. Read-only OpenAI model listing returns 200 and includes GPT Image 2. Native `assertChainReady` initially detects the missing Replicate signing configuration; its official read-only account endpoint supplies that key securely to one canonical private field, with all original values preserved. Only three PHP services receive it. Six importer tests pass with fully traced coverage 114/128 (89.1%). Main verifies configuration readiness for both native fallback candidates without submitting another image.
- **Quality and security:** Final `quality-gate-a` and `security-review-specialist-a` return PASS on all 47 final files, manifest `eaf45c7c0d36f612055059d04d56dde98c88a553e6d04aec713b60166456712c`, verified at both review boundaries. Earlier valid blocks concerning unauthenticated local provider routes, malformed/conditional S3 policy evidence and secret-refresh ordering are corrected, not waived. Fresh Trivy reports are Teams `29ac5c6f0a6947ac78b525f5ca4f705664d252953dd1ce1c5d477318b31692e7` and BE `bfa0d08fffe7ea77a61f21d05ab4bc4f7c5d9f1aa6e8a1e5b9ba0a9675f6a80a`, current 19 November DB and unchanged canonical dependencies. Published cache development locks and Mockery Sphinx documentation requirements are distinguished from installed application graphs; live BE inspection confirms none of the queried Python distributions. Lower-severity uncertainties remain disclosed; no OS/image clearance is claimed.
- **External blocker:** A failed operation is observed during final inspection, created at 12:29 CET and associated with the collaudo owner; its initiating origin has not been established. The OpenAI attempt records HTTP 429 and `credit_balance_exhausted`; the Replicate prediction is also failed. No automatic resubmission, history deletion, reassignment or fabricated zero cost is performed; unresolved accounting remains. Earlier zero-operation checks are historical, not the final database state.
- **Next action:** Verify API-provider funding with the operator before a new separately initiated real-image test. Pi/dotfiles remain unchanged and no Git publication occurs.

## Plan-variation ledger

### Variation V-001: retained runtime initialization is disabled

- **Baseline reference:** Phase 1 explicit fresh-instance migration and bootstrap.
- **Discovered evidence:** The requested database and credentials now exist; repeating creation is unnecessary and risks resetting operator changes.
- **Decision:** The final `local-init` only verifies the retained instance. It does not offer a reset or seed path. The original initial bootstrap occurred once against the new dedicated database.
- **Scope and downstream impact:** Only the ignored local makefile and guards. Safe restart preserves names, deletions, passwords and revocations.
- **Approval:** Consistent with the original no-reset/no-reseed contract; no new product behavior authorized.
- **Resolution:** Phase 1 checkpoint and executable lifecycle checks.

### Variation V-002: security recovery decision pending

- **Baseline reference:** Phase 3 compatible security corrections and user-approval gate for workflow changes.
- **Discovered evidence:** Automatic engine recovery bypasses the explicit Make database preflight, despite all explicit lifecycle tests passing.
- **Decision:** Preserve the existing automatic-recovery behavior and enforce identity inside native Laravel connection/reconnect and queue-loop paths. A manual-only workflow was not adopted; no security waiver was accepted.
- **Scope and downstream impact:** Ignored local provider/configuration, targeted regression tests and repeated independent verification and gates. A stale-cache bypass was separately corrected with a read-only nonexistent cache-path pin.
- **Approval:** No workflow or product-contract change was needed; corrections enforce the existing database-isolation requirement.
- **Resolution:** Final 13:00:39+01:00 checkpoint; quality and security PASS on the corrected snapshot.

### Variation V-003: user-supplied image-provider API keys

- **Baseline reference:** Original no-provider-credentials setup and follow-up handoff.
- **Discovered evidence:** User explicitly confirms entering supported provider credentials in the canonical private env file. Compose currently shadows those entries with empty literal values.
- **Decision:** Replace only the supported provider credential overrides with explicit canonical secret placeholders, sanitize inherited values, and verify configuration loading without sending upstream requests. Missing keys remain empty.
- **Scope and downstream impact:** Ignored runtime Compose, Make sanitization and focused test expectations. Preserve source, databases, core secrets, API project key, BE connection, private S3/encryption and closed network.
- **Approval:** User's confirmation after the explicit proposal to apply the filled file. No authorization to call providers, enable models, activate billing or expose public endpoints.
- **Resolution:** Completed by the provider-loading checkpoint and final quality/security PASS. Storage, auxiliary webhook data and public callbacks remain separate prerequisites.

### Variation V-004: user-supplied Contabo storage configuration

- **Baseline reference:** Original empty S3 credentials/bucket and the completed provider follow-up's next action.
- **Discovered evidence:** User supplied both credential fields and explicitly identified the Contabo endpoint and bucket. Metadata-only parsing confirms the input exists without changing original core secrets.
- **Decision:** Load the two secret variables only in the three PHP services, pin the non-secret endpoint/bucket/region/path-style settings in Compose, exclude inherited AWS credentials and force fake storage values in tests. Update the local storage configuration preflight to recognize this explicitly authorized private target.
- **Scope and downstream impact:** Ignored runtime Compose/Make/preflight guard and tests only. All previous database, tmpfs, verifier and encryption protections remain; remote privacy, versioning and object-lock validation is pending. No product, backend, frontend, dependency or schema change.
- **Approval:** User's storage details and confirmation authorize configuration loading. Internet egress, public callbacks, actual storage operations, model activation and paid generation remain separate approvals.
- **Resolution:** Configuration loading completed and accepted by the final Contabo checkpoint, including both independent PASS verdicts. Remote access, privacy/versioning/object-lock checks and callbacks remain blocked pending connectivity approval.

### Variation V-005: approved local connectivity awaiting executable handoff

- **Baseline reference:** Closed PHP network and the Contabo checkpoint's explicit connectivity question.
- **Discovered evidence:** User approves outbound access for the three PHP services and temporary callback-only HTTPS, retaining local-only other routes and no paid generation. Specialized research confirms native Teams and BE callback directions and internal relative artifact delivery.
- **Decision:** Accept only that scoped authorization. Record a dedicated, deduplicated local connectivity directive before implementation; do not weaken global media, signature, tenant, accounting or storage policies.
- **Scope and downstream impact:** Planned ignored connectivity configuration and local runtime hooks only, with a new scoped infrastructure directive. No product/schema/dependency/model activation or paid work authorized.
- **Approval:** User explicitly accepted the proposed connectivity scope. No authorization to modify Pi/harness configuration has yet been given.
- **Resolution:** Blocked before edits by documentation-writer-a and documentation-writer-b provider 402 failures. The current runtime and accepted manifests remain unchanged.

### Variation V-006: application readiness without harness maintenance

- **Baseline reference:** Original isolated offline runtime and V-005 connectivity approval.
- **Discovered evidence:** The user renews the request to finish the image prerequisites while retaining the explicit Pi rejection. Native Laravel and existing runtime configuration can support the connection without product or harness changes.
- **Decision:** Complete three-service Teams egress, read-only Contabo verification, callback-only temporary HTTPS and subsequent curated availability checks through ignored application profiles and native hooks. Keep internal artifact retrieval and existing authentication unchanged.
- **Scope and downstream impact:** Teams ignored runtime, companion BE ignored callback bootstrap/profile/tests when required, the minimal existing decision record, and independent evidence/gates. No Go/chat, product dependency, schema or harness work.
- **Approval:** Existing explicit networking/callback approval and the current application-only completion request. Paid generation and policy-changing storage operations remain excluded.
- **Resolution:** In progress; no live connectivity result claimed before verification.

### Variation V-007: guarded model curation and complete native fallback readiness

- **Baseline reference:** V-006 curated availability and the original exclusion of automatic paid probes and broad activation.
- **Discovered evidence:** All 34 imported Teams profiles were inactive and invalid without capabilities; native GPT Image 2 supports a bounded canonical profile, and native admission validates the complete OpenAI/Replicate fallback chain.
- **Decision:** Use one reviewed local-only Laravel seeder, explicit persistent field/capability overrides and native indicative pricing. Compare enums by identical typed members while retaining original order. Retrieve only Replicate's missing signing configuration through its official read-only account endpoint, then expose its path only behind native HMAC and fail-closed refresh.
- **Scope and downstream impact:** Ignored curation/runtime helpers, one existing catalog row, one new canonical private signing field and focused tests. No product source/schema/dependency change, routing override, wallet reset, Pi maintenance or Git publication.
- **Approval:** Renewed application-only completion includes non-paid model availability and storage verification, not credit purchase or an automatic paid generation.
- **Resolution:** Source and configured readiness pass final gates. The real-generation outcome remains blocked on observed provider-account failures and a separately initiated test.

## Closure evidence

### Final outcome

Completed the isolated local Teams API and console, verified owner login and project editing, and handed off one explicit project and native 30-day project API key in private files. Seven services remain running at `http://127.0.0.1:8121`. Automatic restarts are retained. Existing application data and credentials were preserved.

### Quality and security evidence

- Final full runtime package: `tmp/teams-local-api-20261118/evidence/runtime/cache-correction/cache-correction-owned.sha256`, SHA-256 `21fb0679b447270fa9b3b947e8308ecddd73281a7397a7c4e46ddca9fa718082`.
- Final independent deterministic run: `evidence/runtime/cache-correction/independent.log`; 41 tests/433 assertions, 44 Make checks, 17 live checks, Pint and 88.1% complete runtime PHP line coverage.
- Independent upstream auth: `evidence/runtime/security-correction/independent-upstream.log`; 67 tests/241 assertions. Final developer additional HTTP-auth suite: 117 tests/873 assertions, recorded only as a developer claim.
- Unchanged console independent evidence: `evidence/console-patch/independent-checks-final.log` and `evidence/console-independent/build-e2e.log`; 2272 unit tests, 97.05% line coverage, production build and 226 browser tests.
- Final review mode: strict read-only implementation-delta quality judgment and critical threat-model-informed security review. Both final verdicts PASS; earlier blocking findings corrected and retained in this ledger.
- Final documentation checks: Markdown lint passed with MD013 and MD024 disabled for contextual line length and the reused operation record's historical repeated section names; heading structure, fences, private-value absence, relative link targets and `git diff --check` also passed. No documentation-only implementation gate was run.
- Dependency evidence and limitations: final `evidence/tooling/trivy-fs-corrected.json`, current DB, all canonical dependency hashes unchanged; no image OS or secret-scan assertion. Lower-severity uncertainty is disclosed, not reclassified as fixed.

### Contabo follow-up evidence

- Runtime manifest: `tmp/teams-local-api-20261118/evidence/s3-20261118/runtime-final.sha256`, SHA-256 `a01f6934a4c5d815994315e5ab70cc4e30c633ef119ab7d814949a0c167681c5`.
- Reviewed runtime-plus-operational-audit package: `evidence/s3-20261118/reviewed-final.sha256`, SHA-256 `79568bfb27e6fbf67161059be3774a0ec7dccf815c2c705a2918f34fa9b2cbef`; quality and security PASS with matching boundaries.
- Independent results: `leader-checks.log` and `leader-audits.log`; 47 tests/688 assertions, 77 Make cases, 17 HTTP checks, Pint 14 files, 88.2% complete runtime PHP coverage and sanitized actual-configuration/isolation probes.
- Fresh dependency report: `evidence/s3-20261118/trivy-fs.json`, SHA-256 `90177d54a8965714c9f0d5791005f4e7c7808fd2dd84c2060cf751b2638d4407`; six canonical dependency hashes unchanged, no image OS assertion and lower-severity uncertainties retained.
- Limitation: configuration loading does not establish real Contabo access, private policy, disabled bucket versioning/object lock, valid provider accounts, working public callbacks or a complete image generation.

### Operation record

Reused [the existing local-stack operation record](../operations/2026-11-04-local-stack-startup.md), appending the dated dedicated-instance handoff rather than creating a competing startup history.
