---
status: completed
created_at: 2026-10-06
updated_at: 2026-10-20
baseline_commit: 56f24326d1852cec85d29f02bb29229601d0a173
files_edited:
  - apps/execution-plane/internal/openrouter/policy.go
  - apps/execution-plane/internal/openrouter/policy_test.go
  - apps/execution-plane/internal/orchestrator/openrouter.go
  - apps/execution-plane/internal/orchestrator/openrouter_policy_test.go
  - apps/execution-plane/internal/orchestrator/openrouter_trusted_providers_e2e_test.go
  - apps/execution-plane/internal/lab/provider/openrouter.go
  - apps/execution-plane/internal/lab/provider/provider.go
  - apps/execution-plane/internal/lab/provider/provider_test.go
  - apps/execution-plane/internal/lab/provider/policy_http_test.go
  - apps/execution-plane/internal/lab/provider_policy_retry_test.go
  - apps/execution-plane/internal/lab/config/config.go
  - apps/execution-plane/internal/lab/runtime.go
  - apps/execution-plane/README.md
  - docs/envai-aaas-subagent-lab.md
  - apps/execution-plane/internal/decisions/scaledown_test.go
  - apps/execution-plane/internal/wiki/classifier_scaledown_test.go
  - apps/execution-plane/internal/orchestrator/summary_test.go
  - apps/execution-plane/docs/scaledown-classifier-validation.md
  - docs/self-hosting/troubleshooting.md
  - docs/self-hosting/upgrades.md
rationale:
  - Restrict every OpenRouter inference request to one reviewed provider-level trust ceiling without changing selected models or inference parameters.
  - Keep recovery within eligible approved providers and preserve narrower existing lab routing preferences.
  - Admit the explicitly user-approved ScaleDown provider without changing model selection, narrower policies or the prior 36 trusted providers.
supporting_docs:
  - https://openrouter.ai/docs/guides/routing/provider-selection.md
  - https://openrouter.ai/docs/guides/features/service-tiers.md
  - https://openrouter.ai/api/v1/providers
  - https://openrouter.ai/api/v1/models
  - https://platform.claude.com/docs/en/build-with-claude/claude-platform-on-aws
  - substrate/traces/operations/2026-08-12-fifty-orchestrator-load-validation.md
  - substrate/traces/operations/2026-09-24-openrouter-model-catalog-sync.md
  - substrate/traces/research/2026-09-30-chat-compaction-review.md
  - substrate/traces/plans/2026-10-20-ocr-corpus-and-summary-diagnostics.md
  - substrate/traces/operations/2026-10-19-single-document-decisions-classification.md
  - https://openrouter.ai/scaledown/classify-1
---

# OpenRouter trusted-provider inference policy

## Summary of changes

Every production and lab OpenRouter inference request now serializes the same built-in `provider.only` allowlist. Production and default lab requests explicitly enable fallback within this list; existing narrower lab order and fallback settings remain intact. No environment variable, caller option, model-specific configuration or unrestricted recovery path can replace the global list.

The approved task branch is `feat/openrouter-trusted-providers`, with publication restricted to a pull request against `alpha`. The local reflog verifies `git pull --ff-only` on `alpha` at 10:23:32 before branch creation at 10:24:00. The initial baseline and the pre-publication `git fetch origin --prune` both resolve `origin/alpha` to `56f24326d1852cec85d29f02bb29229601d0a173`, so no upstream integration was necessary. No merge, deployment, service restart or database migration was performed.

## Technical reasoning

### Inclusion criteria and research method

Research used public, unauthenticated OpenRouter metadata on 2026-10-06, after checking the local date. The orchestrator independently checked the [provider registry](https://openrouter.ai/api/v1/providers), [model catalog](https://openrouter.ai/api/v1/models) and at least one currently listed self-authored model endpoint for every included creator-operated slug. Registry names establish the serving operator; model authors alone do not establish an inference provider. Canonical routing slugs come from registry `slug` and endpoint `tag`, not marketing names, SDK enum casing or model-owner prefixes.

The list contains 34 creator-operated routing slugs and the two explicitly approved managed-cloud channels, `azure` and `google-vertex`. It is a verified initial list, not automatic approval for future providers.

`claude-on-aws` is included as an Anthropic-operated first-party channel. [Anthropic's platform documentation](https://platform.claude.com/docs/en/build-with-claude/claude-platform-on-aws) explicitly distinguishes its Anthropic-managed inference stack from AWS-operated Amazon Bedrock. AWS authentication and billing do not make this an additional AWS-operated hosting exception. Distinct routing slugs are not deduplicated by corporate operator.

Some approved creators also host other creators' models. Examples include Alibaba, Mistral, Cohere, Reka, Morph, Relace and Inference.net. This is a provider-level operator trust policy, not a model-to-original-creator affinity rule; admitting a provider admits its eligible endpoints for any requested model.

### Verified allowlist

The table is the exact initial 36-slug list. Each link is a public model-endpoint metadata source checked independently during this task. Suffixes illustrate observed endpoints, not additional entries in the allowlist.

| Routing slug | Operator or channel | Verified model endpoint | Observed tag |
| --- | --- | --- | --- |
| `aion-labs` | AionLabs | [Aion 3.5 Mini](https://openrouter.ai/api/v1/models/aion-labs/aion-3.5-mini/endpoints) | `aion-labs` |
| `alibaba` | Alibaba, Qwen creator | [Qwen3.8 Max Prime](https://openrouter.ai/api/v1/models/qwen/qwen3.8-max-prime/endpoints) | `alibaba` |
| `anthropic` | Anthropic | [Claude Sonnet 5.5](https://openrouter.ai/api/v1/models/anthropic/claude-sonnet-5.5/endpoints) | `anthropic` |
| `arcee-ai` | Arcee AI | [Trinity Large Thinking](https://openrouter.ai/api/v1/models/arcee-ai/trinity-large-thinking/endpoints) | `arcee-ai` |
| `azure` | Microsoft Azure, approved cloud | [OpenAI GPT-5](https://openrouter.ai/api/v1/models/openai/gpt-5/endpoints) | `azure`, `azure/swedencentral` |
| `claude-on-aws` | Anthropic-operated Claude Platform on AWS | [Claude Opus 5](https://openrouter.ai/api/v1/models/anthropic/claude-opus-5/endpoints) | `claude-on-aws` |
| `cohere` | Cohere | [Command A+](https://openrouter.ai/api/v1/models/cohere/command-a-plus/endpoints) | `cohere` |
| `deepseek` | DeepSeek | [DeepSeek V4.1 Flash](https://openrouter.ai/api/v1/models/deepseek/deepseek-v4.1-flash/endpoints) | `deepseek` |
| `google-ai-studio` | Google's direct Gemini API channel | [Gemini 3.8 Flash](https://openrouter.ai/api/v1/models/google/gemini-3.8-flash/endpoints) | `google-ai-studio` |
| `google-vertex` | Google Vertex AI, approved cloud | [Gemini 3.8 Flash](https://openrouter.ai/api/v1/models/google/gemini-3.8-flash/endpoints) | `google-vertex/global` |
| `inception` | Inception | [Mercury 2.5](https://openrouter.ai/api/v1/models/inception/mercury-2.5/endpoints) | `inception` |
| `inference-net` | Inference.net | [Schematron V2 Turbo](https://openrouter.ai/api/v1/models/inference-net/schematron-v2-turbo/endpoints) | `inference-net` |
| `liquid` | Liquid AI | [LFM2.5-2.6B](https://openrouter.ai/api/v1/models/liquid/lfm-2.5-2.6b:free/endpoints) | `liquid/fp8` |
| `meta` | Meta | [Muse Spark 1.3](https://openrouter.ai/api/v1/models/meta/muse-spark-1.3/endpoints) | `meta` |
| `minimax` | MiniMax | [MiniMax M3](https://openrouter.ai/api/v1/models/minimax/minimax-m3/endpoints) | `minimax/fp8` |
| `mistral` | Mistral AI | [Mistral Medium 3.5](https://openrouter.ai/api/v1/models/mistralai/mistral-medium-3-5/endpoints) | `mistral`, `mistral/eu`, `mistral/zdr` |
| `moonshotai` | Moonshot AI | [Kimi K3](https://openrouter.ai/api/v1/models/moonshotai/kimi-k3/endpoints) | `moonshotai/mxfp4` |
| `morph` | Morph | [Morph V3 Large](https://openrouter.ai/api/v1/models/morph/morph-v3-large/endpoints) | `morph/fp8` |
| `nex-agi` | Nex AGI | [Nex-N2.5-Pro](https://openrouter.ai/api/v1/models/nex-agi/nex-n2.5-pro/endpoints) | `nex-agi/fp8` |
| `nvidia` | NVIDIA | [Nemotron 3.5 Content Safety](https://openrouter.ai/api/v1/models/nvidia/nemotron-3.5-content-safety:free/endpoints) | `nvidia` |
| `openai` | OpenAI | [GPT-5](https://openrouter.ai/api/v1/models/openai/gpt-5/endpoints) | `openai/default` |
| `perceptron` | Perceptron | [Perceptron Mk1.5](https://openrouter.ai/api/v1/models/perceptron/perceptron-mk1.5/endpoints) | `perceptron` |
| `perplexity` | Perplexity | [Sonar Pro Search](https://openrouter.ai/api/v1/models/perplexity/sonar-pro-search/endpoints) | `perplexity` |
| `poolside` | Poolside | [Laguna S 2.1](https://openrouter.ai/api/v1/models/poolside/laguna-s-2.1/endpoints) | `poolside/fp4` |
| `reka` | Reka | [Reka Flash 3](https://openrouter.ai/api/v1/models/rekaai/reka-flash-3/endpoints) | `reka` |
| `relace` | Relace | [Relace Apply 3](https://openrouter.ai/api/v1/models/relace/relace-apply-3/endpoints) | `relace/fp8` |
| `sakana` | Sakana AI | [Sakana Namazu](https://openrouter.ai/api/v1/models/sakana/sakana-namazu/endpoints) | `sakana` |
| `seed` | ByteDance Seed | [Seed 2.1 Turbo](https://openrouter.ai/api/v1/models/bytedance-seed/seed-2-1-turbo/endpoints) | `seed/fp8` |
| `stepfun` | StepFun | [Step 3.7 Flash](https://openrouter.ai/api/v1/models/stepfun/step-3.7-flash/endpoints) | `stepfun/fp8` |
| `tencent` | Tencent | [Hy4 preview](https://openrouter.ai/api/v1/models/tencent/hy4-preview/endpoints) | `tencent/fp8` |
| `thinkingmachines` | Thinking Machines Lab | [Inkling](https://openrouter.ai/api/v1/models/thinkingmachines/inkling:free/endpoints) | `thinkingmachines/nvfp4` |
| `unbiased` | Unbiased | [Pareto 26.10 Preview](https://openrouter.ai/api/v1/models/unbiased/pareto-26.10-preview/endpoints) | `unbiased` |
| `upstage` | Upstage | [Solar Pro 4](https://openrouter.ai/api/v1/models/upstage/solar-pro4/endpoints) | `upstage`, `upstage/zdr` |
| `xai` | xAI | [Grok 4.7](https://openrouter.ai/api/v1/models/x-ai/grok-4.7/endpoints) | `xai`, `xai/zdr`, `xai/zdr/us` |
| `xiaomi` | Xiaomi | [MiMo-V2.6-Pro](https://openrouter.ai/api/v1/models/xiaomi/mimo-v2.6-pro/endpoints) | `xiaomi/fp8` |
| `z-ai` | Z.AI | [GLM 5.3](https://openrouter.ai/api/v1/models/z-ai/glm-5.3/endpoints) | `z-ai/fp8` |

Provider and author spelling differ: `x-ai` maps to `xai`, `mistralai` to `mistral`, `qwen` to `alibaba`, `bytedance-seed` to `seed`, and `rekaai` to `reka`. Tencent has a verified direct endpoint; no guessed `tencent-cloud` slug is needed.

### Exclusions and approval candidates

Together, Fireworks, DeepInfra, Chutes and other independent hosting providers remain excluded. Fireworks now has its own [Ember-1 model endpoint](https://openrouter.ai/api/v1/models/fireworks/ember-1/endpoints), but the task explicitly excludes the Fireworks hosting class; model authorship does not override that instruction. Any reconsideration requires explicit approval.

Amazon Bedrock is an AWS-operated managed-cloud channel beyond the two approved exceptions. Its own [Amazon Nova 2 Lite endpoint](https://openrouter.ai/api/v1/models/amazon/nova-2-lite-v1/endpoints) exists, but does not authorize admitting the broader Bedrock provider. Bedrock, Fireworks and Baidu Qianfan are reported as deferred hosting-channel candidates, not added to the list.

[Baidu ERNIE's listed endpoint](https://openrouter.ai/api/v1/models/baidu/ernie-4.5-vl-424b-a47b/endpoints) is Novita, not the registered Baidu provider. Other catalog authors without a verified direct creator-operated OpenRouter endpoint include Microsoft Phi, IBM Granite, Writer, inclusionAI, Meituan, Kwaipilot and community publishers such as Nous Research. Meta's `meta` channel serves Muse, not a blanket first-party route for `meta-llama` models. The ByteDance `seed` channel does not make legacy UI-TARS endpoints first-party. Registry-only candidates such as AI21, Inflection, Cosine and `amazon-nova` do not gain approval merely because their slug exists. Media-only creators are outside the currently implemented OpenRouter chat-client scope.

### Wire semantics and shared construction

The [official provider-routing documentation](https://openrouter.ai/docs/guides/routing/provider-selection.md) defines `only` as the allowed provider set for the request. `order` is preference, not the exclusion boundary. Both account-wide restrictions and request `only` apply: the account allowance is an outer ceiling, and the request list narrows within it. An empty eligible intersection fails with HTTP 404; broader account preferences cannot widen this request's allowlist.

Base slugs match the provider's regions and ordinary endpoint variants. [Service tiers](https://openrouter.ai/docs/guides/features/service-tiers.md) require explicit `service_tier` or tier-suffixed slugs; base slugs do not opt into flex or priority tiers. This feature adds neither. Observed FP8/FP4/MXFP4 variants do not imply a precision guarantee, and no new quantization filter was added.

The shared package returns fresh copies of its private fixed list and fallback value on every request. There is no configurable absent, invalid or empty global policy state. Nil or empty caller routing options still emit the built-in policy. Maintaining membership requires a reviewed source change.

The lab preserves existing `Order` values exactly, including excluded entries, and copies the slice. `only` remains the ceiling. Explicit `AllowFallbacks=false` preserves the narrower order restriction rather than removing the preference and widening eligibility. A non-nil caller `Provider` with nil `AllowFallbacks` still maps to false; nil `Provider` now emits explicit true plus the global list. The lab runtime's existing fallback-setting propagation when order is nonempty is unchanged.

## Impact assessment

The inference audit found two independent HTTP clients and two builders:

- Production `internal/orchestrator/openrouter.go`: `Chat` and `ChatStream` serialize `buildWireChatRequest`. Parent `loop.go`, child `child.go` and non-streaming summarization `compact.go` all reuse `rt.provider`.
- Lab `internal/lab/provider/openrouter.go`: `Chat` serializes `buildWireRequest`. Lab parent and child inference, `subagent-lab`, `subagent-lab-load`, client retries and runtime retries all reach that builder.

Metadata-only GETs remain separate: lab `/models` and Laravel `OpenRouterModelCatalogClient` `/models/user`. The control plane has no OpenRouter inference POST. Its independent image-generation providers are not OpenRouter calls and are unchanged.

Models are not hidden from the catalog. A visible model can become unavailable if no approved provider serves it; the existing bounded, redacted provider error propagates without substituting a host or model. Provider trust does not establish model quality, quantization fidelity, cache-hit rate or a performance guarantee. Existing tool fields, streaming usage options, cancellation, accounting, auth, persistence and team/model resolution are unchanged.

The prior [lab load-validation operation](2026-08-12-fifty-orchestrator-load-validation.md) remains historical evidence for optional provider preference, not proof of this new global exclusion policy. [Catalog synchronization](2026-09-24-openrouter-model-catalog-sync.md) remains metadata-only. The [compaction investigation](../research/2026-09-30-chat-compaction-review.md) explains the existing summary path; unrelated compaction defects were not addressed here.

## Validation steps

The orchestrator independently inspected the diffs and new files, checked the complete inference inventory, read repository standards and applicable nested directives/expectations, and ran the deterministic pass before judgment review. Relevant DRCs cover the control/execution split, auth/accounting, team orchestration and chat/streaming; relevant EXPs cover explicit team binding and continuous chat history. Their existing API and lifecycle behavior is preserved.

| Check | Actual result |
| --- | --- |
| Root `make test-go`, `-count=1 -coverprofile=/verification/coverage.out -covermode=atomic` | All packages passed using the repository dev image, Go 1.26.6, rootless Podman, loopback-only network and no provider credentials |
| Root `make test-go`, native toolchain override, `-race -count=1` | All packages passed on Go 1.27.1 |
| Root `make go ARGS='vet ./...'` and `ARGS='build ./...'` | Passed on the pinned dev image |
| Root `make test-go-live-compile` | Live-tag suite compiled without executing live inference |
| Root `make go`, native override, `run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.13.2 run ./...` | Passed, zero issues; includes staticcheck |
| Same linter, `fmt --no-config --enable gofmt --enable goimports --diff ./...` | No formatting/import diff |
| `gofmt -l` and `git diff --check` | Clean |
| Executable delta coverage | 18 of 18 statements covered, 100%, across eight Go coverage blocks intersecting modified/new production lines |
| Function coverage | `TrustedProviders`, `Policy`, `buildWireRequest`, `buildWireChatRequest`: 100% each |
| Hybrid quality judgment | PASS |
| Focused implementation-delta security review | PASS, reaffirmed after baseline vulnerability attribution |
| Laravel tests and documentation coverage | N/A: no control-plane or PHP changes; Markdown is non-executable |

The Podman Make overrides retained the repository `gateway-dev` image and bind mounts, using `--userns=keep-id`, the host UID/GID, `/src`, read-only `/packages/contracts`, an external `/verification` evidence directory, `GOCACHE=/tmp/gocache`, and `--network=none`. The native Make shim only executes the Go command from `apps/execution-plane`; it does not change repository configuration. No tests were weakened, skipped or removed. The former lab assertion that the provider field is absent was replaced with the stronger mandatory-policy assertion while keeping existing order and fallback checks.

### Regression evidence

- Shared-policy tests pin the exact list, slug syntax, sorted uniqueness, excluded hosts, mandatory wire keys and independent slices/fallback pointers.
- Real-client local HTTP tests inspect the serialized `Chat`, `ChatStream` and lab request bodies, including nil/empty caller routing, explicit true/false, existing nil-fallback semantics and preserved inference fields.
- A real-client `ExecuteTurn` test drives streaming parent delegation, streaming child and parent synthesis with distinct selected models and aggregated usage. Another drives a non-stream summary followed by the streaming parent.
- Provider-unavailable HTTP 404 tests prove a single restricted attempt, bounded/redacted error propagation, unchanged model/team and failed terminal semantics without default-model substitution.
- Lab client retries on HTTP 503/429 reuse byte-identical restricted payloads; runtime retries after protocol failure, 503 and 429 rebuild restricted payloads and preserve audit/usage/cost accounting. Permanent 404 is not retried.
- A metadata test proves `/models` remains a bodyless GET.

These tests exercise the real local application/client HTTP path against controlled endpoints. They prove outbound payloads and local recovery behavior, not OpenRouter's upstream routing algorithm. Only public metadata and documentation were fetched upstream; no paid completion or spending benchmark was authorized or performed.

### Pre-existing dependency findings

`govulncheck@latest ./...` reports two reachable dependency vulnerabilities on both this branch and a detached worktree at the exact baseline:

- [GO-2026-6278](https://pkg.go.dev/vuln/GO-2026-6278): `github.com/gorilla/websocket` v1.5.0; scanner lists v1.5.3 as the fix.
- [GO-2026-5004](https://pkg.go.dev/vuln/GO-2026-5004): `github.com/jackc/pgx/v5` v5.9.0; scanner lists v5.9.2 as the fix.

Both scans failed with the same findings and symbol paths; only the OpenRouter source-line offset changed. No dependency manifest or vulnerable call changed. These are out-of-scope signals, not a clean vulnerability-scan claim; remediation belongs in a separate dependency task. They did not block the scoped quality/security verdicts under the repository's delta rule.

Local evidence remains in `/tmp/envai-openrouter-verification/`, including suite/race/lint/format logs, `coverage.out`, function coverage and both vulnerability scans. These transient artifacts are not committed. The detached baseline worktree, test containers, task-created cache volumes, networks and dev image were removed; no ephemeral server or container remains running. Generic pre-existing image caches were preserved.

## Update 2026-10-20: ScaleDown added to the shared trust list

### Summary and reasoning

The user explicitly approved canonical provider slug `scaledown` for the shared OpenRouter trust boundary. The current list has 37 sorted, unique entries, retaining all initial 36 providers. The historical table above remains the exact initial selection, not a rewritten account of the current list. Provider admission does not establish suitability of any particular model.

The source baseline is `7192fc05ebec817bddc705186c8f195cc0dc5ec5`, after a clean fast-forward of tracked application source that preserved pre-existing local Markdown records and incorporated PR 52 native chat-file features. Only `policy.go` and five exact-list/count test files changed executable policy or its assertions. Current documentation was updated separately. No model default, inference parameter, prompt, schema or deployed configuration changed; no commit or push is included.

### Trust update impact assessment

The shared policy now permits ScaleDown for ordinary Chat/ChatStream, compaction, managed roles, Decisions and lab calls when the requested model has an eligible ScaleDown endpoint. Ordinary fallback remains true; Decisions and native-file fallback remain false; the summary adapter retains its narrower `only=[scaledown]` and fallback false policy. Existing excluded providers remain excluded. PHP has no duplicated inference allowlist and was not modified.

A separately authorized manual Classify-1 probe completed 67 HTTP requests but failed the predeclared semantic adoption screen: 42/60 agreement with the reference taxonomy, 2/3 held-out-family detection and 3/4 relevance answers. Its default was not adopted. The [classifier operation update](2026-10-19-single-document-decisions-classification.md) and [living diagnostic plan](../plans/2026-10-20-ocr-corpus-and-summary-diagnostics.md) preserve the result and exact cost uncertainty. Shared trust admission is independent of that model-selection decision.

### Validation and cleanup

- Independent root Makefile-extension verification used a digest-pinned Go 1.26.9 image under rootless Podman, a read-only 421-file curated snapshot, no external runtime network, no host ports and no real credentials or corpus. Host/container manifest SHA-256 matched `e57c3bedff38369dd39d3f7fbfe349aa5598d683b83a603726dc84bd857817bd`.
- The full hermetic module suite passed with `-race -p 1 -count=1`, plus Go vet and gofmt. Opt-in database/provider tests are outside this allowlist delta and are not claimed as passed acceptance. Native chat-file regressions from PR 52 remained intact.
- Exact canonical membership, sorted uniqueness, clone isolation, excluded hosts and wire consumers test the new provider. The changed package-level array literal has zero instrumented Go statements, so executable delta coverage is N/A rather than an invented percentage. Existing `policy.go` functions have 5/5 statements covered, 100%.
- Private probe preparation passed 127 offline tests independently: 2,020/2,163 executable lines, with 92% branch-aware coverage and every module at least 81%. Quality PASS and focused strict read-only security PASS cover pre-trial 46-file package `748ac57b1cd81b5cc4351f66cdc8d007713c4026fe0807ca89b9f49576606bf0`, unchanged throughout the paid run. Later documentation-only corrections do not alter those reviewed source bytes.
- An initial container snapshot permission failure was corrected only on the disposable imported copy, without widening host source permissions, capabilities or SELinux policy. Leader acceptance used the pinned container run, not the earlier implementer's host Go 1.27 checks.
- All task-labelled containers, three volumes, tagged verification image and the one label-verified orphan build image were removed. Pre-existing base images and unrelated resources were preserved; no background observer remains. Protected private trial state remains to prevent accidental paid replay.
- Current changed guides, audit and plan pass Markdown lint with MD013 disabled. The historical Italian lab guide retains 32 MD040/MD060/MD032 diagnostics: baseline and current stdin lint outputs match exactly, with none on the changed provider-count line. These are out-of-scope signals, not a clean full-guide claim. Link/snippet checks and `git diff --check` apply to documentation, not another automatic code or security gate. No release or deployment readiness is implied.
