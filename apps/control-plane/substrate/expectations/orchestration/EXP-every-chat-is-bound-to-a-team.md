---
type: feature
priority: critical
area: orchestration
---

# Every chat is bound to a team

## Purpose & Value

Clients expect every chat to be driven by an explicitly chosen team of agents, with no ambiguity about who performs the work. Removing the implicit default team makes the product predictable and prevents a chat from running under an unintended set of agents.

## Expected Outcomes

### Primary outcome

A chat is always associated with a team chosen at creation time. There is no fallback to a platform default: if no team is selected, the chat cannot start and the client is told why.

### Key behaviors

- **Team selection is required**: Starting a chat requires choosing a team up front.
- **No implicit default team**: The product never substitutes a default team when none is chosen.
- **Clear rejection**: An attempt to start a chat without a team is rejected with a clear, actionable error.
- **Stable binding**: The team is fixed at chat creation and does not change per message or completion.
- **Protected teams in use**: A team that still has chats cannot be deleted until those chats are reassigned or removed.

### User segments

- **API integrators**: Can rely on every chat carrying an explicit team and never silently executing under a default.
- **Operations teams**: Avoid support churn from chats that unexpectedly ran under the wrong agents.

## Success Criteria

- [ ] Creating a chat without selecting a team is rejected with a clear error.
- [ ] Every chat reports the team it is bound to.
- [ ] Deleting a team that still has chats is rejected, and the team remains intact.
- [ ] No chat ever runs under an implicit or platform default team.

## Out of Scope

- Changing the team of an existing chat after creation.
- Automatic or recommended team selection.
