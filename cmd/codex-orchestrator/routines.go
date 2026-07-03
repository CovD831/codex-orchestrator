package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type githubReleaseView struct {
	TagName         string               `json:"tagName"`
	IsPrerelease    bool                 `json:"isPrerelease"`
	IsDraft         bool                 `json:"isDraft"`
	URL             string               `json:"url"`
	TargetCommitish string               `json:"targetCommitish"`
	Assets          []githubReleaseAsset `json:"assets"`
}

type githubReleaseAsset struct {
	Name string `json:"name"`
}

func cmdRunStaleTaskRescuerRoutine(args []string) error {
	fs := flag.NewFlagSet("run-routine stale-task-rescuer", flag.ExitOnError)
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	taskID := fs.String("task-id", "", "task id to inspect")
	writeReport := fs.String("write-report", "", "write routine report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *taskID == "" {
		return errors.New("run-routine stale-task-rescuer requires --task-id")
	}
	report, err := runStaleTaskRescuerRoutine(*ledgerPath, *taskID)
	if err != nil {
		return err
	}
	if err := validateRoutineRunReport(report); err != nil {
		return err
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || *writeReport == "" {
		return printJSON(report)
	}
	fmt.Printf("Wrote routine report: %s\n", *writeReport)
	return nil
}

func runStaleTaskRescuerRoutine(ledgerPath string, taskID string) (RoutineRunReport, error) {
	report := RoutineRunReport{
		RoutineID: "stale-task-rescuer",
		TaskID:    taskID,
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Loaded ledger task record",
		},
		NeedsHuman:          false,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked stale-task-rescuer precondition, then rerun the routine.",
	}
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return report, err
	}
	taskIndex := findTaskIndex(ledger.Tasks, taskID)
	if taskIndex < 0 {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Task not found in ledger: "+taskID)
		report.BlockedReason = "task not found in ledger"
		return report, nil
	}
	task := ledger.Tasks[taskIndex]
	report.Evidence["local"] = append(report.Evidence["local"], "Task exists in ledger: "+task.ID)
	if task.Status != "" {
		report.Evidence["local"] = append(report.Evidence["local"], "Ledger task status: "+task.Status)
	} else {
		report.Evidence["local"] = append(report.Evidence["local"], "Ledger task status is empty.")
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Last observation: "+formatOptionalStringMap(task.LastObservation))
	report.Evidence["local"] = append(report.Evidence["local"], "Task history: "+formatTaskHistory(task.History, 3))
	report.ActionsTaken = append(report.ActionsTaken, "Inspected ledger status, last observation, and task history")

	if task.Worktree == "" {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Ledger task has no worktree path.")
		report.ActionsTaken = append(report.ActionsTaken, "Checked task worktree path")
		report.BlockedReason = "task worktree path is missing"
		return report, nil
	}
	worktree := expandPath(task.Worktree)
	if info, err := os.Stat(worktree); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Worktree does not exist: %s", worktree))
		report.ActionsTaken = append(report.ActionsTaken, "Checked task worktree path")
		report.BlockedReason = "task worktree is missing"
		return report, nil
	} else if !info.IsDir() {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Worktree path is not a directory: %s", worktree))
		report.ActionsTaken = append(report.ActionsTaken, "Checked task worktree path")
		report.BlockedReason = "task worktree path is not a directory"
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Worktree exists: "+worktree)
	report.ActionsTaken = append(report.ActionsTaken, "Inspected task worktree git state read-only")

	statusOut, err := gitOutput(worktree, "status", "--short", "--branch")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git status --short --branch failed: "+err.Error())
		report.BlockedReason = "could not inspect task worktree git status"
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git status --short --branch:\n"+statusOut)

	branch := currentBranch(statusOut)
	if task.Branch != "" {
		if branch == "" {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Expected branch "+task.Branch+", but current branch could not be determined.")
			report.BlockedReason = "could not determine current branch"
			return report, nil
		}
		if branch != task.Branch {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Expected branch %s, found %s.", task.Branch, branch))
			report.BlockedReason = "task worktree branch does not match ledger branch"
			return report, nil
		}
		report.Evidence["local"] = append(report.Evidence["local"], "Branch matches ledger branch: "+branch)
	}

	logOut, err := gitOutput(worktree, "log", "--oneline", "-3")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git log --oneline -3 failed: "+err.Error())
		report.BlockedReason = "could not inspect task branch history"
		return report, nil
	}
	if logOut == "" {
		logOut = "(no commits)"
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git log --oneline -3:\n"+logOut)
	report.ActionsTaken = append(report.ActionsTaken, "Inspected recent task branch commits")

	base := strings.TrimSpace(task.BaseCommit)
	if base == "" || allZeros(base) {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Task has no comparable baseCommit.")
		report.BlockedReason = "task baseCommit is missing"
		return report, nil
	}

	if hasDirtyChanges(statusOut) {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], "Worktree has uncommitted changes; routine is read-only and did not stage, commit, or modify them.")
		addOptionalGitEvidence(&report, worktree, "diff", "--name-status")
		addOptionalGitEvidence(&report, worktree, "diff", "--cached", "--name-status")
		addOptionalGitEvidence(&report, worktree, "ls-files", "--others", "--exclude-standard")
		report.ActionsTaken = append(report.ActionsTaken, "Captured local uncommitted change evidence without modifying the worktree")
		report.NextSuggestedAction = "Return to the same worker or perform a same-task takeover to preserve and finish the local diff; do not dispatch unrelated work over this task."
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Worktree is clean.")

	countOut, err := gitOutput(worktree, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git rev-list --count "+base+"..HEAD failed: "+err.Error())
		report.BlockedReason = "could not compare task branch with baseCommit"
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git rev-list --count "+base+"..HEAD: "+countOut)
	if strings.TrimSpace(countOut) == "0" {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], "Clean worktree has no commits after baseCommit.")
		report.NextSuggestedAction = "Return to the same worker or same-task takeover to determine whether the task is still active, empty, or should be explicitly abandoned; do not dispatch unrelated work as a substitute."
		return report, nil
	}

	nameStatusOut, err := gitOutput(worktree, "diff", "--name-status", base+"..HEAD")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git diff --name-status "+base+"..HEAD failed: "+err.Error())
		report.BlockedReason = "could not inspect task branch diff"
		return report, nil
	}
	if nameStatusOut == "" {
		nameStatusOut = "(no changed files)"
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git diff --name-status "+base+"..HEAD:\n"+nameStatusOut)
	report.ActionsTaken = append(report.ActionsTaken, "Checked committed file list against baseCommit")

	report.Status = "passed"
	report.BlockedReason = ""
	report.NextSuggestedAction = "Run orchestrator review of the committed diff before any merge, cleanup, or ledger status change."
	return report, nil
}

func cmdRunCIFixerRoutine(args []string) error {
	fs := flag.NewFlagSet("run-routine ci-fixer", flag.ExitOnError)
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	taskID := fs.String("task-id", "", "task id to inspect")
	writeReport := fs.String("write-report", "", "write routine report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *taskID == "" {
		return errors.New("run-routine ci-fixer requires --task-id")
	}
	report, err := runCIFixerRoutine(*ledgerPath, *taskID)
	if err != nil {
		return err
	}
	if err := validateRoutineRunReport(report); err != nil {
		return err
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || *writeReport == "" {
		return printJSON(report)
	}
	fmt.Printf("Wrote routine report: %s\n", *writeReport)
	return nil
}

func runCIFixerRoutine(ledgerPath string, taskID string) (RoutineRunReport, error) {
	report := RoutineRunReport{
		RoutineID: "ci-fixer",
		TaskID:    taskID,
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Loaded ledger task record",
		},
		NeedsHuman:          false,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked ci-fixer precondition, then rerun the routine.",
	}
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		return report, err
	}
	taskIndex := findTaskIndex(ledger.Tasks, taskID)
	if taskIndex < 0 {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Task not found in ledger: "+taskID)
		report.BlockedReason = "task not found in ledger"
		return report, nil
	}
	task := ledger.Tasks[taskIndex]
	report.Evidence["local"] = append(report.Evidence["local"], "Task exists in ledger: "+task.ID)
	gates := nonEmptyStrings(task.Gates)
	if len(gates) > 0 {
		report.Evidence["local"] = append(report.Evidence["local"], "Recorded task gates: "+strings.Join(gates, " && "))
	} else {
		report.Status = "blocked"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Task has no recorded gates for ci-fixer to run.")
		report.BlockedReason = "task gates are missing"
		report.NextSuggestedAction = "Record explicit local gate commands on the task before running ci-fixer."
		return report, nil
	}

	if task.Worktree == "" {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Ledger task has no worktree path.")
		report.ActionsTaken = append(report.ActionsTaken, "Checked task worktree path")
		report.BlockedReason = "task worktree path is missing"
		return report, nil
	}
	worktree := expandPath(task.Worktree)
	if info, err := os.Stat(worktree); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Worktree does not exist: %s", worktree))
		report.ActionsTaken = append(report.ActionsTaken, "Checked task worktree path")
		report.BlockedReason = "task worktree is missing"
		return report, nil
	} else if !info.IsDir() {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Worktree path is not a directory: %s", worktree))
		report.ActionsTaken = append(report.ActionsTaken, "Checked task worktree path")
		report.BlockedReason = "task worktree path is not a directory"
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Worktree exists: "+worktree)
	report.ActionsTaken = append(report.ActionsTaken, "Inspected task worktree git state read-only")

	statusOut, err := gitOutput(worktree, "status", "--short", "--branch")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git status --short --branch failed: "+err.Error())
		report.BlockedReason = "could not inspect task worktree git status"
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git status --short --branch:\n"+statusOut)

	branch := currentBranch(statusOut)
	if task.Branch != "" {
		if branch == "" {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "Expected branch "+task.Branch+", but current branch could not be determined.")
			report.BlockedReason = "could not determine current branch"
			return report, nil
		}
		if branch != task.Branch {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Expected branch %s, found %s.", task.Branch, branch))
			report.BlockedReason = "task worktree branch does not match ledger branch"
			return report, nil
		}
		report.Evidence["local"] = append(report.Evidence["local"], "Branch matches ledger branch: "+branch)
	}

	if hasDirtyChanges(statusOut) {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], "Worktree has uncommitted changes; ci-fixer is read-only and did not stage, commit, or modify them.")
		addOptionalGitEvidence(&report, worktree, "diff", "--name-status")
		addOptionalGitEvidence(&report, worktree, "diff", "--cached", "--name-status")
		addOptionalGitEvidence(&report, worktree, "ls-files", "--others", "--exclude-standard")
		report.ActionsTaken = append(report.ActionsTaken, "Captured local uncommitted change evidence without modifying the worktree")
		report.NextSuggestedAction = "Return to the same worker or perform a same-task takeover to commit or clean the task worktree before CI fix review."
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Worktree is clean.")

	base := strings.TrimSpace(task.BaseCommit)
	if base == "" || allZeros(base) {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Task has no comparable baseCommit.")
		report.BlockedReason = "task baseCommit is missing"
		return report, nil
	}

	countOut, err := gitOutput(worktree, "rev-list", "--count", base+"..HEAD")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git rev-list --count "+base+"..HEAD failed: "+err.Error())
		report.BlockedReason = "could not compare task branch with baseCommit"
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git rev-list --count "+base+"..HEAD: "+countOut)

	nameStatusOut, err := gitOutput(worktree, "diff", "--name-status", base+"..HEAD")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git diff --name-status "+base+"..HEAD failed: "+err.Error())
		report.BlockedReason = "could not inspect task branch diff"
		return report, nil
	}
	if nameStatusOut == "" {
		nameStatusOut = "(no changed files)"
	}
	report.Evidence["local"] = append(report.Evidence["local"], "git diff --name-status "+base+"..HEAD:\n"+nameStatusOut)
	report.ActionsTaken = append(report.ActionsTaken, "Checked committed file list against baseCommit")

	allGatesPassed := true
	for _, gate := range gates {
		output, err := shellOutput(worktree, 2*time.Minute, gate)
		label := "gate " + gate
		if strings.TrimSpace(output) == "" {
			output = "(no output)"
		}
		if err != nil {
			allGatesPassed = false
			report.Status = "failed"
			report.Evidence["local"] = append(report.Evidence["local"], label+" failed:\n"+output+"\nerror: "+err.Error())
			report.NextSuggestedAction = "Return to the same task worker to fix the recorded local gate failure, then rerun ci-fixer."
			continue
		}
		report.Evidence["local"] = append(report.Evidence["local"], label+" passed:\n"+output)
	}
	report.ActionsTaken = append(report.ActionsTaken, "Ran recorded task gates in the task worktree with a local timeout")
	if !allGatesPassed {
		return report, nil
	}

	afterStatus, err := gitOutput(worktree, "status", "--short", "--branch")
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "post-gate git status --short --branch failed: "+err.Error())
		report.BlockedReason = "could not inspect task worktree git status after gates"
		report.Status = "blocked"
		report.NextSuggestedAction = "Inspect the task worktree state before treating ci-fixer as complete."
		return report, nil
	}
	report.Evidence["local"] = append(report.Evidence["local"], "post-gate git status --short --branch:\n"+afterStatus)
	if hasDirtyChanges(afterStatus) {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], "Recorded gates left the worktree dirty; ci-fixer did not stage, commit, or clean the generated changes.")
		report.NextSuggestedAction = "Return to the same task worker to commit or clean gate-generated changes before CI fix review."
		return report, nil
	}

	if strings.TrimSpace(countOut) == "0" {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], "Gates passed, but no commits are present after baseCommit.")
		report.NextSuggestedAction = "Do not merge; ask the task worker for a committed implementation or mark the task abandoned."
		return report, nil
	}

	report.Status = "passed"
	report.BlockedReason = ""
	report.NextSuggestedAction = "Run orchestrator review/merge flow for the clean task branch; ci-fixer made no automatic code changes."
	return report, nil
}

func cmdRunReleaseVerifierRoutine(args []string) error {
	fs := flag.NewFlagSet("run-routine release-verifier", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path to inspect")
	tag := fs.String("tag", "", "release tag to verify")
	writeReport := fs.String("write-report", "", "write routine report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	var expectedAssets stringList
	fs.Var(&expectedAssets, "expected-asset", "expected release asset name, repeatable; defaults to this repo's Go CLI release assets")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tag == "" {
		return errors.New("run-routine release-verifier requires --tag")
	}
	report := runReleaseVerifierRoutine(*repo, *tag, []string(expectedAssets))
	if err := validateRoutineRunReport(report); err != nil {
		return err
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || *writeReport == "" {
		return printJSON(report)
	}
	fmt.Printf("Wrote routine report: %s\n", *writeReport)
	return nil
}

func runReleaseVerifierRoutine(repo string, tag string, expectedAssets []string) RoutineRunReport {
	report := RoutineRunReport{
		RoutineID: "release-verifier",
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Inspected local git tag state read-only",
		},
		NeedsHuman:          false,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked release-verifier precondition, then rerun the routine.",
	}
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	if info, err := os.Stat(repo); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path does not exist: %s", repo))
		report.BlockedReason = "repository path is missing"
		return report
	} else if !info.IsDir() {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path is not a directory: %s", repo))
		report.BlockedReason = "repository path is not a directory"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Repository exists: "+repo)

	commit, err := gitOutput(repo, "rev-parse", "--verify", "refs/tags/"+tag+"^{}")
	if err != nil {
		if isGitRepositoryError(err.Error()) {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], "git rev-parse --verify refs/tags/"+tag+"^{} failed: "+err.Error())
			report.BlockedReason = "could not inspect local git repository"
			return report
		}
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], "git rev-parse --verify refs/tags/"+tag+"^{} failed: "+err.Error())
		report.NextSuggestedAction = "Create or fetch the expected tag, then rerun release-verifier before trusting the release."
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf("Local git tag %s resolves to commit %s.", tag, strings.TrimSpace(commit)))

	tagType, err := gitOutput(repo, "cat-file", "-t", "refs/tags/"+tag)
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "git cat-file -t refs/tags/"+tag+" failed: "+err.Error())
		report.BlockedReason = "could not inspect local tag object type"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Local git tag object type: "+strings.TrimSpace(tagType))

	expected := nonEmptyStrings(expectedAssets)
	if len(expected) == 0 {
		expected = defaultReleaseVerifierAssets()
	}
	sort.Strings(expected)
	report.Evidence["local"] = append(report.Evidence["local"], "Expected release assets: "+strings.Join(expected, ", "))
	report.ActionsTaken = append(report.ActionsTaken, "Compared GitHub release metadata through gh when available")

	if _, err := exec.LookPath("gh"); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "gh executable not found on PATH; GitHub release and asset state were not inspected.")
		report.BlockedReason = "gh is unavailable"
		report.NextSuggestedAction = "Install/authenticate gh or provide another read-only GitHub release evidence source, then rerun release-verifier."
		return report
	}

	out, err := commandOutput(repo, "gh", "release", "view", tag, "--json", "tagName,isPrerelease,isDraft,url,targetCommitish,assets")
	if err != nil {
		if isNotFoundError(err.Error()) {
			report.Status = "failed"
			report.Evidence["proxy"] = append(report.Evidence["proxy"], "gh release view "+tag+" failed: "+err.Error())
			report.NextSuggestedAction = "Publish the GitHub release for the local tag, then rerun release-verifier."
			return report
		}
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "gh release view "+tag+" failed: "+err.Error())
		report.BlockedReason = "could not inspect GitHub release metadata"
		report.NextSuggestedAction = "Resolve gh authentication/network/repository access, then rerun release-verifier."
		return report
	}
	var release githubReleaseView
	if err := json.Unmarshal([]byte(out), &release); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not parse gh release view JSON: "+err.Error())
		report.BlockedReason = "could not parse GitHub release metadata"
		return report
	}
	report.Evidence["proxy"] = append(report.Evidence["proxy"], fmt.Sprintf("GitHub release exists for %s: url=%s targetCommitish=%s draft=%t prerelease=%t", release.TagName, release.URL, release.TargetCommitish, release.IsDraft, release.IsPrerelease))

	failed := false
	if release.TagName != "" && release.TagName != tag {
		failed = true
		report.Evidence["proxy"] = append(report.Evidence["proxy"], fmt.Sprintf("GitHub release tag mismatch: expected %s, got %s.", tag, release.TagName))
	}
	if release.IsDraft {
		failed = true
		report.Evidence["proxy"] = append(report.Evidence["proxy"], "GitHub release is still a draft.")
	}
	expectedPrerelease := isPrereleaseTag(tag)
	if release.IsPrerelease != expectedPrerelease {
		failed = true
		report.Evidence["proxy"] = append(report.Evidence["proxy"], fmt.Sprintf("GitHub prerelease mismatch for %s: expected %t, got %t.", tag, expectedPrerelease, release.IsPrerelease))
	}

	actualAssets := releaseAssetNames(release.Assets)
	report.Evidence["proxy"] = append(report.Evidence["proxy"], "GitHub release assets: "+formatStringList(actualAssets))
	missing := missingStrings(expected, actualAssets)
	if len(missing) > 0 {
		failed = true
		report.Evidence["proxy"] = append(report.Evidence["proxy"], "Missing expected release assets: "+strings.Join(missing, ", "))
	}

	if failed {
		report.Status = "failed"
		report.NextSuggestedAction = "Fix the GitHub release metadata/assets without mutating state from this routine, then rerun release-verifier."
		return report
	}
	report.Status = "passed"
	report.BlockedReason = ""
	report.NextSuggestedAction = "Record this routine report if the local/proxy release evidence is sufficient; perform any separate runtime/download smoke before claiming production proof."
	return report
}

func cmdRunDocsDriftCheckerRoutine(args []string) error {
	fs := flag.NewFlagSet("run-routine docs-drift-checker", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path to inspect")
	writeReport := fs.String("write-report", "", "write routine report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runDocsDriftCheckerRoutine(*repo)
	if err := validateRoutineRunReport(report); err != nil {
		return err
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || *writeReport == "" {
		return printJSON(report)
	}
	fmt.Printf("Wrote routine report: %s\n", *writeReport)
	return nil
}

func runDocsDriftCheckerRoutine(repo string) RoutineRunReport {
	report := RoutineRunReport{
		RoutineID: "docs-drift-checker",
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Inspected runnable routine source and docs read-only",
		},
		NeedsHuman:          false,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked docs-drift-checker precondition, then rerun the routine.",
	}
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	if info, err := os.Stat(repo); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path does not exist: %s", repo))
		report.BlockedReason = "repository path is missing"
		return report
	} else if !info.IsDir() {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path is not a directory: %s", repo))
		report.BlockedReason = "repository path is not a directory"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Repository exists: "+repo)

	sourcePath := filepath.Join(repo, "cmd", "codex-orchestrator", "main.go")
	sourceData, err := os.ReadFile(sourcePath)
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not read runnable routine source "+sourcePath+": "+err.Error())
		report.BlockedReason = "could not inspect runnable routine source"
		return report
	}
	runnableIDs, err := extractRunnableRoutineIDs(string(sourceData))
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not extract run-routine command surface: "+err.Error())
		report.BlockedReason = "could not inspect run-routine command surface"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Runnable routines from cmd/codex-orchestrator/main.go: "+strings.Join(runnableIDs, ", "))

	specIDs, err := collectRoutineSpecIDs(filepath.Join(repo, "routines"))
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not inspect routines directory: "+err.Error())
		report.BlockedReason = "could not inspect routine specs"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Routine specs in routines/: "+strings.Join(specIDs, ", "))

	failures := []string{}
	for _, id := range runnableIDs {
		if !containsString(specIDs, id) {
			failures = append(failures, fmt.Sprintf("Runnable routine %s is missing routines/%s.json.", id, id))
		}
	}

	for _, doc := range routineReferenceDocs() {
		text, readErr := os.ReadFile(filepath.Join(repo, doc))
		if readErr != nil {
			failures = append(failures, fmt.Sprintf("Required docs file %s could not be read: %v.", doc, readErr))
			continue
		}
		missing := missingStrings(runnableIDs, documentedRoutineIDs(string(text), runnableIDs))
		if len(missing) > 0 {
			failures = append(failures, fmt.Sprintf("%s is missing runnable routine reference(s): %s.", doc, strings.Join(missing, ", ")))
		} else {
			report.Evidence["local"] = append(report.Evidence["local"], doc+" mentions all runnable routines.")
		}
	}

	roadmapPath := filepath.Join(repo, "docs", "roadmap.md")
	if roadmapText, readErr := os.ReadFile(roadmapPath); readErr == nil {
		missing := missingStrings(runnableIDs, documentedRoutineIDs(string(roadmapText), runnableIDs))
		if len(missing) > 0 {
			failures = append(failures, fmt.Sprintf("docs/roadmap.md is missing runnable routine reference(s): %s.", strings.Join(missing, ", ")))
		} else {
			report.Evidence["local"] = append(report.Evidence["local"], "docs/roadmap.md mentions all runnable routines.")
		}
		for _, phrase := range staleRoadmapPhrases() {
			if strings.Contains(string(roadmapText), phrase) {
				failures = append(failures, fmt.Sprintf("docs/roadmap.md contains stale status text %q even though run-routine has runnable MVPs.", phrase))
			}
		}
	} else if errors.Is(readErr, os.ErrNotExist) {
		report.Evidence["local"] = append(report.Evidence["local"], "docs/roadmap.md is absent; optional roadmap drift check skipped.")
	} else {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not read optional docs/roadmap.md: "+readErr.Error())
		report.BlockedReason = "could not inspect optional roadmap"
		return report
	}

	postMergeWarnings, err := inspectPostMergeDocsDriftGuard(repo)
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not inspect docs/reviews for post-merge docs drift guard: "+err.Error())
		report.BlockedReason = "could not inspect review docs"
		return report
	}
	if len(postMergeWarnings) > 0 {
		failures = append(failures, postMergeWarnings...)
	} else {
		report.Evidence["local"] = append(report.Evidence["local"], "docs/reviews post-merge docs drift guard found no accepted/merged central-impact task notes missing a docs update decision.")
	}
	report.ActionsTaken = append(report.ActionsTaken, "Scanned docs/reviews for post-merge docs drift guard warnings")

	report.ActionsTaken = append(report.ActionsTaken, "Compared runnable routines against JSON specs and key docs")
	if len(failures) > 0 {
		sort.Strings(failures)
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], failures...)
		report.NextSuggestedAction = "Update routine specs, key docs, or the accepted-task review note's docs-drift decision so central docs ownership is explicit, then rerun docs-drift-checker."
		return report
	}

	report.Status = "passed"
	report.BlockedReason = ""
	report.NextSuggestedAction = "Record this local/static report if the docs drift check is sufficient; no direct runtime proof was produced."
	return report
}

func routineReferenceDocs() []string {
	return []string{
		"README.md",
		"README.zh-CN.md",
		"SKILL.md",
		filepath.Join("docs", "routines", "README.md"),
		filepath.Join("docs", "v2-usage.md"),
	}
}

func inspectPostMergeDocsDriftGuard(repo string) ([]string, error) {
	reviewDir := filepath.Join(repo, "docs", "reviews")
	entries, err := os.ReadDir(reviewDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	warnings := []string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		relPath := filepath.Join("docs", "reviews", entry.Name())
		data, err := os.ReadFile(filepath.Join(repo, relPath))
		if err != nil {
			return nil, err
		}
		text := string(data)
		if !looksLikeAcceptedOrMergedTaskNote(text) || !mentionsCentralDocsImpact(text) || recordsCentralDocsDecision(text) {
			continue
		}
		warnings = append(warnings, fmt.Sprintf("%s may describe an accepted/merged central-impact task without an explicit central docs update or docs-drift decision.", relPath))
	}
	return warnings, nil
}

func looksLikeAcceptedOrMergedTaskNote(text string) bool {
	return containsAnyFold(text, []string{
		"accepted",
		"accepted merge",
		"after merge",
		"merged",
		"passed after merge",
		"final handoff",
	})
}

func mentionsCentralDocsImpact(text string) bool {
	return containsAnyFold(text, []string{
		"cmd/codex-orchestrator/main.go",
		"cmd/codex-orchestrator/main_test.go",
		"routines/",
		"new command",
		"new runnable routine",
		"new routine",
		"routine spec",
		"routine runner",
	})
}

func recordsCentralDocsDecision(text string) bool {
	return containsAnyFold(text, append(centralDocsPaths(), []string{
		"docs drift",
		"docs-drift",
		"documentation drift",
		"central docs",
		"key docs",
		"no central docs",
		"no docs update",
		"docs update",
	}...))
}

func centralDocsPaths() []string {
	return []string{
		"README.md",
		"README.zh-CN.md",
		"SKILL.md",
		filepath.Join("docs", "routines", "README.md"),
		filepath.Join("docs", "v2-usage.md"),
		filepath.Join("docs", "roadmap.md"),
	}
}

func cmdRunEvidenceLabelAuditorRoutine(args []string) error {
	fs := flag.NewFlagSet("run-routine evidence-label-auditor", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path to inspect")
	writeReport := fs.String("write-report", "", "write routine report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runEvidenceLabelAuditorRoutine(*repo)
	if err := validateRoutineRunReport(report); err != nil {
		return err
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || *writeReport == "" {
		return printJSON(report)
	}
	fmt.Printf("Wrote routine report: %s\n", *writeReport)
	return nil
}

func runEvidenceLabelAuditorRoutine(repo string) RoutineRunReport {
	report := RoutineRunReport{
		RoutineID: "evidence-label-auditor",
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Inspected repo-local docs, routine specs, routine reports, and ledger-shaped JSON read-only",
		},
		NeedsHuman:          false,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked evidence-label-auditor precondition, then rerun the routine.",
	}
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	if info, err := os.Stat(repo); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path does not exist: %s", repo))
		report.BlockedReason = "repository path is missing"
		return report
	} else if !info.IsDir() {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path is not a directory: %s", repo))
		report.BlockedReason = "repository path is not a directory"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Repository exists: "+repo)

	staticDirectReserved, specFindings, err := inspectEvidenceRoutineSpecs(repo)
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not inspect routines directory: "+err.Error())
		report.BlockedReason = "could not inspect routine specs"
		return report
	}
	reservedIDs := mapKeys(staticDirectReserved)
	if len(reservedIDs) == 0 {
		report.Evidence["local"] = append(report.Evidence["local"], "No routine specs explicitly reserve direct evidence.")
	} else {
		report.Evidence["local"] = append(report.Evidence["local"], "Routine specs with direct evidence explicitly reserved: "+strings.Join(reservedIDs, ", "))
	}

	paths, err := evidenceAuditPaths(repo)
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not collect evidence audit paths: "+err.Error())
		report.BlockedReason = "could not collect evidence audit inputs"
		return report
	}
	findings := append([]evidenceAuditFinding{}, specFindings...)
	for _, path := range paths {
		data, readErr := os.ReadFile(filepath.Join(repo, path))
		if readErr != nil {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Could not read %s: %v", path, readErr))
			report.BlockedReason = "could not read evidence audit input"
			return report
		}
		if strings.HasSuffix(path, ".json") {
			findings = append(findings, auditEvidenceJSON(path, data, staticDirectReserved)...)
		} else {
			findings = append(findings, auditEvidenceText(path, string(data))...)
		}
	}
	report.ActionsTaken = append(report.ActionsTaken, "Applied deterministic local/static evidence-label policy/eval rules ELA001-ELA010")
	report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf("Scanned %d repo-local evidence-label input file(s).", len(paths)))
	report.Evidence["local"] = append(report.Evidence["local"], summarizeEvidenceAuditFindings(findings))

	if len(findings) > 0 {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], renderEvidenceAuditFindings(findings)...)
		report.NextSuggestedAction = "Review these local/static evidence-label suspicions, fix confirmed wording or report-shape issues, then rerun evidence-label-auditor."
		return report
	}

	report.Status = "passed"
	report.BlockedReason = ""
	report.NextSuggestedAction = "Record this local/static report if the conservative evidence-label audit is sufficient; no direct runtime proof was produced."
	return report
}

func cmdRunOrchestrationPolicyAuditorRoutine(args []string) error {
	fs := flag.NewFlagSet("run-routine orchestration-policy-auditor", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path to inspect")
	writeReport := fs.String("write-report", "", "write routine report JSON")
	jsonOut := fs.Bool("json", false, "print JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}
	report := runOrchestrationPolicyAuditorRoutine(*repo)
	if err := validateRoutineRunReport(report); err != nil {
		return err
	}
	if *writeReport != "" {
		if err := writeJSON(*writeReport, report); err != nil {
			return err
		}
	}
	if *jsonOut || *writeReport == "" {
		return printJSON(report)
	}
	fmt.Printf("Wrote routine report: %s\n", *writeReport)
	return nil
}

func runOrchestrationPolicyAuditorRoutine(repo string) RoutineRunReport {
	report := RoutineRunReport{
		RoutineID: "orchestration-policy-auditor",
		Status:    "blocked",
		Evidence: map[string][]string{
			"direct":  {},
			"proxy":   {},
			"local":   {},
			"blocked": {},
		},
		ActionsTaken: []string{
			"Inspected repo-local orchestration docs, prompts, routine specs, and ledger/event JSON read-only",
		},
		NeedsHuman:          false,
		BlockedReason:       "",
		NextSuggestedAction: "Fix the blocked orchestration-policy-auditor precondition, then rerun the routine.",
	}
	repo = expandPath(repo)
	if repo == "" {
		repo = "."
	}
	if info, err := os.Stat(repo); err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path does not exist: %s", repo))
		report.BlockedReason = "repository path is missing"
		return report
	} else if !info.IsDir() {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Repository path is not a directory: %s", repo))
		report.BlockedReason = "repository path is not a directory"
		return report
	}
	report.Evidence["local"] = append(report.Evidence["local"], "Repository exists: "+repo)

	paths, err := orchestrationPolicyAuditPaths(repo)
	if err != nil {
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not collect orchestration policy audit paths: "+err.Error())
		report.BlockedReason = "could not collect orchestration policy audit inputs"
		return report
	}
	findings := []policyAuditFinding{}
	for _, path := range paths {
		data, readErr := os.ReadFile(filepath.Join(repo, path))
		if readErr != nil {
			report.Evidence["blocked"] = append(report.Evidence["blocked"], fmt.Sprintf("Could not read %s: %v", path, readErr))
			report.BlockedReason = "could not read orchestration policy audit input"
			return report
		}
		findings = append(findings, auditOrchestrationPolicyText(path, string(data))...)
	}
	report.ActionsTaken = append(report.ActionsTaken, "Applied deterministic local/static orchestration policy rules OPA001-OPA011")
	report.Evidence["local"] = append(report.Evidence["local"], fmt.Sprintf("Scanned %d repo-local orchestration policy input file(s).", len(paths)))
	report.Evidence["local"] = append(report.Evidence["local"], summarizePolicyAuditFindings(findings))

	if len(findings) > 0 {
		report.Status = "failed"
		report.Evidence["local"] = append(report.Evidence["local"], renderPolicyAuditFindings(findings)...)
		report.NextSuggestedAction = "Review these local/static orchestration policy suspicions, fix confirmed prompt/docs/routine issues, then rerun orchestration-policy-auditor."
		return report
	}

	report.Status = "passed"
	report.BlockedReason = ""
	report.NextSuggestedAction = "Record this local/static orchestration policy report if sufficient; no Codex App session or runtime proof was produced."
	return report
}
