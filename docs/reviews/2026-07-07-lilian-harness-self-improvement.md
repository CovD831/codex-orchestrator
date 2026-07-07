# Lilian Weng harness engineering absorption

Date: 2026-07-07

## Source

- Lilian Weng, "Harness Engineering for Self-Improvement":
  <https://lilianweng.github.io/posts/2026-07-04-harness/>

## Decision

The article strengthens the existing codex-orchestrator positioning: this
project is a Codex App-first harness layer, not a model, daemon, package-manager
product, or autonomous operating system.

The useful addition is not a rebrand. It is a clearer self-harness feedback
loop:

1. Mine real orchestration failures into verifier-grounded failure patterns.
2. Propose bounded harness edits from those failures.
3. Validate candidate edits with policy/eval/tests before accepting them.

## Changes Made

- Added the Lilian Weng source and self-harness analysis to
  `docs/research/loop-engineering-alignment.md`.
- Added a roadmap item for "Self-harness feedback loop" in `docs/roadmap.md`.
- Added a practical failure-to-proposal-to-validation SOP to both full guides.
- Tightened the README helper description so real failures connect to bounded
  rule/eval proposals before live harness changes.

## Evidence Labels

- `local/static`: documentation and roadmap updates only.
- `proxy`: the source article is external research input.
- `blocked`: no claim is made that codex-orchestrator now performs automatic
  evolutionary search, automatic live skill rewriting, or autonomous harness
  updates.

## Non-Goals

- No Go helper behavior changed.
- No new runtime, daemon, scheduler, or agent OS work was added.
- No live skill, project rules, or eval fixtures are automatically modified
  from one transcript.
