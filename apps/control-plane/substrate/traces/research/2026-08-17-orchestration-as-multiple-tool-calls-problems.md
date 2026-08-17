# Problems with representing agent orchestration as multiple tool calls

## Scope

This research analyzes the approach of exposing Envai team orchestration on the
OpenAI compatible surface by representing every `delegate_task` call as a
standard `function_call` output item (or a `delta.tool_calls` entry on the chat
completions path). It covers both the Responses API shape and the chat
completions delta shape. It does not cover the native Envai SSE or websocket
protocols, which already carry a dedicated `agent` attribution model.

The term "multiple tool calls" refers to the pattern where one orchestrator turn
emitting N `delegate_task` calls is surfaced as N parallel `function_call`
items, matching OpenAI's parallel tool calling semantics. The findings below
explain why that mapping is a poor fit for Envai's runtime model and why a
dedicated custom event family for subagents is preferable.

## Executive summary

A subagent is a stateful, multi turn agent with its own context, reasoning,
tool calls, streaming text, and cost. OpenAI tool calling is a stateless
request/response primitive: a name plus JSON arguments in, a string or JSON
result out. Forcing a subagent into that shape loses the entire intermediate
lifecycle, misleads OpenAI native clients into thinking they own the execution,
and cannot express Envai's two hard invariants: per branch suspension (a tool
never interrupts a sibling agent) and per agent usage attribution. Standard
tool calling remains correct for exactly one case, client owned tools, and
should be kept there. Everything agent shaped needs a custom event family.

## What was reviewed

- The OpenAI Responses API streaming event set and output item type union
- The OpenAI chat completions streaming delta shape (`delta.tool_calls`)
- Envai orchestration invariants from `docs/envai-aaas-orchestrazione.md` and
  the `DRC-envai-aaas-team-orchestration.md` directive
- The Envai runtime model: `delegate_task` as the sole orchestrator tool,
  foreground wait vs background synthetic inject, `errgroup` parallel dispatch,
  `context` cancellation, depth default 1, per completion pricing
- Precedents in Hermes Agent (custom `hermes.tool.progress`) and the pi coding
  agent (custom subagent events, not tool calls)

## Findings

### 1. A subagent is not a tool call

OpenAI tool calling is a category error for delegation. A `function_call` item
has a fixed shape: `call_id`, `name`, a JSON string `arguments`, and a terminal
`status`. A subagent has reasoning, its own tools, its own model, streaming text
deltas, and its own failure modes. Representing a subagent as a tool call
collapses all of that into two fields: the delegated goal stuffed into
`arguments` and the final summary stuffed into `function_call_output.output`.
Everything in between, which is the entire value of streaming a team, is
discarded.

### 2. Tool calls imply client side execution

The core contract of OpenAI function calling is that the model emits a call and
the client executes it and returns the result. Emitting `delegate_task` as a
`function_call` tells an OpenAI native client "you own this function, run it and
send back the output". That is the opposite of what happens: the Envai gateway
runs the delegation server side. A client that renders tool calls will show a
"calling delegate_task" state or attempt to resolve the call, and a client that
auto executes functions may try to run a function that does not exist in its
scope.

### 3. Whole response blocking breaks per branch suspension

Standard function calling is a stop and wait loop at the response level: the
model emits the calls, the stream reaches a terminal state, the client submits
`function_call_output`, and a new response begins. There is no notion of one
branch suspending while sibling branches keep streaming. Envai requires exactly
that: a tool call must never interrupt other agents, only the one that called
it. The multiple tool calls approach can only deliver whole response blocking,
which violates the invariant, or require decoupling result delivery from the
request loop, at which point the standard mapping has already been abandoned.

### 4. Parallel tool calls are not concurrent agent branches

OpenAI parallel tool calls are independent calls that complete as a batch
before the next turn. Envai's `errgroup` dispatch is concurrent agent branches
that interleave their own lifecycles, each with start, reasoning, text, tool
calls, and completion. The batch semantics of `parallel_tool_calls` do not map
onto interleaved streaming across branches, and the per branch suspension
requirement makes the batch abstraction actively misleading.

### 5. Loss of streaming granularity

Tool call streaming exposes only `function_call_arguments.delta`, the JSON
arguments. Nothing is emitted while the subagent runs: no reasoning, no text
deltas, no sub agent tool calls, no progress. The result appears as a single
`function_call_output` blob at the end. Envai's stated goal is to stream
everything, so the tool call shape is structurally unable to carry the content
the client is meant to see.

### 6. Loss of attribution

On the chat completions path, `delta.tool_calls` carries an `index`, not an
agent identity. Reasoning and text on the Responses path are top level items
with no subagent association. Without a custom attribution field, a client
cannot tell which agent produced which chunk, which is Envai's requirement that
every streamed chunk carry `agent_id`. Bolting on an `envai` attribution object
is already going custom, at which point the standard tool call shape is doing
no compatibility work.

### 7. Closed schema forces an agent into an incompatible shape

The Responses API output item types are a closed union: `message`,
`function_call`, `function_call_output`, `custom_tool_call`, `mcp_call`,
`reasoning`, and the built in tool calls. There is no agent item type. Fitting
an agent into `custom_tool_call` means abusing the `input` field to carry
subagent identity, model, usage, and status, which breaks strict OpenAI clients
that validate against the schema.

### 8. No nesting or depth representation

Nested delegation, an orchestrator role subagent delegating to its own workers,
produces a tree. Standard tool calling is flat. Parent child relationships would
have to be reconstructed from `call_id` conventions, and the `depth` guard that
Envai enforces at dispatch has no standard field to live in.

### 9. No per agent usage or cost attribution

Envai prices per completion as the sum of LLM tokens across all agents plus
Sprite time plus tools, and the client needs per subagent usage to render cost.
A `function_call` item has no usage field. The only standard place for usage is
the terminal response envelope, which aggregates across everything and loses the
per agent breakdown.

### 10. No failure model for agent lifecycle

A subagent can fail in ways a tool cannot: depth limit reached, timeout,
doom loop guard tripped, cancellation propagated from the parent. The standard
`function_call` `status` values (`in_progress`, `completed`, `incomplete`,
`failed`) carry no structured reason for these agent specific outcomes, so the
client cannot distinguish "the subagent hit the depth limit" from "the tool
returned an error".

### 11. No home for human in the loop approval

Envai needs per branch approval with a deadline, an expiry, and fail closed
semantics. Standard function calling has no approval primitive except the MCP
specific `mcp_approval_request` / `mcp_approval_response` pair, which is tied to
remote MCP servers and does not express the per branch lifecycle Envai requires.
The multiple tool calls approach leaves approval without a place to live.

### 12. Context pollution via the result blob

Standard function calling pushes the entire result into a single
`function_call_output` item that is injected back into the model context. For a
subagent this conflates the full transcript with the summary the orchestrator
actually needs, and offers no way to keep the subagent's intermediate output
out of the orchestrator's context while still streaming it to the client.

## What survives the tool call shape

The standard mapping remains correct for exactly one case: client owned tools.
When the orchestrator or a subagent needs the client to run a function, that is
genuinely a `function_call` with a `call_id` the client echoes back. That case
should stay standard so OpenAI native clients can drive it. The orchestrator's
final text (`output_text`) and reasoning (`reasoning_summary_text`) also remain
correct on the standard events. Only the agent shaped lifecycle needs the custom
family.

## Recommendations

1. Represent subagent lifecycle with a custom `envai.subagent.*` event family
   carrying `subagent_id`, `parent_id`, and a shared `sequence_number`, not as
   output items.
2. Keep client owned tools on standard `function_call` items, adding only an
   optional `subagent_id` for attribution and routing by `call_id`.
3. Keep orchestrator output text and reasoning on the standard `output_text` and
   `reasoning_summary_text` events.
4. Model human in the loop as a dedicated `envai.approval.request` /
   `envai.approval.response` pair with a deadline and expiry, resolved through a
   run level endpoint rather than the request/response loop.
5. Maintain a single monotonic `sequence_number` across standard and custom
   events so ordering holds on a multiplexed stream.

These findings should inform a streaming interface directive that supersedes the
current `DRC-envai-aaas-streaming-interface.md` for the OpenAI compatible
surface.
