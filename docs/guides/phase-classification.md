# Classifying workflow phases

`POST /api/v1/atp/v3/chats/{chat_id}/classify-phase` classifies a workflow phase using the existing Decisions adapter. Send an authenticated bearer token with `completions:write` and `X-Envai-Contract-Version: 3`. The chat must belong to the caller. Classification does not open a chat turn, execute tools or change conversation history, and works while the chat is busy.

```json
{
  "request_id": "task_17-review-attempt_1",
  "task_context": {"request": "Review the pull request", "prior_outputs": []},
  "phase_id": "review",
  "attempt": 1,
  "final_output": "The complete phase output, without a summary."
}
```

The request requires all five fields. `request_id` and `phase_id` are nonempty strings of at most 128 bytes. `attempt` is a positive integer, `task_context` is non-null JSON, and `final_output` is a nonempty string. Unknown fields and trailing JSON are rejected. The entire body is limited to 1 MiB; oversized inputs receive HTTP 413 without truncation or a provider call. Provider context-limit errors are explicit failures rather than shortened retries.

A successful HTTP 200 response contains:

```json
{
  "decision": "NOT BLOCKED",
  "model": "openai/gpt-6-luna-decisions",
  "request_id": "task_17-review-attempt_1",
  "invocation_id": "ainv_01..."
}
```

`decision` is exactly `BLOCKED` or `NOT BLOCKED`. Missing information or a required intervention can block a phase. Bugs discovered during a review do not by themselves block it. Task context and output are treated as data by the classification instructions. The response is validated against the closed choice schema before it is returned.

The default model is `openai/gpt-6-luna-decisions`. Operators can set `DECISIONS_MODEL`; the endpoint does not accept a caller-selected model. The adapter disables provider fallbacks and reports the actual model from the provider response. It uses `OPENROUTER_DECISIONS_URL`, `OPENROUTER_ACCOUNT_ID` and the existing provider credential. Provider credentials never reach the caller.

## Accounting and retry boundaries

A durable admission claim is stored in the existing `ai_usage_scopes` table before calling Decisions. Its origin is `classification`, scoped to project, workspace and chat with immutable initiating API key attribution; it is separate from turn usage. Invocation intent and observed cost use the existing durable usage recorder and recovery spool. The response contains the invocation identifier, not another copy of its usage charged to the parent turn.

A `request_id` can be admitted only once for a caller and chat, including across gateway restarts and simultaneous requests. Repeated submission returns HTTP 409 with `classification_already_submitted`. This is a duplicate rejection, not a cached result replay. Save the successful response locally before advancing the workflow. No result content is retained in accounting tables.

An unavailable admission store returns HTTP 503 with `classification_admission_failed` before a provider call. Provider failures return HTTP 502; malformed answers use `classification_invalid_response`, and transport ambiguity or pending usage uses `classification_outcome_unknown`. An accounting-close failure also reports `classification_outcome_unknown` with HTTP 503. A failure after admission reserves the request identifier. Response loss or a crash may leave the outcome uncertain; the service never automatically repeats paid work. Resolve that uncertainty before explicitly creating a new classification request identifier. A technical retry must reuse the saved phase output and must not rerun the phase team.

The accounting origin ID is `cls_` followed by the first 144 bits of SHA-256 in hexadecimal (40 characters total). The hash binds the authenticated project, chat and request ID with NUL separators. This fits both existing `origin_id` columns without a schema change; retries preserve the same identity.

## Finite workflow choices

With `finite_choice_classification`, `POST /api/v1/atp/v3/chats/{chat_id}/classify-choice` selects one explicitly defined workflow branch. Authentication, admission, accounting, body limit and error semantics are identical to phase classification. It does not execute tools or open a turn.

```json
{
  "request_id": "workflow_17-branch_2",
  "context": {"outputs": ["The complete previous output"]},
  "question": "Which branch can proceed from these results?",
  "choices": [
    {"label": "review", "description": "Further review is required"},
    {"label": "ready", "description": "The result is ready for delivery"}
  ]
}
```

Supply 2 to 32 choices with unique exact labels. Each label is 1 to 128 bytes, without surrounding whitespace or control characters; descriptions are nonempty and at most 4096 bytes. The question is nonempty and at most 8192 bytes, and context is any non-null JSON value. No context is summarized or truncated. The successful response is `{"choice":"ready","model":"openai/gpt-6-luna-decisions","request_id":"workflow_17-branch_2","invocation_id":"ainv_..."}`. `choice` must exactly match one requested label; an invented label or invalid probability schema fails with HTTP 502. The configured Decisions adapter disables model fallback.

Choice admission uses a separate request-ID namespace from binary phase classification. Its 40-character accounting origin hashes `choice`, project, chat and request ID with NUL separators. Exact retry returns HTTP 409 rather than replaying the provider call or response. Save the returned choice before advancing the workflow. Classification failure or uncertainty must pause the workflow; do not silently select a branch.

Both classification routes use the company billing reservation and settlement path. Insufficient credit or a project/key spend limit rejects paid work before the provider call. A second valid key in the same project does not bypass the original request admission or change its payer. Key revocation is rechecked before new paid work.
