package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var helperVersion = "dev"

type stringList []string

func (s *stringList) String() string {
	return strings.Join(*s, ",")
}

func (s *stringList) Set(value string) error {
	*s = append(*s, value)
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		usage()
		return nil
	}
	switch args[0] {
	case "init":
		return cmdInit(args[1:])
	case "dispatch":
		return cmdDispatch(args[1:])
	case "run-mode":
		return cmdRunMode(args[1:])
	case "campaign":
		return cmdCampaign(args[1:])
	case "record-task":
		return cmdRecordTask(args[1:])
	case "append-event":
		return cmdAppendEvent(args[1:])
	case "observe":
		return cmdObserve(args[1:])
	case "heartbeat":
		return cmdHeartbeat(args[1:])
	case "status":
		return cmdStatus(args[1:])
	case "context":
		return cmdContext(args[1:])
	case "preflight":
		return cmdPreflight(args[1:])
	case "health":
		return cmdHealth(args[1:])
	case "watchdog":
		return cmdWatchdog(args[1:])
	case "pack":
		return cmdPack(args[1:])
	case "validate-routines":
		return cmdValidateRoutines(args[1:])
	case "run-routine":
		return cmdRunRoutine(args[1:])
	case "roadmap":
		return cmdRoadmap(args[1:])
	case "review":
		return cmdReview(args[1:])
	case "policy":
		return cmdPolicy(args[1:])
	case "eval":
		return cmdEval(args[1:])
	case "rules":
		return cmdRules(args[1:])
	case "misalignment":
		return cmdMisalignment(args[1:])
	case "record-routine-run":
		return cmdRecordRoutineRun(args[1:])
	case "self-update":
		return cmdSelfUpdate(args[1:])
	case "completion":
		return cmdCompletion(args[1:])
	case "version", "-v", "--version":
		fmt.Println(helperVersion)
		return nil
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func usage() {
	fmt.Printf("codex-orchestrator %s helper\n\n", helperVersion)
	fmt.Println(`Usage:

  codex-orchestrator init [--ledger PATH] [--project-root PATH] [--write-templates]
  codex-orchestrator dispatch record --task-id TASK --pending-worktree-id ID [--package-id PKG] [--branch BRANCH] [--allowed PATH] [--forbidden PATH] [--gate CMD] [--json]
  codex-orchestrator dispatch reconcile --task-id TASK [--branch BRANCH | --worktree PATH] [--json]
  codex-orchestrator run-mode set --dispatch-mode active|drain|paused [--note TEXT] [--json]
  codex-orchestrator campaign set --id ID --outcome TEXT --authority TEXT --exit-criterion TEXT [--status active|blocked|completed|user-paused] [--remaining-package PKG] [--current-package PKG] [--json]
  codex-orchestrator campaign status [--repo PATH] [--ledger PATH] [--json]
  codex-orchestrator campaign pause-check [--repo PATH] [--ledger PATH] [--json]
  codex-orchestrator record-task --id ID (--worktree PATH --branch BRANCH | --pending-worktree-id ID) [--package-id PKG] [--allowed PATH] [--forbidden PATH] [--gate CMD] [--max-runtime-minutes N] [--review-budget-minutes N] [--constraint TEXT] [--authority TEXT] [--user-instruction TEXT] [--evidence-boundary TEXT] [--package-switch-reason TEXT]
  codex-orchestrator append-event --type TYPE [--task-id ID] [--status STATUS] [--worktree PATH] [--branch BRANCH] [--pending-worktree-id ID] [--note TEXT]
  codex-orchestrator observe [--repo PATH] [--ledger PATH] [--json] [--reconcile --write] [--write-report PATH] [--write-summary PATH]
  codex-orchestrator heartbeat [--repo PATH] [--ledger PATH] [--interval 5m] [--missed-after 15m] [--count 0] [--check-only] [--write-report PATH]
  codex-orchestrator status [--repo PATH] [--ledger PATH] [--json] [--html] [--write-html PATH] [--write-summary PATH] [--write-report PATH] [--stale-after 15m]
  codex-orchestrator context [--repo PATH] [--ledger PATH] [--json] [--write-file PATH] [--write-report PATH] [--stale-after 15m]
  codex-orchestrator preflight [--repo PATH] [--ledger PATH] [--interval 20m] [--missed-after 45m] [--stale-after 15m] [--fail-on-warning] [--json] [--write-report PATH] [--write-summary PATH]
  codex-orchestrator health [--repo PATH] [--ledger PATH] [--json] [--write-report PATH] [--write-summary PATH] [--fail-on-warning]
  codex-orchestrator watchdog status [--repo PATH] [--label-suffix SUFFIX] [--json]
  codex-orchestrator pack merge-readiness --task-id TASK [--repo PATH] [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator pack consultation --task-id TASK [--repo PATH] [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator pack review --package-id PKG [--task-id TASK...] [--repo PATH] [--ledger PATH] [--output DIR] [--write-report PATH] [--json]
  codex-orchestrator pack acceptance --package-id PKG [--task-id TASK...] [--repo PATH] [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator pack status --package-id PKG [--task-id TASK...] [--repo PATH] [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator pack spec --package-id PKG [--repo PATH] [--ledger PATH] [--spec PATH] [--write-template PATH] [--write-report PATH] [--json]
  codex-orchestrator pack eval --package-id PKG [--task-id TASK...] [--repo PATH] [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator pack reconcile --package-id PKG [--task-id TASK...] [--repo PATH] [--ledger PATH] [--spec PATH] [--write-report PATH] [--json]
  codex-orchestrator review run --package-id PKG --reviewer pi|claude --pack DIR [--repo PATH] [--ledger PATH] [--write-report PATH] [--json] [--dry-run] [--timeout-minutes N | --timeout-seconds N]
  codex-orchestrator review import --package-id PKG --reviewer NAME --file PATH [--ledger PATH] [--task-id TASK] [--status passed|failed|blocked] [--p1 N] [--p2 N] [--json]
  codex-orchestrator review policy show|check [--repo PATH] [--config PATH] [--risk low|medium|high] [--task-count N] [--package-id PKG] [--json]
  codex-orchestrator validate-routines [--dir routines] [--json]
  codex-orchestrator run-routine pr-reviewer --task-id TASK [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator run-routine stale-task-rescuer --task-id TASK [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator run-routine ci-fixer --task-id TASK [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator run-routine release-verifier --tag TAG [--repo PATH] [--expected-asset NAME] [--write-report PATH] [--json]
  codex-orchestrator run-routine docs-drift-checker [--repo PATH] [--write-report PATH] [--json]
  codex-orchestrator run-routine evidence-label-auditor [--repo PATH] [--write-report PATH] [--json]
  codex-orchestrator run-routine orchestration-policy-auditor [--repo PATH] [--write-report PATH] [--json]
  codex-orchestrator run-routine roadmap-next-task-suggester [--repo PATH] [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator run-routine budget-policy-report [--repo PATH] [--ledger PATH] [--heartbeat-report PATH] [--write-report PATH] [--json]
  codex-orchestrator roadmap score [--repo PATH] [--config PATH] [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator policy check [--repo PATH] [--eval-dir PATH] [--write-report PATH] [--json]
  codex-orchestrator eval run [--suite orchestration-policy-auditor] [--repo PATH] [--eval-dir PATH] [--write-report PATH] [--json]
  codex-orchestrator eval draft-failure --id ID (--text TEXT | --text-file PATH | --from-review PATH) --expect OPA001=1 [--file README.md] [--suite orchestration-policy-auditor] [--repo PATH] [--write-report PATH] [--json]
  codex-orchestrator eval add-failure --id ID --text TEXT --expect OPA001=1 [--file README.md] [--suite orchestration-policy-auditor] [--repo PATH]
  codex-orchestrator rules propose (--from-review PATH | --text TEXT | --text-file PATH) [--write-report PATH] [--json]
  codex-orchestrator misalignment record --category CAT [--task-id TASK] [--package-id PKG] [--source TEXT] [--severity low|medium|high] [--status open|resolved|blocked] [--note TEXT] [--resolution TEXT] [--json]
  codex-orchestrator misalignment report [--repo PATH] [--ledger PATH] [--write-report PATH] [--json]
  codex-orchestrator record-routine-run --routine ID --status passed|failed|blocked [--task-id TASK] [--package-id PKG] [--reviewer NAME] [--report-path PATH]
  codex-orchestrator record-routine-run --report-json PATH
  codex-orchestrator self-update [--source PATH|--from-github] [--repo-url URL] [--cache-dir PATH] [--skill-only|--helper-only|--with-helper|--no-helper] [--dry-run] [--json]
  codex-orchestrator completion bash|zsh|fish
  codex-orchestrator version

This helper is conservative: it does not create Codex sessions, merge, push,
delete branches, or clean worktrees.`)
}

type SelfUpdatePlan struct {
	Command       string   `json:"command"`
	EvidenceLabel string   `json:"evidenceLabel"`
	Source        string   `json:"source"`
	Script        string   `json:"script"`
	Args          []string `json:"args"`
	DryRun        bool     `json:"dryRun"`
	WillRun       bool     `json:"willRun"`
	Notes         []string `json:"notes"`
}

func cmdSelfUpdate(args []string) error {
	fs := flag.NewFlagSet("self-update", flag.ExitOnError)
	source := fs.String("source", "", "repository checkout or installed skill directory containing scripts/update-local.sh")
	fromGitHub := fs.Bool("from-github", false, "fetch the latest source into a local cache before updating")
	repoURL := fs.String("repo-url", "https://github.com/indiekitai/codex-orchestrator.git", "git repository URL used with --from-github")
	cacheDir := fs.String("cache-dir", defaultSelfUpdateCacheDir(), "source cache directory used with --from-github")
	skillOnly := fs.Bool("skill-only", false, "only sync the installed Codex App skill")
	helperOnly := fs.Bool("helper-only", false, "only rebuild the helper")
	withHelper := fs.Bool("with-helper", false, "force helper rebuild after skill sync")
	noHelper := fs.Bool("no-helper", false, "sync skill without rebuilding helper")
	dryRun := fs.Bool("dry-run", false, "print the update plan without running it")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	selected := 0
	for _, value := range []bool{*skillOnly, *helperOnly, *withHelper, *noHelper} {
		if value {
			selected++
		}
	}
	if selected > 1 {
		return errors.New("self-update accepts only one of --skill-only, --helper-only, --with-helper, or --no-helper")
	}
	if *source != "" && *fromGitHub {
		return errors.New("self-update accepts only one source mode: --source or --from-github")
	}
	resolvedSource := ""
	notes := []string{
		"Updates the local Codex skill and optional helper from an existing checkout or installed skill directory.",
		"Does not dispatch sessions, mutate project ledgers, merge, push, release, or clean worktrees.",
	}
	var err error
	if *fromGitHub {
		if *dryRun {
			resolvedSource = expandPath(*cacheDir)
			if abs, absErr := filepath.Abs(resolvedSource); absErr == nil {
				resolvedSource = abs
			}
			notes = append(notes, "Dry run only: would fetch the GitHub repository into the local source cache before updating.")
		} else {
			var gitNotes []string
			resolvedSource, gitNotes, err = prepareSelfUpdateSourceFromGit(*repoURL, *cacheDir)
			if err != nil {
				return err
			}
			notes = append(notes, gitNotes...)
		}
	} else {
		resolvedSource, err = resolveSelfUpdateSource(*source)
	}
	if err != nil {
		return err
	}
	script := filepath.Join(resolvedSource, "scripts", "update-local.sh")
	scriptArgs := selfUpdateScriptArgs(*skillOnly, *helperOnly, *withHelper, *noHelper)
	plan := SelfUpdatePlan{
		Command:       "self-update",
		EvidenceLabel: "local/static",
		Source:        resolvedSource,
		Script:        script,
		Args:          scriptArgs,
		DryRun:        *dryRun,
		WillRun:       !*dryRun,
		Notes:         notes,
	}
	if *dryRun {
		if *jsonOut {
			return printJSON(plan)
		}
		printSelfUpdatePlan(plan)
		return nil
	}
	cmd := exec.Command(script, scriptArgs...)
	cmd.Dir = resolvedSource
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("self-update failed: %w", err)
	}
	if *jsonOut {
		return printJSON(plan)
	}
	fmt.Println("Self-update complete.")
	fmt.Println("Evidence: local/static update smoke only; no project ledger or orchestration action was performed.")
	return nil
}

func printSelfUpdatePlan(plan SelfUpdatePlan) {
	fmt.Println("Self-update plan")
	fmt.Printf("Source: %s\n", plan.Source)
	fmt.Printf("Script: %s\n", plan.Script)
	if len(plan.Args) > 0 {
		fmt.Printf("Args: %s\n", strings.Join(plan.Args, " "))
	} else {
		fmt.Println("Args: (none)")
	}
	for _, note := range plan.Notes {
		fmt.Printf("- %s\n", note)
	}
}

func selfUpdateScriptArgs(skillOnly, helperOnly, withHelper, noHelper bool) []string {
	switch {
	case skillOnly:
		return []string{"--skill-only"}
	case helperOnly:
		return []string{"--helper-only"}
	case withHelper:
		return []string{"--with-helper"}
	case noHelper:
		return []string{"--no-helper"}
	default:
		return nil
	}
}

func resolveSelfUpdateSource(explicit string) (string, error) {
	candidates := []string{}
	if explicit != "" {
		candidates = append(candidates, explicit)
	} else {
		if cwd, err := os.Getwd(); err == nil {
			candidates = append(candidates, cwd)
		}
		codexHome := os.Getenv("CODEX_HOME")
		if codexHome == "" {
			if home, err := os.UserHomeDir(); err == nil {
				codexHome = filepath.Join(home, ".codex")
			}
		}
		if codexHome != "" {
			candidates = append(candidates, filepath.Join(codexHome, "skills", "codex-orchestrator"))
		}
	}
	for _, candidate := range candidates {
		resolved := expandPath(candidate)
		if abs, err := filepath.Abs(resolved); err == nil {
			resolved = abs
		}
		script := filepath.Join(resolved, "scripts", "update-local.sh")
		if fileExists(script) {
			return resolved, nil
		}
	}
	if explicit != "" {
		return "", fmt.Errorf("self-update source does not contain scripts/update-local.sh: %s", explicit)
	}
	return "", errors.New("self-update could not find scripts/update-local.sh in the current directory or installed skill; run from the repository checkout or pass --source")
}

func defaultSelfUpdateCacheDir() string {
	if value := os.Getenv("CODEX_ORCHESTRATOR_UPDATE_CACHE"); value != "" {
		return value
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".cache", "codex-orchestrator", "source")
	}
	return filepath.Join(os.TempDir(), "codex-orchestrator-source")
}

func prepareSelfUpdateSourceFromGit(repoURL string, cacheDir string) (string, []string, error) {
	if repoURL == "" {
		return "", nil, errors.New("self-update --from-github requires --repo-url")
	}
	resolvedCache := expandPath(cacheDir)
	if abs, err := filepath.Abs(resolvedCache); err == nil {
		resolvedCache = abs
	}
	notes := []string{}
	if !fileExists(filepath.Join(resolvedCache, ".git")) {
		if err := os.RemoveAll(resolvedCache); err != nil {
			return "", nil, fmt.Errorf("could not reset source cache %s: %w", resolvedCache, err)
		}
		if err := os.MkdirAll(filepath.Dir(resolvedCache), 0o755); err != nil {
			return "", nil, fmt.Errorf("could not create source cache parent: %w", err)
		}
		cmd := exec.Command("git", "clone", "--depth", "1", repoURL, resolvedCache)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", nil, fmt.Errorf("git clone update source failed: %w\n%s", err, strings.TrimSpace(string(out)))
		}
		notes = append(notes, "Cloned latest source into local update cache: "+resolvedCache)
	} else {
		fetch := exec.Command("git", "-C", resolvedCache, "fetch", "--depth", "1", "origin", "main")
		if out, err := fetch.CombinedOutput(); err != nil {
			return "", nil, fmt.Errorf("git fetch update source failed: %w\n%s", err, strings.TrimSpace(string(out)))
		}
		reset := exec.Command("git", "-C", resolvedCache, "reset", "--hard", "FETCH_HEAD")
		if out, err := reset.CombinedOutput(); err != nil {
			return "", nil, fmt.Errorf("git reset update source failed: %w\n%s", err, strings.TrimSpace(string(out)))
		}
		notes = append(notes, "Refreshed local update cache from origin/main: "+resolvedCache)
	}
	if !fileExists(filepath.Join(resolvedCache, "scripts", "update-local.sh")) {
		return "", nil, fmt.Errorf("updated source cache does not contain scripts/update-local.sh: %s", resolvedCache)
	}
	return resolvedCache, notes, nil
}

func cmdCompletion(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: codex-orchestrator completion bash|zsh|fish")
	}
	switch args[0] {
	case "bash":
		fmt.Print(completionBash())
	case "zsh":
		fmt.Print(completionZsh())
	case "fish":
		fmt.Print(completionFish())
	default:
		return fmt.Errorf("unsupported shell %q; expected bash, zsh, or fish", args[0])
	}
	return nil
}

func completionBash() string {
	return `# bash completion for codex-orchestrator
_codex_orchestrator()
{
  local cur prev commands routines
  COMPREPLY=()
  cur="${COMP_WORDS[COMP_CWORD]}"
  prev="${COMP_WORDS[COMP_CWORD-1]}"
  commands="init dispatch run-mode record-task append-event observe heartbeat status preflight health watchdog pack review validate-routines run-routine roadmap policy eval rules misalignment record-routine-run self-update completion version help"
  routines="pr-reviewer stale-task-rescuer ci-fixer release-verifier docs-drift-checker evidence-label-auditor orchestration-policy-auditor roadmap-next-task-suggester budget-policy-report"

  case "$prev" in
    codex-orchestrator)
      COMPREPLY=( $(compgen -W "$commands" -- "$cur") )
      return 0
      ;;
    run-routine)
      COMPREPLY=( $(compgen -W "$routines" -- "$cur") )
      return 0
      ;;
    dispatch)
      COMPREPLY=( $(compgen -W "record reconcile" -- "$cur") )
      return 0
      ;;
    run-mode)
      COMPREPLY=( $(compgen -W "set" -- "$cur") )
      return 0
      ;;
    pack)
      COMPREPLY=( $(compgen -W "merge-readiness consultation review acceptance status" -- "$cur") )
      return 0
      ;;
    watchdog)
      COMPREPLY=( $(compgen -W "status" -- "$cur") )
      return 0
      ;;
    review)
      COMPREPLY=( $(compgen -W "run import" -- "$cur") )
      return 0
      ;;
    roadmap)
      COMPREPLY=( $(compgen -W "score" -- "$cur") )
      return 0
      ;;
    misalignment)
      COMPREPLY=( $(compgen -W "record report" -- "$cur") )
      return 0
      ;;
    completion)
      COMPREPLY=( $(compgen -W "bash zsh fish" -- "$cur") )
      return 0
      ;;
  esac

  case "${COMP_WORDS[1]}" in
    init)
      COMPREPLY=( $(compgen -W "--ledger --project-root --default-branch --remote --push-policy --max-concurrency --force --write-templates --help" -- "$cur") )
      ;;
    dispatch)
      if [[ ${COMP_WORDS[2]} == "record" ]]; then
        COMPREPLY=( $(compgen -W "--repo --ledger --events --task-id --title --package-id --thread-id --pending-worktree-id --worktree --branch --base-commit --allowed --forbidden --gate --evidence --evidence-note --max-runtime-minutes --review-budget-minutes --budget-note --json --help" -- "$cur") )
      elif [[ ${COMP_WORDS[2]} == "reconcile" ]]; then
        COMPREPLY=( $(compgen -W "--repo --ledger --events --task-id --worktree --branch --status --json --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "record reconcile" -- "$cur") )
      fi
      ;;
    run-mode)
      if [[ ${COMP_WORDS[2]} == "set" ]]; then
        COMPREPLY=( $(compgen -W "--repo --ledger --dispatch-mode --note --json --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "set" -- "$cur") )
      fi
      ;;
    record-task)
      COMPREPLY=( $(compgen -W "--ledger --id --title --package-id --thread-id --pending-worktree-id --worktree --branch --base-commit --allowed --forbidden --gate --evidence --max-runtime-minutes --review-budget-minutes --budget-note --constraint --authority --user-instruction --evidence-boundary --package-switch-reason --help" -- "$cur") )
      ;;
    append-event)
      COMPREPLY=( $(compgen -W "--ledger --type --task-id --status --pending-worktree-id --worktree --branch --note --help" -- "$cur") )
      ;;
    observe)
      COMPREPLY=( $(compgen -W "--repo --ledger --json --reconcile --write --write-report --write-summary --stale-after --help" -- "$cur") )
      ;;
    status)
      COMPREPLY=( $(compgen -W "--repo --ledger --json --html --write-html --write-summary --write-report --stale-after --help" -- "$cur") )
      ;;
    preflight)
      COMPREPLY=( $(compgen -W "--repo --ledger --interval --missed-after --stale-after --fail-on-warning --json --write-report --write-summary --help" -- "$cur") )
      ;;
    watchdog)
      if [[ ${COMP_WORDS[2]} == "status" ]]; then
        COMPREPLY=( $(compgen -W "--repo --label-suffix --json --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "status" -- "$cur") )
      fi
      ;;
    pack)
      if [[ ${COMP_WORDS[2]} == "merge-readiness" ]]; then
        COMPREPLY=( $(compgen -W "--repo --ledger --task-id --write-report --json --help" -- "$cur") )
      elif [[ ${COMP_WORDS[2]} == "consultation" ]]; then
        COMPREPLY=( $(compgen -W "--repo --ledger --task-id --write-report --json --help" -- "$cur") )
      elif [[ ${COMP_WORDS[2]} == "review" ]]; then
        COMPREPLY=( $(compgen -W "--repo --ledger --package-id --task-id --output --write-report --json --help" -- "$cur") )
      elif [[ ${COMP_WORDS[2]} == "acceptance" || ${COMP_WORDS[2]} == "status" ]]; then
        COMPREPLY=( $(compgen -W "--repo --ledger --package-id --task-id --write-report --json --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "merge-readiness consultation review acceptance status" -- "$cur") )
      fi
      ;;
    review)
      if [[ ${COMP_WORDS[2]} == "run" ]]; then
        COMPREPLY=( $(compgen -W "--repo --ledger --package-id --reviewer --pack --write-report --json --dry-run --timeout-minutes --timeout-seconds --help" -- "$cur") )
      elif [[ ${COMP_WORDS[2]} == "import" ]]; then
        COMPREPLY=( $(compgen -W "--ledger --package-id --reviewer --file --task-id --status --p0 --p1 --p2 --p3 --other-findings --json --help" -- "$cur") )
      elif [[ ${COMP_WORDS[2]} == "policy" ]]; then
        COMPREPLY=( $(compgen -W "show check --repo --config --risk --task-count --package-id --write-report --json --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "run import policy" -- "$cur") )
      fi
      ;;
    heartbeat)
      COMPREPLY=( $(compgen -W "--repo --ledger --interval --missed-after --count --check-only --write-report --write-summary --help" -- "$cur") )
      ;;
    validate-routines)
      COMPREPLY=( $(compgen -W "--dir --json --help" -- "$cur") )
      ;;
    run-routine)
      COMPREPLY=( $(compgen -W "--ledger --task-id --repo --tag --expected-asset --heartbeat-report --write-report --json --help" -- "$cur") )
      ;;
    roadmap)
      if [[ ${COMP_WORDS[2]} == "score" ]]; then
        COMPREPLY=( $(compgen -W "--repo --config --ledger --write-report --json --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "score" -- "$cur") )
      fi
      ;;
    policy)
      if [[ ${COMP_WORDS[2]} == "check" ]]; then
        COMPREPLY=( $(compgen -W "--repo --eval-dir --write-report --json --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "check" -- "$cur") )
      fi
      ;;
    eval)
      if [[ ${COMP_WORDS[2]} == "run" ]]; then
        COMPREPLY=( $(compgen -W "--suite --repo --eval-dir --write-report --json --help" -- "$cur") )
      elif [[ ${COMP_WORDS[2]} == "draft-failure" ]]; then
        COMPREPLY=( $(compgen -W "--suite --repo --eval-dir --id --description --file --from-review --text --text-file --expect --write-report --json --help" -- "$cur") )
      elif [[ ${COMP_WORDS[2]} == "add-failure" ]]; then
        COMPREPLY=( $(compgen -W "--suite --repo --eval-dir --id --description --file --text --text-file --expect --force --json --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "run draft-failure add-failure" -- "$cur") )
      fi
      ;;
    rules)
      if [[ ${COMP_WORDS[2]} == "propose" ]]; then
        COMPREPLY=( $(compgen -W "--from-review --text --text-file --write-report --json --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "propose" -- "$cur") )
      fi
      ;;
    misalignment)
      if [[ ${COMP_WORDS[2]} == "record" ]]; then
        COMPREPLY=( $(compgen -W "--repo --ledger --events --category --source --task-id --package-id --severity --status --evidence-label --note --resolution --json --help" -- "$cur") )
      elif [[ ${COMP_WORDS[2]} == "report" ]]; then
        COMPREPLY=( $(compgen -W "--repo --ledger --write-report --json --help" -- "$cur") )
      else
        COMPREPLY=( $(compgen -W "record report" -- "$cur") )
      fi
      ;;
    record-routine-run)
      COMPREPLY=( $(compgen -W "--ledger --routine --status --task-id --package-id --reviewer --report-path --evidence-local --evidence-proxy --evidence-direct --evidence-blocked --action --next --needs-human --blocked-reason --report-json --help" -- "$cur") )
      ;;
    self-update)
      COMPREPLY=( $(compgen -W "--source --from-github --repo-url --cache-dir --skill-only --helper-only --with-helper --no-helper --dry-run --json --help" -- "$cur") )
      ;;
  esac
}
complete -F _codex_orchestrator codex-orchestrator
`
}

func completionZsh() string {
	return `#compdef codex-orchestrator

local -a commands routines
commands=(
  'init:initialize a project-local ledger'
  'dispatch:record or reconcile App-first dispatch setup'
  'run-mode:set run-level orchestration dispatch mode'
  'record-task:record a delegated task'
  'append-event:append a task or heartbeat event'
  'observe:inspect ledger and worktree state'
  'heartbeat:run observe on an interval and write reports'
  'status:print ledger status'
  'preflight:check hands-off readiness before walking away'
  'health:audit local orchestrator installation and project state'
  'watchdog:inspect macOS external watchdog status'
  'pack:generate local/static handoff artifacts'
  'review:run or import external model reviewer reports'
  'validate-routines:validate routine specs'
  'run-routine:run a read-only routine'
  'roadmap:score local/static roadmap candidates'
  'policy:run policy and eval checks'
  'eval:run local eval fixtures'
  'rules:propose review-only rule updates'
  'misalignment:record and report orchestration misalignment events'
  'record-routine-run:record a routine report in the ledger'
  'self-update:update the installed local skill and optional helper'
  'completion:print shell completion'
  'version:print helper version'
  'help:show help'
)
routines=(
  'pr-reviewer'
  'stale-task-rescuer'
  'ci-fixer'
  'release-verifier'
  'docs-drift-checker'
  'evidence-label-auditor'
  'orchestration-policy-auditor'
  'roadmap-next-task-suggester'
  'budget-policy-report'
)

_arguments -C \
  '1:command:->command' \
  '*::arg:->args'

case $state in
  command)
    _describe 'command' commands
    ;;
  args)
    case $words[2] in
      run-routine)
        if (( CURRENT == 3 )); then
          _describe 'routine' routines
        else
          _values 'options' --ledger --task-id --repo --tag --expected-asset --heartbeat-report --write-report --json --help
        fi
        ;;
      policy)
        if (( CURRENT == 3 )); then
          _values 'subcommand' check
        else
          _values 'options' --repo --eval-dir --write-report --json --help
        fi
        ;;
      roadmap)
        if (( CURRENT == 3 )); then
          _values 'subcommand' score
        else
          _values 'options' --repo --config --ledger --write-report --json --help
        fi
        ;;
      eval)
        if (( CURRENT == 3 )); then
          _values 'subcommand' run draft-failure add-failure
        elif [[ $words[3] == "draft-failure" ]]; then
          _values 'options' --suite --repo --eval-dir --id --description --file --from-review --text --text-file --expect --write-report --json --help
        elif [[ $words[3] == "add-failure" ]]; then
          _values 'options' --suite --repo --eval-dir --id --description --file --text --text-file --expect --force --json --help
        else
          _values 'options' --suite --repo --eval-dir --write-report --json --help
        fi
        ;;
      rules)
        if (( CURRENT == 3 )); then
          _values 'subcommand' propose
        else
          _values 'options' --from-review --text --text-file --write-report --json --help
        fi
        ;;
      misalignment)
        if (( CURRENT == 3 )); then
          _values 'subcommand' record report
        elif [[ $words[3] == "record" ]]; then
          _values 'options' --repo --ledger --events --category --source --task-id --package-id --severity --status --evidence-label --note --resolution --json --help
        else
          _values 'options' --repo --ledger --write-report --json --help
        fi
        ;;
      completion)
        _values 'shell' bash zsh fish
        ;;
      init)
        _values 'options' --ledger --project-root --default-branch --remote --push-policy --max-concurrency --force --write-templates --help
        ;;
      dispatch)
        if (( CURRENT == 3 )); then
          _values 'subcommand' record reconcile
        elif [[ $words[3] == "record" ]]; then
          _values 'options' --repo --ledger --events --task-id --title --package-id --thread-id --pending-worktree-id --worktree --branch --base-commit --allowed --forbidden --gate --evidence --evidence-note --max-runtime-minutes --review-budget-minutes --budget-note --json --help
        else
          _values 'options' --repo --ledger --events --task-id --worktree --branch --status --json --help
        fi
        ;;
      run-mode)
        if (( CURRENT == 3 )); then
          _values 'subcommand' set
        else
          _values 'options' --repo --ledger --dispatch-mode --note --json --help
        fi
        ;;
      pack)
        if (( CURRENT == 3 )); then
          _values 'subcommand' merge-readiness consultation review acceptance status
        elif [[ $words[3] == "review" ]]; then
          _values 'options' --repo --ledger --package-id --task-id --output --write-report --json --help
        elif [[ $words[3] == "acceptance" || $words[3] == "status" ]]; then
          _values 'options' --repo --ledger --package-id --task-id --write-report --json --help
        else
          _values 'options' --repo --ledger --task-id --write-report --json --help
        fi
        ;;
      review)
        if (( CURRENT == 3 )); then
          _values 'subcommand' run import policy
        elif [[ $words[3] == "run" ]]; then
          _values 'options' --repo --ledger --package-id --reviewer --pack --write-report --json --dry-run --timeout-minutes --timeout-seconds --help
        elif [[ $words[3] == "policy" ]]; then
          _values 'subcommand' show check
        else
          _values 'options' --ledger --package-id --reviewer --file --task-id --status --p0 --p1 --p2 --p3 --other-findings --json --help
        fi
        ;;
      record-task)
        _values 'options' --ledger --id --title --package-id --thread-id --pending-worktree-id --worktree --branch --base-commit --allowed --forbidden --gate --evidence --max-runtime-minutes --review-budget-minutes --budget-note --constraint --authority --user-instruction --evidence-boundary --package-switch-reason --help
        ;;
      append-event)
        _values 'options' --ledger --type --task-id --status --pending-worktree-id --worktree --branch --note --help
        ;;
      observe)
        _values 'options' --repo --ledger --json --reconcile --write --write-report --write-summary --stale-after --help
        ;;
      status)
        _values 'options' --repo --ledger --json --html --write-html --write-summary --write-report --stale-after --help
        ;;
      preflight)
        _values 'options' --repo --ledger --interval --missed-after --stale-after --fail-on-warning --json --write-report --write-summary --help
        ;;
      watchdog)
        if (( CURRENT == 3 )); then
          _values 'subcommand' status
        else
          _values 'options' --repo --label-suffix --json --help
        fi
        ;;
      heartbeat)
        _values 'options' --repo --ledger --interval --missed-after --count --check-only --write-report --write-summary --help
        ;;
      validate-routines)
        _values 'options' --dir --json --help
        ;;
      record-routine-run)
        _values 'options' --ledger --routine --status --task-id --package-id --reviewer --report-path --evidence-local --evidence-proxy --evidence-direct --evidence-blocked --action --next --needs-human --blocked-reason --report-json --help
        ;;
      self-update)
        _values 'options' --source --from-github --repo-url --cache-dir --skill-only --helper-only --with-helper --no-helper --dry-run --json --help
        ;;
    esac
    ;;
esac
`
}

func completionFish() string {
	return `# fish completion for codex-orchestrator
complete -c codex-orchestrator -f
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'init' -d 'Initialize a project-local ledger'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'dispatch' -d 'Record or reconcile App-first dispatch setup'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'run-mode' -d 'Set run-level orchestration dispatch mode'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'record-task' -d 'Record a delegated task'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'append-event' -d 'Append a task or heartbeat event'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'observe' -d 'Inspect ledger and worktree state'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'heartbeat' -d 'Run observe on an interval and write reports'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'status' -d 'Print ledger status'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'preflight' -d 'Check hands-off readiness before walking away'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'health' -d 'Audit local orchestrator installation and project state'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'watchdog' -d 'Inspect macOS external watchdog status'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'pack' -d 'Generate local/static handoff artifacts'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'review' -d 'Run or import external model reviewer reports'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'validate-routines' -d 'Validate routine specs'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'run-routine' -d 'Run a read-only routine'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'policy' -d 'Run policy and eval checks'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'eval' -d 'Run local eval fixtures'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'rules' -d 'Propose review-only rule updates'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'misalignment' -d 'Record and report orchestration misalignment events'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'record-routine-run' -d 'Record a routine report in the ledger'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'self-update' -d 'Update the installed local skill and optional helper'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'completion' -d 'Print shell completion'
complete -c codex-orchestrator -n '__fish_use_subcommand' -a 'version' -d 'Print helper version'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from run-routine' -a 'pr-reviewer stale-task-rescuer ci-fixer release-verifier docs-drift-checker evidence-label-auditor orchestration-policy-auditor roadmap-next-task-suggester budget-policy-report'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from dispatch' -a 'record reconcile'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from run-mode' -a 'set'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from watchdog' -a 'status'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from pack' -a 'merge-readiness consultation review acceptance status'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from review' -a 'run import policy'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from policy' -a 'check'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from eval' -a 'run draft-failure add-failure'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from rules' -a 'propose'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from misalignment' -a 'record report'
complete -c codex-orchestrator -n '__fish_seen_subcommand_from completion' -a 'bash zsh fish'
complete -c codex-orchestrator -l ledger -d 'Ledger path'
complete -c codex-orchestrator -l json -d 'Print JSON'
complete -c codex-orchestrator -l html -d 'Print local/static HTML status page'
complete -c codex-orchestrator -l write-html -d 'Write local/static HTML status page'
complete -c codex-orchestrator -l write-report -d 'Write JSON report'
complete -c codex-orchestrator -l write-summary -d 'Write Markdown summary'
complete -c codex-orchestrator -l reconcile -d 'Reconcile deterministic observe truth into ledger'
complete -c codex-orchestrator -l write -d 'Allow observe reconciliation to mutate ledger/events'
complete -c codex-orchestrator -l stale-after -d 'Stale threshold'
complete -c codex-orchestrator -l task-id -d 'Task id'
complete -c codex-orchestrator -l pending-worktree-id -d 'Opaque Codex App pending worktree setup id'
complete -c codex-orchestrator -l source -d 'Self-update source checkout or installed skill directory'
complete -c codex-orchestrator -l from-github -d 'Fetch latest source into local cache before self-update'
complete -c codex-orchestrator -l repo-url -d 'Git repository URL used with --from-github'
complete -c codex-orchestrator -l cache-dir -d 'Source cache directory used with --from-github'
complete -c codex-orchestrator -l skill-only -d 'Only sync the installed Codex App skill'
complete -c codex-orchestrator -l helper-only -d 'Only rebuild the helper'
complete -c codex-orchestrator -l with-helper -d 'Force helper rebuild during self-update'
complete -c codex-orchestrator -l no-helper -d 'Do not rebuild the helper during self-update'
complete -c codex-orchestrator -l worktree -d 'Task worktree path'
complete -c codex-orchestrator -l branch -d 'Task branch'
complete -c codex-orchestrator -l repo -d 'Repository path'
complete -c codex-orchestrator -l tag -d 'Release tag'
complete -c codex-orchestrator -l expected-asset -d 'Expected release asset'
complete -c codex-orchestrator -l heartbeat-report -d 'Optional heartbeat report path'
complete -c codex-orchestrator -l interval -d 'Heartbeat/preflight interval'
complete -c codex-orchestrator -l missed-after -d 'Missed heartbeat threshold'
complete -c codex-orchestrator -l check-only -d 'Inspect heartbeat gap without appending heartbeat event'
complete -c codex-orchestrator -l fail-on-warning -d 'Exit non-zero when preflight returns warning'
complete -c codex-orchestrator -l label-suffix -d 'macOS watchdog LaunchAgent label suffix'
complete -c codex-orchestrator -l package-id -d 'Feature package id'
complete -c codex-orchestrator -l reviewer -d 'External reviewer name'
complete -c codex-orchestrator -l pack -d 'Review pack directory'
complete -c codex-orchestrator -l output -d 'Output directory'
complete -c codex-orchestrator -l dry-run -d 'Print runner command without invoking reviewer'
complete -c codex-orchestrator -l dispatch-mode -d 'Run-level dispatch mode: active, drain, or paused'
complete -c codex-orchestrator -l write-templates -d 'Write starter project orchestration templates'
complete -c codex-orchestrator -l from-review -d 'Read local review text from a Markdown/text file'
complete -c codex-orchestrator -l constraint -d 'Task constraint or boundary'
complete -c codex-orchestrator -l authority -d 'Task source-of-truth authority'
complete -c codex-orchestrator -l user-instruction -d 'Latest user instruction snapshot'
complete -c codex-orchestrator -l evidence-boundary -d 'Evidence boundary for this task'
complete -c codex-orchestrator -l package-switch-reason -d 'Reason this task is allowed in the package lane'
`
}
