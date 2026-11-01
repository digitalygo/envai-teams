---
type: improvement
priority: high
area: orchestration
---

# One chat, one history, many turns

## Purpose & Value

Clients integrate the product through a single, familiar concept: the conversation. Today an integration must juggle two parallel identifiers, the chat and its execution instance, which doubles the bookkeeping on the client side without adding value. Removing the second concept makes the API surface match how clients already think about chat products, shortens onboarding and eliminates a whole class of lifecycle errors such as talking to a stale instance or forgetting to close one.

## Expected Outcomes

### Primary outcome

A conversation is one durable thing with one continuous history. Clients send messages to it, watch events on it, redirect or stop the work in flight, and branch it by copying. No second identifier ever appears in requests, responses or events.

### Key behaviors

- **Messages open work**: sending a message to a conversation starts the agents; there is no separate start step.
- **One work stream at a time**: while the agents are working on a message, further human messages wait outside or are rejected with a clear busy signal. A scheduled wakeup is the narrow exception: it joins the work already in flight when there is one and otherwise starts the next turn in the same conversation, and it never opens a second simultaneous turn.
- **Scheduled wakeups stay distinct**: a wakeup aimed at an existing conversation becomes part of its history like any other message, a wakeup that starts a new conversation begins with an empty history rather than a copy, and simultaneous wakeups stay separate messages, never merged into one.
- **Scheduled work keeps its history**: while a conversation has scheduled work active or pending, its history is preserved and the conversation cannot be removed or pruned.
- **Work ends when the answer is complete**: the turn finishes only when the orchestrating agent delivers its final result; helper agents finishing earlier do not end anything.
- **Continuous history**: events are numbered per conversation without gaps across turns, so a reconnecting client resumes exactly where it left off.
- **Steps belong to the conversation**: the step count is measured over the whole life of a conversation and accumulates across its messages; starting a new message never resets or splits it.
- **Guardrails reset every message**: work-in-progress limits apply within a single exchange and never accumulate into a lifetime budget; an old conversation is never slowed down or refused for its age.
- **Consumption visible at both levels**: clients can see what each message cost and what the conversation consumed overall; totals are informative only and a conversation is never restricted by its own accumulated history. Company credit and project or key spend limits, described in the [company credit and spend limits expectation](../billing/EXP-company-credit-and-spend-limits.md), apply to the company, project, and key, not to one chat.
- **Branching by copy**: a client can duplicate a fresh conversation with the history of another one; afterwards the two evolve independently.

### User segments

- **API integrators**: wire one identifier end to end instead of two, and recover from disconnects with a single replay call.
- **Product teams building UIs**: model their state on conversations and turns only, with no hidden lifecycle to track.

## Success Criteria

- [ ] Every request, response and event about execution carries the conversation identifier and no other execution id.
- [ ] A disconnected client reconnects and resumes the event flow from any past point with one replay call.
- [ ] A busy conversation signals it clearly instead of queueing or silently mixing work.
- [ ] A scheduled wakeup never opens a second simultaneous turn: it joins the active turn or starts the next one.
- [ ] Simultaneous scheduled wakeups produce distinct messages and are never merged.
- [ ] A conversation with active or pending scheduled work keeps its history until the work is resolved.
- [ ] A branched conversation starts from the copied history and evolves independently of its source.
- [ ] Product documentation describes conversations and turns only; the removed concept appears nowhere.

## Out of Scope

- Multiple simultaneous turns inside one conversation.
- Changing team selection, delegation or permission rules.
- Conversation archival or retention policies beyond the scheduled work protection described above.
