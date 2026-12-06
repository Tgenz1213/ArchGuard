---
title: A system-one runner replaces the jev runner
status: Accepted
scope:
  - "internal/config/**"
---

<!-- Write an ADR only for a decision, and keep it short. Never edit it once accepted: a changed decision gets a new ADR that supersedes this one. See docs/standards/guidance.md. -->

# A system-one runner replaces the jev runner

## Context

An `ask` node with `with: jev` always calls Jev's hosted server. Self-hosted servers such as Kev speak the same System One API with open-weight models, but a node can't reach them.

## Decision

One `system-one` runner replaces the `jev` runner, and `jev` is not kept as an alias. Each node can set which server it calls and which model it asks for, overriding the top-level `system_one` block.

## Rules

- A runner for a server that speaks the System One API MUST be the `system-one` runner, never a runner of its own.
- The server and the model a `system-one` node asks for MUST be node settings that override the top-level `system_one` block, never part of the runner's name.
- `jev` MUST NOT be accepted as an alias of the `system-one` runner.

## Alternatives considered

- **One runner per server.** Every server that speaks the API would need its own runner name and a copy of the same client.
- **Keep `jev` as an alias.** Two names for one runner, with no released config that needs the old one.

## Consequences

- A local server needs only a different server setting on the node.
- The runner's name no longer says which model answers.
- A config that used `with: jev` or a `jev` block must be renamed by hand.
