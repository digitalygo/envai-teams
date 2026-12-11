---
status: completed
created_at: 2026-11-02
updated_at: 2026-11-03
files_edited:
  - tmp/retrieval-terra-pilot-20261102/core.py
  - tmp/retrieval-terra-pilot-20261102/events.py
  - tmp/retrieval-terra-pilot-20261102/runner.py
  - tmp/retrieval-terra-pilot-20261102/storage.py
  - tmp/retrieval-terra-pilot-20261102/transport.py
  - tmp/retrieval-terra-pilot-20261102/cli.py
  - tmp/retrieval-terra-pilot-20261102-attempt2/attempt.py
  - tmp/retrieval-terra-pilot-20261102-attempt2/attempt_cli.py
  - tmp/retrieval-terra-pilot-20261102-attempt2/test_attempt.py
  - tmp/retrieval-terra-pilot-20261102-attempt2/local-check.mk
  - tmp/retrieval-terra-pilot-20261102-attempt2/scored-report.md
  - tmp/retrieval-terra-pilot-20261102-promptfix/promptfix.py
  - tmp/retrieval-terra-pilot-20261102-promptfix/promptfix_cli.py
  - tmp/retrieval-terra-pilot-20261102-promptfix/test_promptfix.py
  - tmp/retrieval-terra-pilot-20261102-promptfix/promptfix-check.mk
  - tmp/retrieval-terra-pilot-20261102-promptfix/scored-report.md
  - substrate/traces/plans/2026-11-02-terra-retrieval-ten-question-pilot.md
rationale:
  - Create a separately requested read-only product team with explicit Terra models.
  - Evaluate ten native retrieval questions against independently verified source evidence.
  - Preserve the launcher-canceled paid attempt and its incomplete cost separately.
  - Apply the separately approved prompt-only correction and verify two targeted retries without rewriting the original benchmark.
supporting_docs:
  - substrate/traces/plans/2026-11-02-terra-retrieval-ten-question-pilot.md
  - docs/agent-team-protocol.md
  - apps/execution-plane/internal/orchestrator/skills/read_wiki.md
  - tmp/retrieval-terra-pilot-20261102-attempt2/scored-report.md
  - tmp/retrieval-terra-pilot-20261102-attempt2/report.json
  - tmp/retrieval-terra-pilot-20261102-attempt2/integrity-report.json
  - tmp/retrieval-terra-pilot-20261102-promptfix/report.json
  - tmp/retrieval-terra-pilot-20261102-promptfix/scored-report.md
---

# Terra retrieval pilot

## Summary of changes

Created one owner-scoped retrieval team with a primary orchestrator and one
read-only researcher, both explicitly assigned `openai/gpt-6.1-terra`, through
native API configuration. After a separately approved replacement of a
launcher-canceled attempt, executed ten questions in ten fresh chats and
independently assessed their actual RAW evidence and final answers.

All ten turns completed technically. Eight outcomes are correct and grounded;
two are unjustified abstentions caused by the team prompt's model-identity
self-verification instruction, not an observed model mismatch. This is an
experiment outcome, not a claim that every benchmark question passed.

## Technical reasoning

The root delegates retrieval to its read-permitted child. The team permits
list/read/stat only, without wiki/skill writes, web, execution or client tools.
The ten-question oracle is frozen separately from public question payloads;
only questions reach the product team. Full private ATP capture correlates
source reads with answers, while current root-completion projections establish
provider costs without double-counting tool or child snapshots.

The original observer mistook the configured child membership role for an
unexpected agent and canceled the first attempt before any RAW read. The
observer correction validates the exact configured role, instance and parent
chain. The user's subsequent explicit approval authorizes a fresh ten-question
series, not resetting or replaying the old paid message. A narrow adapter
reuses the existing team, forbids agent/team creation and accounts for the
historical incomplete cost separately.

Q06 and Q08 pass a self-identification requirement to a model that cannot read
its effective provider identifier from its tools. Both refuse despite ATP and
canonical completion metadata confirming Terra. Q08 also describes no document
inspection despite one recorded RAW read. The recommended follow-up is to keep
model verification in runtime/client metadata checks rather than LLM prompts.
No such prompt change or further paid retry is included in this operation.

## Impact assessment

The existing workspace retains 1,061 RAW references, 266 categories and catalog
revision 2122. All fourteen final integrity checks pass: old resources,
selected model, defaults, catalog and source references remain unchanged.
The new team and its test chats remain available. There was no production
code, schema, deployment, credential, global model, upload, OCR, ingestion or
corpus mutation, and no commit or push.

The new ten-question cohort has complete provider consumption of
USD `0.527707850000`. The earlier canceled scope remains separate with known
USD `0.003055000000` and one unpriced invocation; no complete cumulative total
is asserted. All native mutation intents have one attempt. The original
39 data artifacts and reviewed helper files remain byte-identical.

The pilot measures this configured team on ten specific questions and seven
target documents. It is not a statistical accuracy estimate over the entire
corpus, and the two abstentions do not establish that their facts are
unrecoverable. Private details remain in the ignored directory, mode 0700,
with data files mode 0600; no source passages are stored in this trace.

## Validation steps

- The parent inspected source, tests, actual native resource readbacks, live
  event evidence, all ten answers, and current canonical completion metadata.
- The reviewed base helper passes 119 offline tests with 90% branch-aware
  coverage and actual native custom-role event replay. Package digest:
  `073ac780ceb099d86c9f11e848763fbf3333d36882baee6cbcfafdf1d15502aa`.
- The fresh adapter passes those upstream tests and 28 additional tests with
  98% new branch-aware coverage. Its ten-file package digest is
  `e0788e99916fd987e2a3443d3a084d2be76211e100130a0964f4d0d867543ba8`.
- Independent quality-b and focused security-a return PASS for both reviewed
  packages before live use. These verdicts validate the helper, not semantic
  retrieval accuracy.
- Native execution confirms ten distinct fresh chats and root turns, all
  twenty agent instances on Terra, complete current costs and no extra
  cancellation or agent/team creation in the replacement series.
- Manual scoring verifies all required complete RAW reads and normalized
  source passages for the eight positive outcomes, both scoped negative
  answers, and the precise delegation/abstention evidence for the other two.
- Generated report prose has tests and coverage N/A; structural Markdown,
  private modes, exact decimal sums, source checks, links and collateral
  verification close the task. No ephemeral test servers remain.

The [completed living plan](../plans/2026-11-02-terra-retrieval-ten-question-pilot.md)
retains the immutable baseline, rejected subagent claims, explicit approval,
corrections, independent gates and closure evidence. The
[private scored report](../../../tmp/retrieval-terra-pilot-20261102-attempt2/scored-report.md)
contains per-question outcomes; the
[technical report](../../../tmp/retrieval-terra-pilot-20261102-attempt2/report.json)
retains native observations without automatic semantic grading.

## Update 2026-11-03: prompt-only correction and targeted retries

### Summary of changes

The user explicitly requested removing the problematic instruction and retrying.
One native owner-scoped PUT removed only the exact terminal self-model-check
sentence from the primary agent. GET readback confirms every other target
field is unchanged except its update timestamp; the reader prompt is unchanged.
Both agents remain explicit Terra with the same read-only permissions.

Only Q06 and Q08 were retried, each in a fresh chat with one message. Both
produce correct grounded answers. Q06 reads its complete required RAW; Q08
reads both required RAWs. Actual delegated tasks no longer ask the model to
verify its own identity. External runtime/client model checks remain active.

### Technical reasoning

The new local helper allows only an exact one-agent, one-field, derived-value
PUT, preceded by a durable one-attempt intent. Uncertain updates reconcile
with GET and cannot repeat the PUT. Partial single-field updates are confirmed
against the actual request rule, action, owner policy and endpoint tests.
The retest retains the original question/oracle text, excludes all historical
chats and accounts for the new provider scope separately.

A pre-live scorer correction accepts either supported source identifier,
never a missing or conflicting one. Independent review initially requested
comparing the canonical checksum with projected model text; the reviewer
withdrew that finding after the explicit projection contract established that
the two digests can legitimately differ. No invalid comparison or visual-data
storage change was introduced to make a gate pass.

### Impact assessment

The two new root scopes are fully priced: USD `0.110062250000`, with zero
pending invocations. Prior completed-cohort and canceled-attempt costs remain
separate and all previous code/data artifacts are byte-preserved. The original
full pilot remains recorded at eight correct outcomes and two abstentions;
the two post-correction successes do not constitute a fresh ten-case benchmark.

All target, permission, model/default, source/catalog and current-runtime
checks pass. Two flags comparing the full catalog with the older expected
snapshot remain false because unrelated models changed through normal
background sync. Those signals remain visible, not described as all-green.
Corpus remains 1,061 RAWs, 266 categories, revision 2122. No team/agent creation,
source write, OCR, upload, deployment, global model change or publication ran.

### Validation steps

The parent inspected all new source, tests and frozen inputs, ran the root
Make target with 119 base, 28 adapter and 40 promptfix tests passing, and
confirmed 91% branch-aware delta coverage. Independent quality-b and focused
security-a PASS bind package
`54c6607c5fb34ae68ac819f8d453b5ac39a87e7aa92295bcc2f3d51586809001`.
The parent independently read both actual final answers, reconstructed their
three complete RAW reads and checked the reference passages, citations,
models, one-field PUT proof, finite intents, old artifact hashes and exact
current Decimal cost sum. No extra paid retry or model judge ran.

The [private targeted-retry report](../../../tmp/retrieval-terra-pilot-20261102-promptfix/scored-report.md)
records these results and boundaries. Generated prose has tests/coverage N/A;
static structure, privacy, link and diff checks close the follow-up.
