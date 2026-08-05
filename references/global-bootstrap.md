# Global Bootstrap And Capability Fallback

Use this reference when the skill is installed under `$CODEX_HOME/skills`, when
the current repository has no orchestration state, or when Codex App cannot
provide every session/worktree capability.

## Scope And State Boundary

- Keep the skill and optional helper in the user's global installation.
- Keep ledger, events, package plans, status, context, and review artifacts in
  the target repository's `.codex-orchestrator/` directory.
- Never use the global skill directory as a project's ledger or worktree.
- Never overwrite an existing ledger with `--force` during bootstrap.
- Treat each repository as a separate orchestration boundary, even when the
  same global skill serves many repositories.

## Capability Matrix

| Available surface | Allowed behavior | Hard boundary |
|---|---|---|
| Codex App with a saved project and thread/worktree tools | Plan, dispatch isolated sessions, monitor, review, and close accepted work | Obtain user authority for dispatch, merge, push, cleanup, and live actions |
| Codex App without a saved project | Inspect repo truth and produce a read-only setup plan | Do not fabricate a pending worktree or create a session; ask the user to register/open the project |
| CLI or projectless chat without App thread tools | Use git and the optional helper for local/static state | Do not claim that a Codex App session was created or that worktree setup is complete |
| No git repository | Answer, inspect files, or request a repository | Do not dispatch worktree workers |
| Helper unavailable | Explain the missing optional durable-state layer | Do not silently replace ledger evidence with chat memory; offer global helper installation or remain read-only |

## First Project Bootstrap

1. Read repository rules, git status, worktrees, roadmap, and existing
   `.codex-orchestrator/` files before creating anything.
2. If `ledger.json` exists, load it and preserve its state. Do not reinitialize
   it merely because the skill is now global.
3. If the state directory is absent and the user has authorized orchestration,
   initialize only the target repository:

   ```bash
   codex-orchestrator init --project-root . \
     --ledger .codex-orchestrator/ledger.json --write-templates
   ```

4. If the directory is partial or malformed, stop with a concrete repair plan;
   do not use `--force` or delete files to make the first run look clean.
5. Verify the helper with `command -v codex-orchestrator` and verify the
   repository-local ledger before any dispatch. A successful helper init is
   local/static evidence, not proof that an App session exists.

## Global Installation And Updates

From a trusted checkout, install the skill globally with:

```bash
scripts/update-local.sh --skill-only
```

Install or refresh the optional helper separately with:

```bash
scripts/update-local.sh --with-helper
```

Ensure the helper's install directory is on `PATH`. After updating, run:

```bash
scripts/test-global-install.sh
```

The smoke test must use a temporary destination and confirm that the installed
package contains `SKILL.md`, its referenced resources, and UI metadata without
copying repository-local `.codex-orchestrator/` state.
