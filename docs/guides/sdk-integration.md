# SDK integration

Envai Teams has client SDKs for TypeScript, Python, Go, and PHP. You can also call the HTTP API directly. Each SDK has its own repository, release cycle, and compatibility notes.

## Choose an SDK

| Language | Repository | Installation and compatibility |
| --- | --- | --- |
| TypeScript | [envai-teams-sdk-typescript](https://github.com/digitalygo/envai-teams-sdk-typescript) | [Getting started](https://github.com/digitalygo/envai-teams-sdk-typescript/blob/alpha/docs/getting-started.md) |
| Python | [envai-teams-sdk-python](https://github.com/digitalygo/envai-teams-sdk-python) | [Getting started](https://github.com/digitalygo/envai-teams-sdk-python/blob/alpha/docs/getting-started.md) |
| Go | [envai-teams-sdk-go](https://github.com/digitalygo/envai-teams-sdk-go) | [Getting started](https://github.com/digitalygo/envai-teams-sdk-go/blob/alpha/docs/getting-started.md) |
| PHP | [envai-teams-sdk-php](https://github.com/digitalygo/envai-teams-sdk-php) | [Documentation index](https://github.com/digitalygo/envai-teams-sdk-php/blob/main/docs/README.md) and [server compatibility](https://github.com/digitalygo/envai-teams-sdk-php/blob/main/docs/CURRENT_SERVER_COMPATIBILITY.md) |

Check the selected SDK's README before installing. A published package or release archive can target an older contract than the current `alpha` branch. Pin a reviewed version or commit and follow that version's installation instructions; package availability and base URL configuration differ between SDKs.

## Rust source preview

[envai-teams-sdk-rust](https://github.com/digitalygo/envai-teams-sdk-rust) is a pre-release source preview and is not published on crates.io. Check the repository notes before evaluating it; it carries no claim of stable compatibility or feature parity with the four SDKs above.

## Prepare your integration

1. Obtain your service origin and API key through [Hosted quickstart](../getting-started/hosted.md), or operate a deployment using [Self-hosted overview](../getting-started/self-hosted.md).
2. Follow [First agent team](../getting-started/first-agent-team.md) to understand the resources and turn lifecycle the SDK wraps.
3. Configure the SDK's base URL and API key explicitly using its own documentation. Do not assume that every SDK accepts the same environment variable names or constructor options.
4. Follow the SDK's streaming and client-tool guides when consuming ATP events or executing tool calls in your application.

The [HTTP API reference](../reference/api.md), [ATP specification](../agent-team-protocol.md), and [shared contracts](../../packages/contracts/README.md) define the server contract. SDK helpers do not replace that contract. In particular, an accepted request is not a completed turn, and closing a local event stream does not cancel a remote turn.
