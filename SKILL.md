---
name: codex-orchestrator
description: |
  Use when the user wants Codex App to run a supervised engineering harness for
  multi-session or multi-worktree work: choose a coherent feature package,
  dispatch bounded isolated workers, monitor with ledger and heartbeat truth,
  return review findings to the original worker, merge/push/cleanup accepted
  branches, rescue stale tasks, and keep direct/proxy/local/blocked evidence
  honest. Trigger on requests to orchestrate, dispatch, keep working unattended,
  supervise background Codex tasks, manage worktrees, or continue a roadmap.
---

# codex-orchestrator

Use Codex App as the project-level control layer around worker sessions. The
orchestrator owns decomposition, dispatch, monitoring, review, acceptance,
merge, push, cleanup, and package switching. Workers own only their bounded
implementation and self-verification loop.

The useful output is accepted package progress, not task count, token use, or
the number of active workers.

## Pick The Smallest Loop

Do not use a full orchestrator when a simpler loop is enough:

| Work shape | Use |
|---|---|
| Quick answer, explanation, or one small edit | One normal Codex turn |
| Iterative work with a measurable finish line | A goal-style loop |
| Periodic external-state check | A heartbeat or schedule |
| Multiple isolated tasks requiring review, merge, push, and cleanup | This skill |

Do not infer permission to create sessions merely from task size. Dispatch only
when the user explicitly requested delegation/orchestration/background work, or
when a still-active durable instruction explicitly authorizes continuous queue
progress. A status question by itself is not new dispatch authority.

## Non-Negotiable Invariants

1. Current repo, worktree, thread, and runtime truth outrank chat summaries.
2. Use isolated worktree sessions for mutable workers. Do not implement fresh
   worker scope in the orchestrator checkout.
3. Choose one coherent package before choosing worker tasks.
4. Serialize migrations, shared APIs/contracts, core aggregates, and other
   shared write surfaces.
5. Keep at most two mutable workers by default. A free slot is capacity, not a
   reason to dispatch unrelated work.
6. Require an objective verifier and an explicit stop condition for every task.
7. Reviewers are read-only. P1/P2 findings return to the original worker,
   branch, and worktree; the reviewer does not fix code and the orchestrator
   does not open a replacement repair task unless takeover policy applies.
8. Separate implementation evidence, review evidence, merge authority, push
   authority, cleanup authority, and live/deploy/device authority.
9. Never promote local or proxy evidence to direct, Pre, production, provider,
   device, payment, or hardware proof.
10. Record durable state outside chat: ledger, package spec/plan, status/context,
    review artifacts, and committed closeout notes when appropriate.
11. Package completion never implies completion of a broader user campaign.
    Preserve the umbrella outcome across package and Project Orchestrator handoffs.

## Start From Current Truth

Before planning or acting, read the repository truth below; for first use or missing capabilities, also read [global bootstrap and fallback](references/global-bootstrap.md).

```bash
git status --short --branch
git worktree list
git log --oneline -5
```

Also read the repository's current project rules, progress/roadmap, package
contracts, recent reviews, `.codex-orchestrator/ledger.json`, package plan,
status/context, and live Codex task list when present.

Verify:

- repository root, default branch, remote, and normal push policy;
- saved Codex App project/worktree support;
- active/pending/review/stale worker sessions;
- dirty or unpushed integration state;
- current package lane and dispatch mode;
- user authority and live/direct boundaries.

Use `codex-orchestrator observe --reconcile --write --json` when ledger state
and real git/worktree state deterministically differ. The helper records
local/static truth; it does not dispatch, accept, merge, push, or prove runtime.

## Campaign Continuity

When the user asks to finish all tasks, continue a roadmap, work overnight, or
close an outcome spanning packages, record a campaign before the first package:

```bash
codex-orchestrator campaign set --id CAMPAIGN --outcome "umbrella outcome" \
  --authority "select the next named campaign package" \
  --status active --exit-criterion "all named lanes closed" \
  --remaining-package PKG-A --remaining-package PKG-B
```

Keep the campaign outcome, exit criteria, current package, remaining packages,
authority, and exact blocked/user-pause decision durable. A package can be
`merged`, `cleaned`, or `candidate-closed` while the campaign remains active.

Before pausing or deleting a continuous heartbeat, run:

```bash
codex-orchestrator campaign pause-check --repo . --json
```

Treat a denied check as a hard stop. Select the next campaign package, or record
the campaign as `completed`, `blocked`, or `user-paused` with evidence. Never
use “no same-package worker remains” as proof that the campaign is complete.
Machine dispatch may recommend only a named current/remaining campaign package.

## Plan A Coherent Feature Package

Define the package in user/operator terms before dispatching. Record:

- outcome and smallest coherent end-to-end capability;
- existing closures it builds on;
- proposed workers and dependency order;
- serial shared surfaces and genuinely disjoint parallel work;
- allowed and forbidden paths;
- gates and evidence labels;
- merge order;
- exit, blocked, drain, and restart conditions;
- owner/live proof that remains unavailable.

Prefer a few vertical tasks over many shallow slices. Each worker must be one
of:

- `vertical-completion`: connects existing pieces into a fuller flow;
- `runtime-proof`: proves an existing path in a real authorized runtime;
- `blocked-removal`: removes a named blocker;
- `owner-gated`: prepares a decision brief without pretending implementation
  progress.

Reject placeholder pages, repeated first slices, decorative fixtures, and
unrelated safe tasks that exist only to occupy concurrency.

For important packages, create or refresh a package spec before workers start.
It must state outcome, scope, non-goals, paths, gates, evidence boundaries,
evaluation matrix, exit condition, blocked condition, and waivers.

## Hard Dispatch Gate

Do not call `create_thread` until every item below passes.

### 1. Orchestrator continuity

- Confirm this is still the same package and phase.
- When the package/phase changes and the current orchestrator is long,
  compacted, or dominated by completed work, persist status/context and start a
  fresh **Project Orchestrator** first. Let the fresh orchestrator read repo
  truth and dispatch the new package. Do not dispatch the first worker of a new
  phase from the stale source thread.
- Copy the campaign outcome and package-switch authority into the fresh Project
  Orchestrator prompt. Do not narrow a finish-all campaign to “same-package
  only” unless a still-live campaign controller retains the heartbeat and owns
  the next-package handoff.
- Record the package switch reason as `package-closed`, `local-scope-drained`,
  `blocked`, `owner-gated`, or `shared-blocker-removal`.

### 2. Plain prompt provenance

- Pass a plain task contract to Codex App `create_thread`.
- **Never manually wrap the prompt in `<codex_delegation>`,
  `<source_thread_id>`, `<task_id>`, or `<package_id>` XML.** Codex App adds its
  own delegation/provenance envelope. Manual wrapping creates nested metadata,
  confuses the worker and the user, and obscures the real source task.
- Put task/package identifiers in ordinary headings or plain fields inside the
  prompt.

### 3. Contract reachability

- Every required source-of-truth path named in the worker prompt must be
  readable from the worker's intended base/worktree.
- Ignored or untracked integration-only files such as
  `.codex-orchestrator/package-plan.md` are usually absent from a new worktree.
  Do not tell the worker to read them as relative worktree files unless they
  are actually present.
- For local-only contracts, either embed the necessary contract in the prompt,
  reference the absolute integration-checkout path explicitly as **read-only**,
  or commit an appropriate durable equivalent. Verify reachability before
  dispatch.

### 4. Isolation and base

- The saved Codex App project exists.
- The base ref/commit exists and the integration checkout is in an acceptable
  state.
- No active worker owns the same migration/API/aggregate/write set.
- The prompt requires the worker to create `codex/<task-slug>` inside its own
  worktree before editing.

### 5. Monitor uniqueness

- Inspect existing automations for the same repository and orchestrator thread.
- For continuing roadmap work, reuse or update one generic queue heartbeat.
  Do not create a new task-specific heartbeat for every child task or phase.
- A heartbeat is useful only when it can change an orchestration decision.

If any gate fails, record the exact blocker. Do not hide setup failure as
pending and do not fall back to editing the integration checkout.

## Create And Verify A Worker Session

Use the saved Codex App project with a new worktree. A `startingState.branchName`
must be an existing ref; it is not the new task branch name. Usually start from
the saved project's default branch and tell the worker to create the new branch
inside the worktree.

When `create_thread` returns only a `pendingWorktreeId`:

1. Record `pending-setup` plus the opaque ID in the ledger immediately.
2. Do not claim the worker is active.
3. Poll task/worktree truth on a later orchestrator turn or heartbeat.
4. Reconcile the real thread, worktree, branch, and base when setup completes.
5. Record the exact setup blocker if it fails; do not dispatch a duplicate.

After setup completes, perform a source-task sanity check before announcing
success:

- `list_threads` and `read_thread` show the expected child;
- the child provenance points to the intended, preferably fresh,
  orchestrator;
- the prompt is not double-wrapped;
- the worktree path, base, and branch are correct;
- `git status --short --branch` is clean before worker edits;
- all named contract files are reachable;
- ledger and status/context contain the real task identity.

If this check fails before useful work begins, correct the setup or abandon it
cleanly. If useful scoped work already exists, preserve it and use the stale or
same-task correction policy.

## Worker Task Contract

Give the worker a compact, bounded contract containing:

- plain task ID/title and package ID;
- user/operator outcome and anti-shallow classification;
- base commit/ref and branch requirement;
- allowed and forbidden paths;
- source-of-truth files that are actually reachable;
- objective acceptance assertions and commands;
- local/proxy/direct/blocked evidence boundaries;
- concurrency/shared-surface ownership;
- required docs/review artifacts;
- minimum-change rationale and explicit non-goals;
- self-review, idempotency/repeated-execution checks when relevant;
- commit/push authority and final handoff format;
- restart and blocked conditions;
- prohibition on subagents and nested orchestrators unless explicitly
  authorized by the user.

Always require the worker to:

```text
Use only the isolated worktree assigned to this task.
Run git status --short --branch before editing and create/switch to the named
codex/<task-slug> branch.
Read the named source-of-truth files; stop rather than guess if they conflict.
Challenge the contract before editing and state why the smallest coherent
change is still needed.
Do not revert unrelated work.
Run objective gates and review the complete base..HEAD diff before handoff.
Fix scoped self-review findings in the same task.
Commit only task-owned changes. Do not merge, delete the worktree, or delete the
branch unless the orchestrator explicitly authorizes it.
Report branch, base, final SHA, changed files, gates, evidence labels, and risks.
```

For migration, lifecycle, outbox/event, retry, lease, aggregate/version, or
unique-constraint work, require explicit repeated-execution, concurrency,
idempotency, and duplicate-side-effect review.

## Ledger And Status

Use the project-local helper when installed:

```bash
codex-orchestrator record-task --id TASK --package-id PKG --branch codex/task \
  --base-commit BASE --max-runtime-minutes 120 --review-budget-minutes 40
codex-orchestrator observe --reconcile --write --json
codex-orchestrator status --repo . \
  --write-html .codex-orchestrator/status.html \
  --write-summary .codex-orchestrator/status.md \
  --write-report .codex-orchestrator/status.json
codex-orchestrator context --repo . \
  --write-file .codex-orchestrator/context.md \
  --write-report .codex-orchestrator/context.json
```

Record task/thread/worktree/branch/base, write boundaries, gates, authority,
evidence boundary, budgets, commit SHA, status, review findings, merge/push,
cleanup, and takeover reasons. Treat thread status as advisory: reconcile it
with git and recent task messages.

For detailed helper commands, routine runners, package reports, and schemas,
read [docs/v2-usage.md](docs/v2-usage.md). Read
[docs/routines/README.md](docs/routines/README.md) only when selecting or
running a routine. Runnable routine IDs are `pr-reviewer`,
`stale-task-rescuer`, `ci-fixer`, `release-verifier`, `docs-drift-checker`,
`evidence-label-auditor`, `orchestration-policy-auditor`,
`roadmap-next-task-suggester`, and `budget-policy-report`. Treat routine output
as local/static or blocked unless the routine explicitly records another label;
`ci-fixer` may execute only trusted gate commands already recorded for a task.

## Monitoring And Heartbeats

For continuous queue work, use one generic heartbeat bound to the current
Project Orchestrator. Its prompt must dynamically read ledger, status/context,
repo/worktree truth, recent tasks, and the roadmap. It should not embed a fixed
worker list or old task IDs.

Before creating/updating a heartbeat:

1. Inspect existing automations for the same repo/thread.
2. Update the existing generic monitor when possible.
3. Use a real target thread ID.

After creating/updating it:

1. View the persisted automation through the app tool.
2. Inspect `$CODEX_HOME/automations/<id>/automation.toml` when available.
3. Verify schedule, status, target thread, repository, and generic prompt.
4. Only then tell the user the monitor exists.

On each wakeup:

- refresh ledger, status, context, repo/worktree, and task truth;
- reconcile setup or stale state;
- review completed commits rather than waiting on stale `active` labels;
- wait quietly when a scoped worker is making progress;
- after accepted cleanup, choose the next worker from the same package;
- after package exhaustion, reconcile the campaign and switch packages only for
  a recorded package close/block/drain reason.

Do not use shell sleep or foreground polling as a heartbeat substitute. Do not
pause or delete a campaign heartbeat until `campaign pause-check` allows it and
the persisted campaign is completed, blocked, or explicitly user-paused.

For hands-off readiness and missed-wakeup/watchdog details, read
[docs/v2-persistent-ledger-and-heartbeat.md](docs/v2-persistent-ledger-and-heartbeat.md).

## Responsibility Closure

The maker/reviewer loop is strict:

1. Worker produces a clean commit and self-review.
2. Orchestrator freezes exact base..final SHA and dispatches an independent
   read-only reviewer.
3. Reviewer returns line/file anchored findings and reruns credible gates.
4. Any P1/P2 goes back to the **original worker/session** with the frozen SHA,
   exact findings, and reacceptance scope.
5. Original worker fixes in the original branch/worktree and returns a new SHA.
6. Original reviewer rechecks.
7. Only P1/P2=0 or an explicit item-specific waiver allows acceptance.

Do not create a same-task repair takeover merely for convenience. Takeover is
allowed only when the original worker is missing, explicitly abandoned, or
stale after targeted nudges, or when the user explicitly authorizes takeover.
Record the reason and disposition of the original branch/worktree before acting.

External model review is proxy/advisory. Record real model identity, frozen
range, raw evidence, and finding counts. An unavailable reviewer remains
blocked/not-run unless policy or the owner explicitly waives waiting; never call
it passed and never substitute an identity-unknown model.

## Stale Task Policy

Inspect a task instead of waiting indefinitely when it has no meaningful
message, commit, gate, or worktree change for the configured stale interval, or
when git shows a clean task commit while the task still says `active`.

Inspect:

```bash
git status --short --branch
git log --oneline -3
git diff --name-status BASE..HEAD
git diff --check BASE..HEAD
```

Then:

- clean task commit -> mark reviewable and review it;
- useful scoped uncommitted diff -> send a targeted same-task nudge;
- no useful work -> record stale/abandoned before cleanup;
- repeated failure/noisy archaeology -> restart from a clean task contract;
- missing original worker with useful work -> recorded same-task takeover.

Notify the user on takeover, rejection, destructive cleanup, or a blocker. A
heartbeat is a watchdog, not proof of worker progress.

## Review, Merge, Push, And Cleanup

For every completed worker, independently verify:

```bash
git status --short --branch
git log --oneline -3
git diff --name-status BASE..HEAD
git diff --check BASE..HEAD
```

Check:

- exact allowed/forbidden file boundary;
- source-of-truth contract and shared-surface consistency;
- self-review quality and repeated-execution analysis;
- objective gates and honest evidence labels;
- docs/progress/review artifacts versus actual proof;
- default branch cleanliness and merge conflicts;
- no unrelated task files or hidden dirty state.

The integration checkout is for read-only inspection, ledger/status refresh,
review, merge, push, cleanup, and narrowly scoped closeout documentation that
records already-reviewed merged truth. Do not implement new product behavior or
fresh worker scope there.

If accepted and authorized by the active continuous run/project policy:

1. merge to the default integration branch;
2. run post-merge package/integration gates;
3. write durable closeout/review evidence when material;
4. push the reviewed integration branch;
5. remove the worker worktree;
6. delete the local worker branch;
7. archive finished worker/reviewer tasks;
8. refresh ledger/status/context;
9. choose the next same-package worker or record the package stop/switch reason;
10. if the package is exhausted, reconcile the campaign before any heartbeat
    pause, terminal message, or fresh Project Orchestrator handoff.

Do not force conflicts in migrations, shared contracts, protocol/API surfaces,
core aggregates, or evidence artifacts. Stop for manual review.

## Evidence And Authorization

Use these evidence labels exactly:

- `local/static`: source, diff, unit/integration tests, local DB/build/lint.
- `proxy/advisory`: external model, remote metadata, indirect service evidence.
- `direct`: authorized observation of the exact runtime/device/provider/action.
- `blocked`: required proof or authority is unavailable.

Review evidence may reject work, but does not by itself authorize merge, push,
cleanup, release, deploy, payment, production mutation, provider action, or
device operation.

For a human decision, provide a decision-ready brief: what changes, evidence
already gathered, missing proof, exact choices/tradeoffs, recommendation,
branch/worktree disposition, and whether the action is reversible.

Do not deploy, mutate production, operate payment/provider/device/hardware, or
perform irreversible actions without exact authority for that action.

## Quality And Stop Conditions

Classify orchestration failures:

- `bad`: isolation bypass, forbidden paths merged, false evidence promotion,
  hidden setup failure, duplicate heartbeat churn, or reviewed changes left
  unpushed/uncleaned without a blocker.
- `sad`: recoverable friction such as stale status, confusing metadata,
  unreachable task contracts, reviewer timeout, or noisy helper warnings.

Turn repeated `bad`/`sad` events into a bounded rule, package gate, helper fix,
or eval fixture. Do not leave the learning only in chat.

Stop dispatching and report clearly when:

- all remaining work needs unavailable owner/live/hardware/payment/provider
  authority;
- a shared contract or product decision blocks consumers;
- the active worker owns the next task's write surface;
- the roadmap is stale enough that task choice would be speculation;
- the user paused/drained the run;
- the package is accepted, rejected for fixup, abandoned, blocked, or locally
  drained; for an active campaign this stops only that package and requires a
  next-package, campaign-blocked, or campaign-completed decision.

## Conditional References

Read only what the current turn requires:

- Helper/ledger/package/routine commands: [docs/v2-usage.md](docs/v2-usage.md)
- Hands-off heartbeat/watchdog details:
  [docs/v2-persistent-ledger-and-heartbeat.md](docs/v2-persistent-ledger-and-heartbeat.md)
- Thread role separation: [docs/router.md](docs/router.md); global install/bootstrap/capability fallback: [references/global-bootstrap.md](references/global-bootstrap.md)
- Full architecture and examples: [docs/full-guide.md](docs/full-guide.md)
- Helper source map: [docs/CODEBASE_MAP.md](docs/CODEBASE_MAP.md)
- Planned but unimplemented surfaces: [docs/roadmap.md](docs/roadmap.md)

Repository docs and current git/runtime truth remain authoritative over examples
or old handoff text.
