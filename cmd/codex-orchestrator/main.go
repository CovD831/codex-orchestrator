package main

import (
	"errors"
	"fmt"
)

// cmdRunRoutine MUST stay in this file. runDocsDriftCheckerRoutine and
// runRoadmapNextTaskSuggesterRoutine read this file's source at runtime
// (sourcePath: cmd/codex-orchestrator/main.go) and extractRunnableRoutineIDs
// parses the `case "..."` lines of cmdRunRoutine to list runnable routines.
// Moving or renaming this function/file breaks those routines silently.

func cmdRunRoutine(args []string) error {
	if len(args) == 0 {
		return errors.New("run-routine requires a routine id")
	}
	switch args[0] {
	case "pr-reviewer":
		return cmdRunPRReviewerRoutine(args[1:])
	case "stale-task-rescuer":
		return cmdRunStaleTaskRescuerRoutine(args[1:])
	case "ci-fixer":
		return cmdRunCIFixerRoutine(args[1:])
	case "release-verifier":
		return cmdRunReleaseVerifierRoutine(args[1:])
	case "docs-drift-checker":
		return cmdRunDocsDriftCheckerRoutine(args[1:])
	case "evidence-label-auditor":
		return cmdRunEvidenceLabelAuditorRoutine(args[1:])
	case "orchestration-policy-auditor":
		return cmdRunOrchestrationPolicyAuditorRoutine(args[1:])
	case "roadmap-next-task-suggester":
		return cmdRunRoadmapNextTaskSuggesterRoutine(args[1:])
	case "budget-policy-report":
		return cmdRunBudgetPolicyReportRoutine(args[1:])
	default:
		return fmt.Errorf("unsupported routine %q", args[0])
	}
}
