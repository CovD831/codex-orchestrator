package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func inspectProjectMap(projectRoot string) ProjectMapStatus {
	root := expandPath(projectRoot)
	if root == "" {
		root = "."
	}
	candidates := []string{
		filepath.Join("docs", "CODEBASE_MAP.md"),
		filepath.Join("docs", "codebase-map.md"),
		filepath.Join("docs", "PROJECT_MAP.md"),
		filepath.Join("docs", "project-map.md"),
		filepath.Join("docs", "architecture.md"),
		"CODEBASE_MAP.md",
		"PROJECT_MAP.md",
	}
	status := ProjectMapStatus{
		EvidenceLabel: "local/static",
		Status:        "missing",
		CheckedPaths:  append([]string(nil), candidates...),
		RecommendedAction: "Ask Codex App to generate or read a concise project map before first orchestration. " +
			"A useful map names module boundaries, owner docs, test commands, shared contracts, and high-risk paths.",
	}
	for _, candidate := range candidates {
		fullPath := filepath.Join(root, candidate)
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			continue
		}
		status.Status = "present"
		status.Path = candidate
		status.RecommendedAction = "Use the project map as orientation context before creating worker task contracts."
		return status
	}
	return status
}

func inspectThreadMap(projectRoot string) ThreadMapStatus {
	root := expandPath(projectRoot)
	if root == "" {
		root = "."
	}
	candidates := []string{
		filepath.Join(defaultStateDir, "thread-map.md"),
		filepath.Join("docs", "THREAD_MAP.md"),
		filepath.Join("docs", "thread-map.md"),
		"THREAD_MAP.md",
	}
	status := ThreadMapStatus{
		EvidenceLabel: "local/static",
		Status:        "missing",
		CheckedPaths:  append([]string(nil), candidates...),
		RecommendedAction: "Create a thread map before relying on multiple long-lived Codex threads. " +
			"A useful map names Router, Inbox, Pulse, Log, and Project Orchestrator roles, thread ids, authority boundaries, and handoff rules.",
	}
	for _, candidate := range candidates {
		fullPath := filepath.Join(root, candidate)
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			continue
		}
		status.Status = "present"
		status.Path = candidate
		status.RecommendedAction = "Use the thread map to route input across Router, Inbox, Pulse, Log, and Project Orchestrator threads without relying on chat memory."
		return status
	}
	return status
}

func inspectConcepts(projectRoot string) ConceptsStatus {
	root := expandPath(projectRoot)
	if root == "" {
		root = "."
	}
	candidates := []string{
		filepath.Join(defaultStateDir, "concepts.md"),
		filepath.Join("docs", "CONCEPTS.md"),
		filepath.Join("docs", "concepts.md"),
		filepath.Join("docs", "glossary.md"),
		"CONCEPTS.md",
		"GLOSSARY.md",
	}
	status := ConceptsStatus{
		EvidenceLabel: "local/static",
		Status:        "missing",
		CheckedPaths:  append([]string(nil), candidates...),
		RecommendedAction: "Create a concepts library before relying on Router/Orchestrator memory. " +
			"A useful concepts file records glossary, stable rules, prior decisions, historical pitfalls, blocked concepts, and source docs.",
	}
	for _, candidate := range candidates {
		fullPath := filepath.Join(root, candidate)
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			continue
		}
		status.Status = "present"
		status.Path = candidate
		status.RecommendedAction = "Use the concepts library before routing new inputs or writing worker contracts."
		return status
	}
	return status
}

func inspectInbox(projectRoot string) InboxStatus {
	root := expandPath(projectRoot)
	if root == "" {
		root = "."
	}
	candidates := []string{
		filepath.Join(defaultStateDir, "inbox.md"),
		filepath.Join("docs", "INBOX.md"),
		filepath.Join("docs", "inbox.md"),
		"INBOX.md",
	}
	status := InboxStatus{
		EvidenceLabel: "local/static",
		Status:        "missing",
		CheckedPaths:  append([]string(nil), candidates...),
		RecommendedAction: "Create an inbox file before routing issues, feedback, external reviews, or pulse outputs into tasks. " +
			"Inbox items should be classified before they become worker contracts.",
	}
	for _, candidate := range candidates {
		fullPath := filepath.Join(root, candidate)
		info, err := os.Stat(fullPath)
		if err != nil || info.IsDir() {
			continue
		}
		status.Status = "present"
		status.Path = candidate
		status.RecommendedAction = "Use the inbox as intake context before dispatching or updating the package plan."
		return status
	}
	return status
}

func gitWorktreeEntries(repo string) ([]GitWorktreeEntry, error) {
	root := expandPath(repo)
	if root == "" {
		root = "."
	}
	out, err := gitOutput(root, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var entries []GitWorktreeEntry
	var current *GitWorktreeEntry
	flush := func() {
		if current == nil {
			return
		}
		entries = append(entries, *current)
		current = nil
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			current = &GitWorktreeEntry{Path: strings.TrimSpace(strings.TrimPrefix(line, "worktree "))}
		case current == nil:
			continue
		case strings.HasPrefix(line, "HEAD "):
			current.Head = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
		case strings.HasPrefix(line, "branch "):
			current.Branch = shortBranchName(strings.TrimSpace(strings.TrimPrefix(line, "branch ")))
		case line == "bare":
			current.Bare = true
		}
	}
	flush()
	return entries, nil
}

func resolveDispatchWorktree(entries []GitWorktreeEntry, worktreePath string, branchName string) (*GitWorktreeEntry, error) {
	if worktreePath != "" {
		target := cleanAbsPath(worktreePath)
		for index := range entries {
			if cleanAbsPath(entries[index].Path) == target {
				if branchName != "" && entries[index].Branch != "" && entries[index].Branch != branchName {
					return nil, fmt.Errorf("dispatch reconcile branch mismatch for worktree %s: expected %s, found %s", worktreePath, branchName, entries[index].Branch)
				}
				return &entries[index], nil
			}
		}
		return nil, fmt.Errorf("dispatch reconcile could not find worktree in git worktree list: %s", worktreePath)
	}
	if branchName == "" {
		return nil, errors.New("dispatch reconcile requires --branch, --worktree, or a ledger branch to locate git worktree truth")
	}
	for index := range entries {
		if entries[index].Branch == branchName {
			return &entries[index], nil
		}
	}
	return nil, fmt.Errorf("dispatch reconcile could not find branch in git worktree list: %s", branchName)
}

func shortBranchName(value string) string {
	return strings.TrimPrefix(value, "refs/heads/")
}

func cleanAbsPath(value string) string {
	expanded := expandPath(value)
	if abs, err := filepath.Abs(expanded); err == nil {
		if evaluated, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
			return filepath.Clean(evaluated)
		}
		return filepath.Clean(abs)
	}
	return filepath.Clean(expanded)
}

func printDispatchResult(result DispatchResult) {
	fmt.Printf("%s: %s\n", result.Command, result.Summary)
	fmt.Printf("evidenceLabel: %s\n", result.EvidenceLabel)
	fmt.Printf("ledger: %s\n", result.LedgerPath)
	if result.EventsPath != "" {
		fmt.Printf("events: %s\n", result.EventsPath)
	}
	fmt.Printf("task: %s status=%s\n", result.Task.ID, result.Task.Status)
	if result.Task.PendingWorktreeID != "" {
		fmt.Printf("pendingWorktreeId: %s\n", result.Task.PendingWorktreeID)
	}
	if result.Task.Branch != "" {
		fmt.Printf("branch: %s\n", result.Task.Branch)
	}
	if result.Task.Worktree != "" {
		fmt.Printf("worktree: %s\n", result.Task.Worktree)
	}
	if result.GitWorktree != nil {
		fmt.Printf("gitWorktree: path=%s branch=%s head=%s\n", result.GitWorktree.Path, result.GitWorktree.Branch, result.GitWorktree.Head)
	}
	for _, warning := range result.Warnings {
		fmt.Printf("warning: %s\n", warning)
	}
	for _, action := range result.NextActions {
		fmt.Printf("next: %s\n", action)
	}
}

func copyStringIntMap(values map[string]int) map[string]int {
	copied := map[string]int{}
	for key, value := range values {
		copied[key] = value
	}
	return copied
}

func formatIntMap(values map[string]int) string {
	if len(values) == 0 {
		return "{}"
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", key, values[key]))
	}
	return strings.Join(parts, " ")
}

func emptyToNil(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func printJSON(value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	return nil
}

func printObservations(summary ObserveSummary) {
	fmt.Printf("Ledger: %s\n", summary.Ledger)
	fmt.Printf("Project: %s default=%s\n", summary.ProjectRoot, summary.DefaultBranch)
	fmt.Printf("Dispatch mode: %s", humanDispatchModeLabel(summary.DispatchMode))
	if summary.DispatchNote != "" {
		fmt.Printf(" note=%q", summary.DispatchNote)
	}
	fmt.Println()
	if summary.HeartbeatStatus != nil {
		fmt.Printf("Heartbeat status (%s): %s", summary.HeartbeatStatus.EvidenceLabel, summary.HeartbeatStatus.Status)
		if summary.HeartbeatStatus.Gap != "" {
			fmt.Printf(" gap=%s", summary.HeartbeatStatus.Gap)
		}
		if summary.HeartbeatStatus.EstimatedMissedRuns > 0 {
			fmt.Printf(" estimatedMissedRuns=%d", summary.HeartbeatStatus.EstimatedMissedRuns)
		}
		fmt.Println()
		if summary.HeartbeatStatus.Note != "" {
			fmt.Printf("Heartbeat note: %s\n", summary.HeartbeatStatus.Note)
		}
	}
	fmt.Printf("Overall: %s\n", summary.OverallStatus)
	fmt.Printf("Runtime status (%s): %s\n", summary.RuntimeStatus.EvidenceLabel, summary.RuntimeStatus.Summary)
	fmt.Printf("Jobs (%s): total=%d counts=%s\n", summary.JobSummary.EvidenceLabel, summary.JobSummary.Total, formatIntMap(summary.JobSummary.Counts))
	fmt.Printf("Project map (%s): %s", summary.ProjectMap.EvidenceLabel, summary.ProjectMap.Status)
	if summary.ProjectMap.Path != "" {
		fmt.Printf(" path=%s", summary.ProjectMap.Path)
	}
	if summary.ProjectMap.Status == "missing" && summary.ProjectMap.RecommendedAction != "" {
		fmt.Printf(" - %s", summary.ProjectMap.RecommendedAction)
	}
	fmt.Println()
	fmt.Printf("Thread map (%s): %s", summary.ThreadMap.EvidenceLabel, summary.ThreadMap.Status)
	if summary.ThreadMap.Path != "" {
		fmt.Printf(" path=%s", summary.ThreadMap.Path)
	}
	if summary.ThreadMap.Status == "missing" && summary.ThreadMap.RecommendedAction != "" {
		fmt.Printf(" - %s", summary.ThreadMap.RecommendedAction)
	}
	fmt.Println()
	fmt.Printf("Concepts (%s): %s", summary.Concepts.EvidenceLabel, summary.Concepts.Status)
	if summary.Concepts.Path != "" {
		fmt.Printf(" path=%s", summary.Concepts.Path)
	}
	if summary.Concepts.Status == "missing" && summary.Concepts.RecommendedAction != "" {
		fmt.Printf(" - %s", summary.Concepts.RecommendedAction)
	}
	fmt.Println()
	fmt.Printf("Inbox (%s): %s", summary.Inbox.EvidenceLabel, summary.Inbox.Status)
	if summary.Inbox.Path != "" {
		fmt.Printf(" path=%s", summary.Inbox.Path)
	}
	if summary.Inbox.Status == "missing" && summary.Inbox.RecommendedAction != "" {
		fmt.Printf(" - %s", summary.Inbox.RecommendedAction)
	}
	fmt.Println()
	fmt.Printf("Dispatch slots: used=%d/%d available=%d\n",
		summary.RuntimeStatus.UsedDispatchSlots,
		summary.RuntimeStatus.MaxConcurrency,
		summary.RuntimeStatus.AvailableDispatchSlots,
	)
	fmt.Printf("Budget: tasksWithBudget=%d totalMaxRuntimeMinutes=%d totalReviewBudgetMinutes=%d\n",
		summary.BudgetSummary.TasksWithBudget,
		summary.BudgetSummary.TotalMaxRuntimeMinutes,
		summary.BudgetSummary.TotalReviewBudgetMinutes,
	)
	if summary.BudgetSummary.RoutineSpecsWithBudget > 0 || summary.BudgetSummary.RoutineSpecsMissingBudget > 0 {
		fmt.Printf("Routine budgets: specsWithBudget=%d specsMissingBudget=%d\n",
			summary.BudgetSummary.RoutineSpecsWithBudget,
			summary.BudgetSummary.RoutineSpecsMissingBudget,
		)
	}
	for _, warning := range summary.BudgetPressure.Warnings {
		fmt.Printf("Budget pressure (%s): %s\n", summary.BudgetPressure.EvidenceLabel, warning)
	}
	if summary.Integration.Error != "" {
		fmt.Printf("Integration: blocked (%s)\n", summary.Integration.Error)
	} else {
		fmt.Printf("Integration dirty: %t\n", summary.Integration.Dirty)
	}
	printRuntimeStatusReport(summary.RuntimeStatus)
	for _, action := range summary.RecommendedActions {
		fmt.Printf("Action: %s\n", action)
	}
	for _, item := range summary.Observations {
		fmt.Println()
		fmt.Printf("- %s: %s\n", item.ID, item.Status)
		fmt.Printf("  action: %s\n", item.Action)
		fmt.Printf("  note: %s\n", item.Note)
		if item.PendingWorktreeID != "" {
			fmt.Printf("  pendingWorktreeId: %s\n", item.PendingWorktreeID)
		}
		if item.Branch != "" {
			fmt.Printf("  branch: %s\n", item.Branch)
		}
		if item.Worktree != "" {
			fmt.Printf("  worktree: %s\n", item.Worktree)
		}
		if item.LastUpdatedAt != "" {
			fmt.Printf("  lastUpdatedAt: %s\n", item.LastUpdatedAt)
		}
		if budget := formatBudget(item.Budget); budget != "" {
			fmt.Printf("  budget: %s\n", budget)
		}
		if item.BudgetPressure != nil {
			fmt.Printf("  budgetPressure: %s evidence=%s\n", item.BudgetPressure.Status, item.BudgetPressure.EvidenceLabel)
		}
		if item.GitStatus != "" {
			fmt.Println("  git:")
			for _, line := range strings.Split(item.GitStatus, "\n") {
				fmt.Printf("    %s\n", line)
			}
		}
	}
	if len(summary.RecentRoutineRuns) > 0 {
		fmt.Println()
		fmt.Println("Recent routine runs:")
		for _, run := range summary.RecentRoutineRuns {
			fmt.Printf("- %s: %s", run.RoutineID, run.Status)
			if run.TaskID != "" {
				fmt.Printf(" task=%s", run.TaskID)
			}
			if run.NextSuggestedAction != "" {
				fmt.Printf(" next=%q", run.NextSuggestedAction)
			}
			fmt.Println()
			if run.BlockedReason != "" {
				fmt.Printf("  blockedReason: %s\n", run.BlockedReason)
			}
		}
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
