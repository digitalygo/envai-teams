# Frequently asked questions

## Can I run Envai Teams without the Cloud offering?

Yes. You can use an existing hosted deployment or operate the server yourself. Self-hosting requires the Laravel control plane, Go execution gateway, and their infrastructure dependencies. Start with [Self-hosted overview](getting-started/self-hosted.md) to choose between local evaluation and a production deployment.

## Are agents isolated by workspace?

Agent definitions and teams belong to a project. A workspace groups shared knowledge and chats; each chat selects its team when created. There is no workspace-wide team selection or per-turn team override. See [Agents and teams](concepts/agents-and-teams.md) and [Chats and turns](concepts/chats-and-turns.md).

## Is ATP a WebSocket protocol?

The canonical transport is HTTP plus Server-Sent Events (SSE). A chat's event stream carries activity from the orchestrator and its subagents. Use the [ATP v3 specification](agent-team-protocol.md) for envelopes, ordering, replay, and terminal events.

## Can an agent consume these docs?

Yes. The documentation in this repository is Markdown. The [documentation website](https://teams.envai.it/docs/) also provides [llms.txt](https://teams.envai.it/docs/llms.txt), [llms-full.txt](https://teams.envai.it/docs/llms-full.txt), and a Markdown download for each page. Its Copy Markdown action copies the page's repository content.

Use documentation from the same reviewed revision as your integration. The website is a static snapshot; unreleased repository changes appear there only after the documentation snapshot is updated and published.

## Which API version do I use?

Public HTTP resources use `/api/v1/...`. ATP v3 execution routes use `/api/v1/atp/v3/...` with `X-Envai-Contract-Version: 3`. Legacy `/v1` paths are rejected. Other versioned resources, including managed Wiki operations, have their own negotiation requirements; see [HTTP API reference](reference/api.md) and [Workspace knowledge](guides/workspace-knowledge.md).
