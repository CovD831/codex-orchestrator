package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func writeJSON(path string, value any) error {
	return withPersistenceLock(path, func() error {
		return writeJSONAtomic(path, value)
	})
}

func writeJSONAtomic(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeJSONDataAtomic(path, data)
}

// writeJSONDataAtomic flushes the temporary file before replacing the target.
// It does not sync the parent directory, so it is not a portable power-loss
// guarantee for the directory entry; replacement relies on os.Rename's
// platform semantics.
func writeJSONDataAtomic(path string, data []byte) error {
	target := expandPath(path)
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

const (
	persistenceLockWait       = 5 * time.Second
	persistenceLockStaleAfter = time.Minute
	persistenceLockPoll       = 10 * time.Millisecond
)

type persistenceLock struct {
	path string
}

// acquirePersistenceLock uses an atomic exclusive file create instead of a
// platform-specific file-lock syscall. The lock file is removed only by its
// owner; an old lock is reported as stale and is never reclaimed automatically
// because a paused process must not be bypassed safely without a portable
// process-liveness check.
func acquirePersistenceLock(path string, wait time.Duration) (*persistenceLock, error) {
	target := expandPath(path)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return nil, err
	}
	lockPath := target + ".lock"
	if wait < 0 {
		wait = 0
	}
	deadline := time.Now().Add(wait)
	for {
		lockFile, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			if _, err := lockFile.WriteString(strconv.Itoa(os.Getpid()) + "\n"); err != nil {
				_ = lockFile.Close()
				_ = os.Remove(lockPath)
				return nil, err
			}
			if err := lockFile.Close(); err != nil {
				_ = os.Remove(lockPath)
				return nil, err
			}
			return &persistenceLock{path: lockPath}, nil
		} else if !errors.Is(err, os.ErrExist) {
			return nil, err
		}

		info, err := os.Stat(lockPath)
		if err == nil && time.Since(info.ModTime()) >= persistenceLockStaleAfter {
			if ownerAlive, known := persistenceLockOwnerAlive(lockPath); known && !ownerAlive {
				if err := os.Remove(lockPath); err == nil || errors.Is(err, os.ErrNotExist) {
					continue
				} else {
					return nil, err
				}
			}
			return nil, fmt.Errorf("stale persistence lock: %s; verify no writer is active, then remove it manually", lockPath)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("timed out waiting for persistence lock: %s", lockPath)
		}
		time.Sleep(persistenceLockPoll)
	}
}

func persistenceLockOwnerAlive(lockPath string) (alive bool, known bool) {
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return false, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return false, false
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		return false, true
	}
	if err := process.Signal(syscall.Signal(0)); err == nil {
		return true, true
	}
	if errors.Is(err, os.ErrProcessDone) {
		return false, true
	}
	return false, false
}

func (lock *persistenceLock) release() error {
	if lock == nil || lock.path == "" {
		return nil
	}
	if err := os.Remove(lock.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func withPersistenceLock(path string, fn func() error) (err error) {
	lock, err := acquirePersistenceLock(path, persistenceLockWait)
	if err != nil {
		return err
	}
	defer func() {
		if releaseErr := lock.release(); err == nil && releaseErr != nil {
			err = releaseErr
		}
	}()
	return fn()
}

func writeText(path string, value string) error {
	target := expandPath(path)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	if !strings.HasSuffix(value, "\n") {
		value += "\n"
	}
	return os.WriteFile(target, []byte(value), 0o644)
}

func writeTextIfMissing(path string, value string, force bool) (bool, error) {
	target := expandPath(path)
	if _, err := os.Stat(target); err == nil && !force {
		return false, nil
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if err := writeText(target, value); err != nil {
		return false, err
	}
	return true, nil
}

func writeStarterTemplates(projectRoot string, force bool) ([]string, []string, error) {
	stateDir := filepath.Join(projectRoot, defaultStateDir)
	templates := map[string]string{
		filepath.Join(stateDir, "orchestration-policy.md"):                      starterOrchestrationPolicyTemplate(),
		filepath.Join(stateDir, "package-plan.md"):                              starterPackagePlanTemplate(),
		filepath.Join(stateDir, "project-map.md"):                               starterProjectMapTemplate(),
		filepath.Join(stateDir, "thread-map.md"):                                starterThreadMapTemplate(),
		filepath.Join(stateDir, "pulse-threads.md"):                             starterPulseThreadsTemplate(),
		filepath.Join(stateDir, "concepts.md"):                                  starterConceptsTemplate(),
		filepath.Join(stateDir, "inbox.md"):                                     starterInboxTemplate(),
		filepath.Join(stateDir, "packages", "example-package", "spec.md"):       packageSpecTemplate("example-package"),
		filepath.Join(stateDir, "packages", "example-package", "evaluation.md"): packageEvaluationMatrixTemplate("example-package"),
	}
	paths := make([]string, 0, len(templates))
	for path := range templates {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	created := []string{}
	skipped := []string{}
	for _, path := range paths {
		ok, err := writeTextIfMissing(path, templates[path], force)
		if err != nil {
			return created, skipped, err
		}
		if ok {
			created = append(created, path)
		} else {
			skipped = append(skipped, path)
		}
	}
	return created, skipped, nil
}

func starterOrchestrationPolicyTemplate() string {
	return `# codex-orchestrator Project Policy

Evidence label: local/static until direct runtime evidence is explicitly collected.

## Operating Mode

- dispatchMode: active | drain | paused
- multi-package campaign: record the umbrella outcome, cross-package authority, and exit criteria in the ledger
- maxConcurrency: 2 by default
- continuous monitor: use one generic Codex App heartbeat; do not rewrite it for every worker
- no foreground sleep/long polling in the orchestrator turn

## Maker / Checker

- Workers are makers: they may edit, test, self-review, and commit only inside their task branch.
- The project orchestrator and helper routine reports are checkers: they review diff, gates, evidence, boundaries, and stop conditions before merge.
- A worker self-report is never acceptance by itself.

## Product Lane

Current package lane:

Reason this package matters:

Do not dispatch unrelated filler work just because a concurrency slot is free.

## Boundaries

Never treat local/static/proxy evidence as direct runtime, production, device, payment, provider, or hardware proof.

List project-specific no-go zones here:

- TBD

## Closeout

For each worker, review diff, allowed/forbidden paths, gates, docs/reviews, evidence labels, and self-review before merge.
After a package closes, run pack status / pack acceptance and record whether external review was required, imported, skipped, or blocked.
Before pausing or deleting a continuous heartbeat, run campaign pause-check; package closure alone is not campaign closure.
`
}

func starterPackagePlanTemplate() string {
	return `# Feature Package Plan

Use this file to keep orchestration readable as a product/module lane instead of a pile of unrelated tasks.

## Campaign

- campaignId:
- umbrella outcome:
- status: active | blocked | completed | user-paused
- exit criteria:
- current package:
- remaining packages:
- pause gate: ` + "`codex-orchestrator campaign pause-check --repo . --json`" + `

## Package

- packageId:
- outcome:
- current evidence: local | proxy | direct | blocked
- blockers:
- unattended-safe work:
- human-required work:
- shared contract / DB / proto / API risk:
- stop condition:
- max iterations / review budget:
- checker:

## Worker Queue

| Order | Worker | Purpose | Allowed paths | Forbidden paths | Gates | Evidence label | Stop condition |
|---|---|---|---|---|---|---|---|
| 1 |  |  |  |  |  | local/static |  |

## Closeout Criteria

- TBD

## External Review

- review required: yes/no
- reviewer:
- imported report:
- decision:
`
}

func starterProjectMapTemplate() string {
	return `# Project Map

This is a local/static orientation map for Codex App-first orchestration.

## Source Of Truth

- progress / roadmap:
- architecture docs:
- module rules:
- review artifacts:

## Main Modules

| Module | Path | Owner / boundary | Common gates |
|---|---|---|---|
|  |  |  |  |

## External Dependencies

- hardware:
- payment/provider:
- deploy/pre/prod:
- human-operated steps:

## Notes For Workers

- Workers submit commits only on their branch.
- Workers do not merge, push, cleanup, or launch subagents.
- Workers record evidence labels honestly.
`
}

func starterThreadMapTemplate() string {
	return `# Thread Map

This is a local/static map of long-lived Codex App threads for an orchestration
workspace. It is not a task ledger and it is not proof that a heartbeat or
thread-to-thread handoff ran.

## Roles

| Role | Thread name | Thread id | Purpose | Can dispatch? | Can merge/push? | Notes |
|---|---|---|---|---|---|---|
| Router |  |  | Decides which thread owns new input and routes summaries. | no | no | Should not implement worker tasks. |
| Inbox |  |  | Collects user feedback, issues, external reviews, and pulse outputs. | no | no | Keeps raw input separate from task execution. |
| Project Orchestrator |  |  | Owns repo truth, ledger, worker dispatch, review, merge, push, cleanup. | yes | yes | One project/package lane at a time. |
| Pulse |  |  | Recurring read-only status checks. | no | no | Use generic heartbeat prompts. |
| Log |  |  | Long-running journal or decision log. | no | no | Append summaries, not raw dumps. |

## Routing Rules

- Router threads classify and forward context; they do not edit code, merge,
  push, deploy, or clean worktrees.
- Inbox threads collect untriaged material; they do not dispatch workers.
- Pulse threads read status and report gaps; they do not replace project
  orchestrators.
- Project orchestrators remain responsible for ledger truth, worker lifecycle,
  gates, evidence labels, merge/push/cleanup, and package closeout.

## Current Topology

- active project orchestrator:
- active pulse / monitor:
- inbox / feedback thread:
- router:
- retired / archived threads:

## Evidence Boundary

Thread-map entries are local/static coordination notes. Confirm live thread ids,
automations, and recent messages before acting on them.
`
}

func starterPulseThreadsTemplate() string {
	return `# Pulse / Inbox / Router Thread Templates

These are reusable Codex App-first prompt shapes inspired by durable
Pulse/Log/Inbox/Router thread workflows. Keep prompts generic and put changing
task state in the ledger/status files, not in the automation prompt.

## Project Pulse

Purpose: recurring read-only status check for one repository.

~~~text
Read repo truth, .codex-orchestrator/ledger.json, status artifacts, worktrees,
and current automations. Report only material changes: completed-unreviewed
work, blockers, missed heartbeat gaps, stale setup, cleanup residuals, or
evidence-label risks. Do not dispatch, merge, push, delete worktrees, or edit
code unless explicitly acting as the project orchestrator.
~~~

## Inbox Thread

Purpose: collect incoming user feedback, GitHub issues, external reviews, and
project-run observations.

~~~text
Collect and classify new input. For each item, record source, affected project,
suggested owner thread, evidence label, and whether it is actionable now,
blocked, duplicate, or needs routing. Do not implement or dispatch directly.
~~~

## Router Thread

Purpose: choose the right owner thread and create compact handoff prompts.

~~~text
Read the thread map, project map, concepts library, inbox, and current status.
Classify this input. Decide whether it belongs to the project orchestrator,
inbox, pulse, release, docs, research, or concept-library thread. Produce a
short handoff prompt with boundaries and evidence labels. Do not edit code,
merge, push, deploy, or clean worktrees.
~~~

## Log Thread

Purpose: maintain a human-readable operating journal.

~~~text
Append a short dated summary of decisions, package progress, release events,
open questions, and blocked proof. Link to ledger/status/review artifacts
instead of copying raw logs.
~~~

## Boundaries

- Pulse, Inbox, Router, and Log threads are coordination roles.
- Only the Project Orchestrator owns worker dispatch and closeout unless the
  user explicitly authorizes a different thread.
- A thread map is local/static evidence. Verify live thread state before taking
  irreversible action.
`
}

func starterConceptsTemplate() string {
	return `# Concepts

This is a local/static concept library for Codex App-first orchestration. It is
not a source of direct runtime, production, provider, device, or customer proof.
Use it to keep stable project knowledge out of compressed chat memory.

## Glossary

| Term | Meaning | Source / owner | Notes |
|---|---|---|---|
|  |  |  |  |

## Stable Rules

- TBD

## Decisions Already Made

| Date | Decision | Why | Revisit when |
|---|---|---|---|
|  |  |  |  |

## Historical Pitfalls

- TBD

## Blocked / Owner-Gated Concepts

| Concept | Blocker | Evidence label | Next human input |
|---|---|---|---|
|  |  | blocked |  |

## Source Docs To Read First

- TBD

## Open Questions

- TBD
`
}

func starterInboxTemplate() string {
	return `# Inbox

This is a local/static intake surface for issues, user feedback, external
reviews, pulse outputs, and project-run observations before they become
orchestrated tasks. It is not a worker queue and it is not proof that a task
was dispatched.

## Intake

| Date | Source | Summary | Suggested owner | Package / task | Status | Evidence | Next action |
|---|---|---|---|---|---|---|---|
|  |  |  | Router |  | untriaged | local/static | classify |

## Routing Rules

- Inbox items stay unexecuted until a Project Orchestrator turns them into a
  bounded package or worker contract.
- Router threads may classify and hand off inbox items, but they must not
  implement code, dispatch workers, merge, push, deploy, or clean worktrees.
- Keep external reviews and social feedback separate from repo truth until a
  reviewer confirms the claim against local code or docs.

## Archive

- TBD
`
}

func appendEvent(path string, event map[string]any) error {
	target := expandPath(path)
	// Repeated execution appends another durable record; event identity and
	// idempotency remain the caller's responsibility.
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return withPersistenceLock(target, func() error {
		f, err := os.OpenFile(target, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		written, err := f.Write(data)
		if err != nil {
			_ = f.Close()
			return err
		}
		if written != len(data) {
			_ = f.Close()
			return io.ErrShortWrite
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return err
		}
		return f.Close()
	})
}
