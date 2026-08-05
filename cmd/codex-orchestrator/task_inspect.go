package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func taskRecordedAt(task Task) (time.Time, bool) {
	return firstTaskTimestamp(task, func(event map[string]string) bool {
		return event["type"] == "record-task" || event["at"] != ""
	})
}

func taskReviewReadyAt(task Task) (time.Time, bool) {
	return firstTaskTimestamp(task, func(event map[string]string) bool {
		return event["status"] == "completed-unreviewed" || event["result"] == "completed-unreviewed"
	})
}

func firstTaskTimestamp(task Task, match func(map[string]string) bool) (time.Time, bool) {
	var best time.Time
	found := false
	events := append([]map[string]string{}, task.History...)
	if len(task.LastObservation) > 0 {
		events = append(events, task.LastObservation)
	}
	for _, event := range events {
		if !match(event) || event["at"] == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, event["at"])
		if err != nil {
			continue
		}
		if !found || at.Before(best) {
			best = at
			found = true
		}
	}
	return best, found
}

func elapsedMinutes(start time.Time, end time.Time) int {
	if end.Before(start) {
		return 0
	}
	return int(end.Sub(start).Minutes())
}

func latestTaskEvent(task Task, match func(map[string]string) bool) (map[string]string, bool) {
	var best map[string]string
	var bestAt time.Time
	found := false
	events := append([]map[string]string{}, task.History...)
	if len(task.LastObservation) > 0 {
		events = append(events, task.LastObservation)
	}
	for _, event := range events {
		if !match(event) || event["at"] == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, event["at"])
		if err != nil {
			continue
		}
		if !found || at.After(bestAt) {
			bestAt = at
			best = event
			found = true
		}
	}
	return best, found
}

func taskLastUpdatedAt(task Task) string {
	event, ok := latestTaskEvent(task, func(event map[string]string) bool {
		return event["at"] != ""
	})
	if !ok {
		return ""
	}
	return event["at"]
}

func taskObservation(task Task, status string, action string, note string, gitStatus string, signal string) Observation {
	return Observation{
		ID:                task.ID,
		Status:            status,
		Action:            action,
		Note:              note,
		Signal:            signal,
		State:             localTaskState(task, status, signal, gitStatus),
		LedgerStatus:      task.Status,
		Branch:            task.Branch,
		Worktree:          task.Worktree,
		LastUpdatedAt:     taskLastUpdatedAt(task),
		GitStatus:         gitStatus,
		PendingWorktreeID: task.PendingWorktreeID,
		Budget:            task.Budget,
	}
}

func localTaskState(task Task, status string, signal string, gitStatus string) LocalTaskState {
	state := LocalTaskState{
		EvidenceLabel: "local/static",
		Lifecycle:     status,
		Setup:         "unknown",
		Worktree:      "unknown",
		Branch:        "unknown",
		Diff:          "not-inspected",
		Review:        "not-ready",
		Cleanup:       "not-needed",
	}
	if isTerminalStatus(status) {
		state.Setup = "complete"
		state.Worktree = "not-present-or-not-inspected"
		state.Branch = "not-inspected"
		state.Review = "terminal"
		state.Cleanup = "complete"
		switch status {
		case "merged":
			state.Cleanup = "unknown"
		case "released":
			state.Cleanup = "unknown"
		}
	}
	if task.Worktree == "" {
		state.Worktree = "not-recorded"
		if task.PendingWorktreeID != "" {
			state.Setup = "pending-worktree-id"
		} else {
			state.Setup = "missing-worktree-path"
		}
	} else {
		state.Worktree = "recorded"
	}
	if task.Branch == "" {
		state.Branch = "not-recorded"
	} else {
		state.Branch = "expected-recorded"
	}
	if gitStatus != "" {
		state.Setup = "worktree-present"
		state.Worktree = "present"
		state.Branch = "matched"
	}
	switch signal {
	case "pending-setup":
		state.Setup = "pending-worktree-id"
		state.Worktree = "not-recorded"
		state.Branch = "not-recorded"
	case "pending-setup-stale":
		state.Setup = "pending-worktree-id-stale"
		state.Worktree = "not-recorded"
		state.Branch = "not-recorded"
	case "missing-worktree":
		state.Setup = "worktree-missing"
		state.Worktree = "missing"
		state.Branch = "not-inspected"
	case "missing-worktree-stale":
		state.Setup = "worktree-missing-stale"
		state.Worktree = "missing"
		state.Branch = "not-inspected"
	case "missing-worktree-path":
		state.Setup = "missing-worktree-path"
		state.Worktree = "not-recorded"
		state.Branch = "not-inspected"
	case "git-status-error":
		state.Setup = "worktree-present"
		state.Worktree = "present"
		state.Branch = "not-inspected"
	case "branch-mismatch":
		state.Branch = "mismatch"
	case "branch-detached":
		state.Branch = "detached"
	case "dirty-uncommitted":
		state.Diff = "dirty-uncommitted"
	case "completed-clean-commit":
		state.Diff = "clean-task-commit"
		state.Review = "required"
	case "active-clean":
		state.Diff = "clean-no-task-commit"
	case "stale-active":
		state.Diff = "clean-no-task-commit-stale"
	case "stale-no-base-commit", "no-base-commit":
		state.Diff = "unknown-base"
	case "cleanup-pending":
		state.Cleanup = "needed"
		state.Review = "accepted"
	case "blocked-ledger-status":
		state.Setup = "blocked"
		state.Worktree = "not-present-or-not-inspected"
		state.Branch = "not-inspected"
		state.Review = "blocked"
	case "terminal-quiet":
		state.Setup = "complete"
		state.Worktree = "not-present-or-not-inspected"
		state.Branch = "not-inspected"
		state.Review = "terminal"
		state.Cleanup = "complete"
	}
	switch status {
	case "completed-unreviewed":
		state.Review = "required"
	case "cleanup-needed":
		state.Cleanup = "needed"
	case "blocked":
		if state.Review == "not-ready" {
			state.Review = "blocked"
		}
	case "merged", "released":
		if state.Cleanup == "unknown" {
			state.Cleanup = "not-present-or-not-inspected"
		}
	case "cleaned":
		state.Cleanup = "complete"
	}
	return state
}

func inspectTask(task Task, staleAfter time.Duration) Observation {
	if task.Status == "blocked" {
		return taskObservation(task, "blocked", "resolve recorded blocker before waiting or dispatching", "Task is recorded as blocked; ledger terminal blocker takes precedence over pending setup/worktree hints.", "", "blocked-ledger-status")
	}
	if isTerminalStatus(task.Status) {
		if task.Worktree != "" {
			worktree := expandPath(task.Worktree)
			if _, err := os.Stat(worktree); err == nil && task.Status != "rejected" {
				return taskObservation(task, "cleanup-needed", "remove accepted task worktree and delete local task branch if safe", fmt.Sprintf("Task is %s but worktree still exists: %s", task.Status, worktree), "", "cleanup-pending")
			}
		}
		return taskObservation(task, task.Status, "quiet", fmt.Sprintf("Task is recorded as %s.", task.Status), "", "terminal-quiet")
	}
	if task.Worktree == "" {
		if task.PendingWorktreeID != "" {
			statusValue := "pending-setup"
			action := "wait for Codex App worktree setup to finish, then append worktree and branch"
			note := fmt.Sprintf("Pending worktree setup id recorded: %s", task.PendingWorktreeID)
			signal := "pending-setup"
			if isTaskStale(task, staleAfter) {
				statusValue = "stale-needs-inspection"
				action = "inspect pending setup and decide whether to re-dispatch or abandon"
				note = fmt.Sprintf("Pending worktree setup id %s is older than %s.", task.PendingWorktreeID, staleAfter)
				signal = "pending-setup-stale"
			}
			return taskObservation(task, statusValue, action, note, "", signal)
		}
		return taskObservation(task, "blocked", "record missing worktree path", "Task has no worktree path in ledger.", "", "missing-worktree-path")
	}
	worktree := expandPath(task.Worktree)
	if _, err := os.Stat(worktree); err != nil {
		statusValue := "pending-setup"
		action := "verify setup or mark stale if expired"
		note := fmt.Sprintf("Worktree does not exist: %s", worktree)
		signal := "missing-worktree"
		if isTaskStale(task, staleAfter) {
			statusValue = "stale-needs-inspection"
			action = "inspect pending setup and decide whether to re-dispatch or abandon"
			note = fmt.Sprintf("Worktree does not exist and the last observation is older than %s: %s", staleAfter, worktree)
			signal = "missing-worktree-stale"
		}
		return taskObservation(task, statusValue, action, note, "", signal)
	}
	status, err := gitOutput(worktree, "status", "--short", "--branch")
	if err != nil {
		return taskObservation(task, "blocked", "inspect worktree git state", err.Error(), "", "git-status-error")
	}
	branch := currentBranch(status)
	if task.Branch != "" && branch != "" && branch != task.Branch {
		return taskObservation(task, "blocked", "fix branch mismatch before review", fmt.Sprintf("Expected %s, found %s.", task.Branch, branch), status, "branch-mismatch")
	}
	if task.Branch != "" && branch == "" {
		return taskObservation(task, "blocked", "reattach worker worktree to the recorded task branch before review", fmt.Sprintf("Expected %s, but git status did not report an attached branch.", task.Branch), status, "branch-detached")
	}
	if hasDirtyChanges(status) {
		return taskObservation(task, "stale-needs-inspection", "inspect uncommitted scoped diff or nudge same worker", "Worktree has uncommitted changes.", status, "dirty-uncommitted")
	}
	commitsAfterBase, known := hasCommitsAfterBase(worktree, task.BaseCommit)
	if known && commitsAfterBase {
		return taskObservation(task, "completed-unreviewed", "orchestrator review required before merge", "Clean worktree has commits after baseCommit.", status, "completed-clean-commit")
	}
	if !known {
		statusValue := task.Status
		if statusValue == "" {
			statusValue = "active"
		}
		if statusValue == "active" && isTaskStale(task, staleAfter) {
			return taskObservation(task, "stale-needs-inspection", "inspect manually", fmt.Sprintf("Task has no comparable baseCommit and the last observation is older than %s.", staleAfter), status, "stale-no-base-commit")
		}
		return taskObservation(task, statusValue, "inspect manually", "Could not compare baseCommit; ledger may be a template or base is missing.", status, "no-base-commit")
	}
	if task.Status == "active" && isTaskStale(task, staleAfter) {
		return taskObservation(task, "stale-needs-inspection", "inspect recent thread messages or nudge same worker", fmt.Sprintf("Clean worktree has no commits after baseCommit, and last observation is older than %s.", staleAfter), status, "stale-active")
	}
	return taskObservation(task, "active", "quiet", "Clean worktree has no commits after baseCommit.", status, "active-clean")
}

func inspectTaskWithGitWorktrees(task Task, staleAfter time.Duration, entries []GitWorktreeEntry) Observation {
	if task.Worktree != "" || task.Branch == "" || isTerminalStatus(task.Status) || task.Status == "blocked" {
		return inspectTask(task, staleAfter)
	}
	entry, ok := findWorktreeByBranch(entries, task.Branch)
	if !ok {
		return inspectTask(task, staleAfter)
	}
	reconciled := task
	reconciled.Worktree = entry.Path
	observation := inspectTask(reconciled, staleAfter)
	observation.Worktree = entry.Path
	observation.Branch = firstNonEmpty(observation.Branch, task.Branch)
	observation.Signal = firstNonEmpty(observation.Signal, "pending-setup-worktree-found")
	observation.Action = "run dispatch reconcile to record the real worktree/branch in ledger before review or new dispatch"
	prefix := fmt.Sprintf("Git worktree exists for recorded branch %s at %s, but ledger still has no worktree path.", task.Branch, entry.Path)
	if observation.Note != "" {
		observation.Note = prefix + " " + observation.Note
	} else {
		observation.Note = prefix
	}
	observation.State.Setup = "worktree-found-ledger-missing"
	observation.State.Worktree = "present-unrecorded"
	observation.State.Branch = "matched"
	return observation
}

func findWorktreeByBranch(entries []GitWorktreeEntry, branch string) (*GitWorktreeEntry, bool) {
	branch = shortBranchName(strings.TrimSpace(branch))
	if branch == "" {
		return nil, false
	}
	for index := range entries {
		if entries[index].Branch == branch {
			return &entries[index], true
		}
	}
	return nil, false
}

func loadRepoHeartbeatStatus(repo string) *HeartbeatStatus {
	reportPath, ok := resolveOptionalHeartbeatReportPath(expandPath(repo), "")
	if !ok {
		return nil
	}
	summary, err := loadObserveSummary(reportPath)
	if err != nil || summary.HeartbeatStatus == nil {
		return nil
	}
	return summary.HeartbeatStatus
}

func loadLedger(path string) (Ledger, error) {
	target, err := absolutePersistencePath(path)
	if err != nil {
		return Ledger{}, err
	}
	var ledger Ledger
	if err := withPersistenceLock(target, func() error {
		if err := recoverPendingPersistenceTransactionLocked(target); err != nil {
			return err
		}
		var err error
		ledger, err = loadLedgerUnlocked(target)
		return err
	}); err != nil {
		return Ledger{}, err
	}
	return ledger, nil
}

func loadLedgerUnlocked(path string) (Ledger, error) {
	var ledger Ledger
	data, err := os.ReadFile(expandPath(path))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ledger, fmt.Errorf("ledger not found: %s (run init first)", path)
		}
		return ledger, err
	}
	if err := json.Unmarshal(data, &ledger); err != nil {
		return ledger, err
	}
	ledger.persistenceSnapshot = append([]byte(nil), data...)
	return ledger, nil
}

func saveLedger(path string, ledger *Ledger) error {
	if ledger == nil {
		return errors.New("cannot save a nil ledger")
	}
	target := expandPath(path)
	return withPersistenceLock(target, func() error {
		// A stale writer fails instead of merging unknown command semantics. The
		// caller must reload and rerun the full operation after this error.
		// Callers that also emit an event must use commitLedgerAndEvents so the
		// snapshot and audit record share one recoverable commit boundary.
		if len(ledger.persistenceSnapshot) == 0 {
			return errors.New("ledger must be loaded before saving")
		}
		current, err := loadLedgerUnlocked(target)
		if err != nil {
			return err
		}
		if !bytes.Equal(ledger.persistenceSnapshot, current.persistenceSnapshot) {
			return fmt.Errorf("ledger changed since it was loaded; reload and retry: %s", target)
		}
		ledger.UpdatedAt = nowISO()
		data, err := ledgerJSONForSave(*ledger, ledger.persistenceSnapshot)
		if err != nil {
			return err
		}
		if err := writeJSONDataAtomic(target, data); err != nil {
			return err
		}
		ledger.persistenceSnapshot = append([]byte(nil), data...)
		return nil
	})
}

func ledgerJSONForSave(ledger Ledger, original []byte) ([]byte, error) {
	updated, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		return nil, err
	}
	updated = append(updated, '\n')
	if len(original) == 0 {
		return updated, nil
	}
	return preserveUnknownJSONFields(original, updated)
}

func preserveUnknownJSONFields(original []byte, updated []byte) ([]byte, error) {
	merged, err := mergeUnknownJSONValue(json.RawMessage(original), json.RawMessage(updated), ledgerJSONLedgerKind)
	if err != nil {
		return nil, err
	}
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, merged, "", "  "); err != nil {
		return nil, err
	}
	return append(formatted.Bytes(), '\n'), nil
}

type ledgerJSONSchema uint8

const (
	ledgerJSONLedgerKind ledgerJSONSchema = iota
	campaignJSONKind
	taskJSONKind
	budgetJSONKind
	constraintJSONKind
	reviewFindingCountsJSONKind
	routineRunJSONKind
	misalignmentJSONKind
	tasksArrayJSONKind
	routineRunsArrayJSONKind
	misalignmentArrayJSONKind
	opaqueObjectJSONKind
	opaqueArrayJSONKind
)

func mergeUnknownJSONValue(original json.RawMessage, updated json.RawMessage, kind ledgerJSONSchema) (json.RawMessage, error) {
	if kind == opaqueObjectJSONKind || kind == opaqueArrayJSONKind {
		return append(json.RawMessage(nil), updated...), nil
	}

	var originalObject map[string]json.RawMessage
	if err := json.Unmarshal(original, &originalObject); err == nil && originalObject != nil {
		var updatedObject map[string]json.RawMessage
		if err := json.Unmarshal(updated, &updatedObject); err != nil || updatedObject == nil {
			return append(json.RawMessage(nil), updated...), nil
		}
		for key, originalValue := range originalObject {
			updatedValue, ok := updatedObject[key]
			if !ok {
				if !knownLedgerJSONField(kind, key) {
					updatedObject[key] = originalValue
				}
				continue
			}
			mergedValue, err := mergeUnknownJSONValue(originalValue, updatedValue, ledgerJSONChildKind(kind, key))
			if err != nil {
				return nil, err
			}
			updatedObject[key] = mergedValue
		}
		return json.Marshal(updatedObject)
	}

	var originalArray []json.RawMessage
	if err := json.Unmarshal(original, &originalArray); err == nil && originalArray != nil {
		var updatedArray []json.RawMessage
		if err := json.Unmarshal(updated, &updatedArray); err != nil || updatedArray == nil {
			return append(json.RawMessage(nil), updated...), nil
		}
		limit := len(originalArray)
		if len(updatedArray) < limit {
			limit = len(updatedArray)
		}
		elementKind := ledgerJSONArrayElementKind(kind)
		if elementKind == opaqueObjectJSONKind || elementKind == opaqueArrayJSONKind {
			return append(json.RawMessage(nil), updated...), nil
		}
		for index := 0; index < limit; index++ {
			mergedValue, err := mergeUnknownJSONValue(originalArray[index], updatedArray[index], elementKind)
			if err != nil {
				return nil, err
			}
			updatedArray[index] = mergedValue
		}
		return json.Marshal(updatedArray)
	}

	return append(json.RawMessage(nil), updated...), nil
}

func knownLedgerJSONField(kind ledgerJSONSchema, field string) bool {
	var fields []string
	switch kind {
	case ledgerJSONLedgerKind:
		fields = []string{"version", "projectRoot", "defaultBranch", "remote", "pushPolicy", "dispatchMode", "dispatchNote", "campaign", "maxConcurrency", "createdAt", "updatedAt", "tasks", "routineRuns", "misalignmentEvents"}
	case campaignJSONKind:
		fields = []string{"id", "outcome", "authority", "status", "exitCriteria", "remainingPackages", "currentPackageId", "blockedReason", "note", "updatedAt"}
	case taskJSONKind:
		fields = []string{"id", "title", "packageId", "threadId", "pendingWorktreeId", "worktree", "branch", "baseCommit", "status", "budget", "writeSet", "gates", "evidence", "constraintStack", "lastObservation", "history"}
	case budgetJSONKind:
		fields = []string{"maxRuntimeMinutes", "reviewBudgetMinutes", "note"}
	case constraintJSONKind:
		fields = []string{"userInstruction", "constraints", "allowedPaths", "forbiddenPaths", "requiredGates", "evidenceBoundary", "authority", "packageId", "packageSwitchReason"}
	case reviewFindingCountsJSONKind:
		fields = []string{"p0", "p1", "p2", "p3", "other"}
	case routineRunJSONKind:
		fields = []string{"at", "routineId", "taskId", "packageId", "reviewer", "reportPath", "status", "findingCounts", "evidence", "actionsTaken", "needsHuman", "blockedReason", "nextSuggestedAction"}
	case misalignmentJSONKind:
		fields = []string{"at", "category", "source", "taskId", "packageId", "severity", "status", "evidenceLabel", "note", "resolution"}
	}
	return containsString(fields, field)
}

func ledgerJSONChildKind(kind ledgerJSONSchema, field string) ledgerJSONSchema {
	switch kind {
	case ledgerJSONLedgerKind:
		switch field {
		case "campaign":
			return campaignJSONKind
		case "tasks":
			return tasksArrayJSONKind
		case "routineRuns":
			return routineRunsArrayJSONKind
		case "misalignmentEvents":
			return misalignmentArrayJSONKind
		}
	case taskJSONKind:
		switch field {
		case "budget":
			return budgetJSONKind
		case "constraintStack":
			return constraintJSONKind
		}
	case routineRunJSONKind:
		if field == "findingCounts" {
			return reviewFindingCountsJSONKind
		}
	}
	return opaqueObjectJSONKind
}

func ledgerJSONArrayElementKind(kind ledgerJSONSchema) ledgerJSONSchema {
	switch kind {
	case tasksArrayJSONKind:
		return taskJSONKind
	case routineRunsArrayJSONKind:
		return routineRunJSONKind
	case misalignmentArrayJSONKind:
		return misalignmentJSONKind
	default:
		return opaqueObjectJSONKind
	}
}

func findTaskIndex(tasks []Task, id string) int {
	for index, task := range tasks {
		if task.ID == id {
			return index
		}
	}
	return -1
}

func loadRoutineRunReport(path string) (RoutineRunReport, error) {
	var report RoutineRunReport
	data, err := os.ReadFile(expandPath(path))
	if err != nil {
		return report, err
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return report, err
	}
	return report, nil
}

func validateRoutineRunReport(report RoutineRunReport) error {
	if strings.TrimSpace(report.RoutineID) == "" {
		return errors.New("routine report requires routineId")
	}
	if !containsString([]string{"passed", "failed", "blocked"}, report.Status) {
		return errors.New("routine report status must be passed, failed, or blocked")
	}
	evidence := normalizedEvidence(report.Evidence)
	if len(evidence["direct"])+len(evidence["proxy"])+len(evidence["local"])+len(evidence["blocked"]) == 0 {
		return errors.New("routine report requires at least one evidence item")
	}
	if len(report.ActionsTaken) == 0 {
		return errors.New("routine report requires at least one actionsTaken item")
	}
	for index, action := range report.ActionsTaken {
		if strings.TrimSpace(action) == "" {
			return fmt.Errorf("routine report actionsTaken[%d] must not be empty", index)
		}
	}
	if strings.TrimSpace(report.NextSuggestedAction) == "" {
		return errors.New("routine report requires nextSuggestedAction")
	}
	if report.Status == "blocked" && strings.TrimSpace(report.BlockedReason) == "" {
		return errors.New("blocked routine report requires blockedReason")
	}
	return nil
}

func normalizedEvidence(evidence map[string][]string) map[string][]string {
	normalized := map[string][]string{
		"direct":  {},
		"proxy":   {},
		"local":   {},
		"blocked": {},
	}
	for _, key := range []string{"direct", "proxy", "local", "blocked"} {
		for _, item := range evidence[key] {
			if strings.TrimSpace(item) != "" {
				normalized[key] = append(normalized[key], item)
			}
		}
	}
	return normalized
}

func nonEmptyStrings(values []string) []string {
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			normalized = append(normalized, value)
		}
	}
	return normalized
}

func addOptionalGitEvidence(report *RoutineRunReport, worktree string, args ...string) {
	out, err := gitOutput(worktree, args...)
	label := "git " + strings.Join(args, " ")
	if err != nil {
		report.Evidence["local"] = append(report.Evidence["local"], label+" failed while collecting optional local evidence: "+err.Error())
		return
	}
	if strings.TrimSpace(out) == "" {
		out = "(no output)"
	}
	report.Evidence["local"] = append(report.Evidence["local"], label+":\n"+out)
}

func formatOptionalStringMap(values map[string]string) string {
	if len(values) == 0 {
		return "(none recorded)"
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		if values[key] == "" {
			continue
		}
		parts = append(parts, key+"="+values[key])
	}
	if len(parts) == 0 {
		return "(none recorded)"
	}
	return strings.Join(parts, ", ")
}

func formatTaskHistory(history []map[string]string, limit int) string {
	if len(history) == 0 {
		return "(none recorded)"
	}
	if limit <= 0 || limit > len(history) {
		limit = len(history)
	}
	start := len(history) - limit
	items := make([]string, 0, limit)
	for index, event := range history[start:] {
		items = append(items, fmt.Sprintf("#%d{%s}", start+index+1, formatOptionalStringMap(event)))
	}
	return strings.Join(items, "; ")
}

func recentRoutineRuns(runs []RoutineRun, limit int) []RoutineRun {
	if limit <= 0 || len(runs) == 0 {
		return nil
	}
	start := len(runs) - limit
	if start < 0 {
		start = 0
	}
	recent := append([]RoutineRun(nil), runs[start:]...)
	for left, right := 0, len(recent)-1; left < right; left, right = left+1, right-1 {
		recent[left], recent[right] = recent[right], recent[left]
	}
	return recent
}

func inspectIntegration(projectRoot string) IntegrationState {
	root := expandPath(projectRoot)
	if root == "" {
		root = "."
	}
	state := IntegrationState{Path: root}
	status, err := gitOutput(root, "status", "--short", "--branch")
	if err != nil {
		state.Error = err.Error()
		return state
	}
	state.GitStatus = status
	state.StateDirStatus = strings.Join(stateDirStatusLines(status), "\n")
	state.BusinessGitStatus = strings.Join(businessStatusLines(status), "\n")
	state.StateDirChanges = state.StateDirStatus != ""
	state.Dirty = hasDirtyChangesIgnoringStateDir(status)
	state.StateDirOnly = state.StateDirChanges && !state.Dirty
	return state
}

func isTaskStale(task Task, threshold time.Duration) bool {
	if threshold <= 0 {
		return false
	}
	at := task.LastObservation["at"]
	if at == "" && len(task.History) > 0 {
		at = task.History[len(task.History)-1]["at"]
	}
	if at == "" {
		return false
	}
	observed, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return false
	}
	return time.Since(observed) > threshold
}

func countObservationStatuses(observations []Observation) map[string]int {
	counts := map[string]int{}
	for _, observation := range observations {
		status := observation.Status
		if status == "" {
			status = "unknown"
		}
		counts[status]++
	}
	return counts
}

func calculateReviewPressure(counts map[string]int, maxConcurrency int) ReviewPressure {
	if maxConcurrency <= 0 {
		maxConcurrency = 2
	}
	active := counts["active"]
	pending := counts["pending-setup"]
	usedSlots := active + pending + counts["reviewing"]
	available := maxConcurrency - usedSlots
	if available < 0 {
		available = 0
	}
	return ReviewPressure{
		MaxConcurrency:   maxConcurrency,
		Active:           active,
		PendingSetup:     pending,
		ReviewNeeded:     counts["completed-unreviewed"],
		Stale:            counts["stale-needs-inspection"],
		Blocked:          counts["blocked"],
		CleanupNeeded:    counts["cleanup-needed"],
		AvailableSlots:   available,
		ReviewQueueLimit: 1,
	}
}

func summarizeObservations(ledger Ledger, integration IntegrationState, counts map[string]int, pressure ReviewPressure, packages PackageSummary) (string, []string) {
	if integration.Error != "" {
		return "blocked", []string{"Inspect integration checkout git state before dispatching or merging."}
	}
	if integration.Dirty {
		return "blocked", []string{"Integration checkout is dirty; classify local changes before dispatching or merging."}
	}
	switch {
	case counts["blocked"] > 0:
		return "blocked", []string{"Resolve blocked task setup/state before dispatching new work."}
	case counts["completed-unreviewed"] > 0:
		if pressure.ReviewNeeded > pressure.ReviewQueueLimit {
			return "review-needed", []string{"Review queue is saturated; review completed task commits before dispatching more work."}
		}
		return "review-needed", []string{"Review completed task commits, run gates, then merge or reject."}
	case counts["cleanup-needed"] > 0:
		return "cleanup-needed", []string{"Cleanup accepted task worktrees/branches before dispatching more work."}
	case counts["stale-needs-inspection"] > 0:
		return "stale", []string{"Inspect stale task worktrees and either nudge, take over, abandon, or mark blocked."}
	}
	switch normalizedDispatchMode(ledger.DispatchMode) {
	case "drain":
		return "dispatch-draining", []string{"Dispatch mode is drain; close existing work, but do not dispatch new workers."}
	case "paused":
		return "dispatch-paused", []string{"Dispatch mode is paused; do not dispatch new workers until run-mode is active."}
	}
	if pressure.Active > 0 || pressure.PendingSetup > 0 {
		return "quiet", []string{"Active or pending worker exists; wait for package-lane progress or reconcile setup before dispatching more work."}
	}
	if ledger.Campaign != nil {
		if err := validateCampaignState(ledger.Campaign); err != nil {
			return "campaign-invalid", []string{"Repair the durable campaign contract before dispatching or pausing: " + err.Error()}
		}
		switch ledger.Campaign.Status {
		case "active":
			if nextPackage, ok := campaignDispatchPackage(ledger.Campaign, packages); ok {
				return "campaign-switch-ready", []string{"Dispatch only campaign package `" + nextPackage + "` under the recorded campaign authority."}
			}
			return "campaign-needs-decision", []string{"Record the next campaign package, or mark the campaign completed, blocked, or user-paused."}
		case "blocked":
			return "campaign-blocked", []string{"Keep dispatch stopped and report the recorded campaign blocker."}
		case "completed":
			return "campaign-completed", []string{"Do not dispatch more work for the completed campaign."}
		case "user-paused":
			return "campaign-user-paused", []string{"Keep the campaign paused until the user explicitly resumes it."}
		}
	}
	if pressure.AvailableSlots > 0 {
		return "dispatch-possible", []string{"Capacity is available; dispatch the next safe roadmap task if one exists."}
	}
	return "quiet", []string{"Active tasks are within concurrency limit; continue monitoring."}
}

func normalizedDispatchMode(mode string) string {
	switch strings.TrimSpace(mode) {
	case "", "active":
		return "active"
	case "drain":
		return "drain"
	case "paused":
		return "paused"
	default:
		return "active"
	}
}

func isTerminalStatus(status string) bool {
	switch status {
	case "merged", "released", "cleaned", "rejected", "abandoned":
		return true
	default:
		return false
	}
}

func inspectHeartbeatGap(eventsPath string, interval time.Duration, missedAfter time.Duration, currentAt string) *HeartbeatStatus {
	current, err := time.Parse(time.RFC3339, currentAt)
	if err != nil {
		current = time.Now()
		currentAt = current.Format(time.RFC3339)
	}
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	if missedAfter <= 0 {
		missedAfter = interval * 3
	}
	status := &HeartbeatStatus{
		EvidenceLabel:      "local/static",
		Status:             "unknown",
		CurrentHeartbeatAt: currentAt,
		ExpectedInterval:   interval.String(),
		MissedAfter:        missedAfter.String(),
		Note:               "No previous heartbeat event was found; missed wakeup detection starts from this run.",
	}
	previous, ok := latestHeartbeatEventAt(eventsPath)
	if !ok {
		return status
	}
	gap := current.Sub(previous)
	if gap < 0 {
		gap = 0
	}
	status.LastHeartbeatAt = previous.Format(time.RFC3339)
	status.Gap = gap.String()
	status.GapMinutes = int(gap.Minutes())
	status.Status = "ok"
	status.Note = "Previous heartbeat is within the local/static missed heartbeat threshold."
	if gap > missedAfter {
		status.Status = "missed"
		if interval > 0 {
			status.EstimatedMissedRuns = int(gap/interval) - 1
			if status.EstimatedMissedRuns < 1 {
				status.EstimatedMissedRuns = 1
			}
		}
		status.Note = fmt.Sprintf("Possible missed heartbeat: gap %s exceeded threshold %s. This is local/static evidence only; it does not prove why Codex App did not wake the thread.", gap, missedAfter)
	}
	return status
}

func latestHeartbeatEventAt(eventsPath string) (time.Time, bool) {
	data, err := os.ReadFile(expandPath(eventsPath))
	if err != nil {
		return time.Time{}, false
	}
	var latest time.Time
	found := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		if fmt.Sprint(event["type"]) != "heartbeat" {
			continue
		}
		atText := strings.TrimSpace(fmt.Sprint(event["at"]))
		if atText == "" || atText == "<nil>" {
			continue
		}
		at, err := time.Parse(time.RFC3339, atText)
		if err != nil {
			continue
		}
		if !found || at.After(latest) {
			latest = at
			found = true
		}
	}
	return latest, found
}

func inspectRoutineBudgetCoverage(dir string) (routineBudgetCoverage, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return routineBudgetCoverage{}, err
	}
	coverage := routineBudgetCoverage{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return coverage, err
		}
		var spec RoutineSpec
		if err := json.Unmarshal(data, &spec); err != nil {
			return coverage, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		id := strings.TrimSpace(spec.ID)
		if id == "" {
			id = strings.TrimSuffix(entry.Name(), ".json")
		}
		coverage.Total++
		if spec.MaxRuntimeMinutes > 0 {
			coverage.WithMaxRuntime++
		} else {
			coverage.MissingMaxRuntime = append(coverage.MissingMaxRuntime, id)
		}
		if spec.ReviewBudgetMinutes > 0 {
			coverage.WithReviewBudget++
		} else {
			coverage.MissingReviewBudget = append(coverage.MissingReviewBudget, id)
		}
		if spec.MaxRuntimeMinutes > 0 && spec.ReviewBudgetMinutes > 0 {
			coverage.WithBoth++
		}
		if spec.MaxRuntimeMinutes > 0 || spec.ReviewBudgetMinutes > 0 {
			coverage.WithAnyBudget++
		} else {
			coverage.WithoutAnyBudget = append(coverage.WithoutAnyBudget, id)
		}
	}
	sort.Strings(coverage.MissingMaxRuntime)
	sort.Strings(coverage.MissingReviewBudget)
	sort.Strings(coverage.WithoutAnyBudget)
	if coverage.Total == 0 {
		return coverage, errors.New("no routine spec JSON files found")
	}
	return coverage, nil
}

func (coverage routineBudgetCoverage) summary() string {
	parts := []string{
		fmt.Sprintf("Routine budget metadata coverage: total=%d withMaxRuntime=%d withReviewBudget=%d withBoth=%d withAnyBudget=%d withoutAnyBudget=%d.",
			coverage.Total,
			coverage.WithMaxRuntime,
			coverage.WithReviewBudget,
			coverage.WithBoth,
			coverage.WithAnyBudget,
			len(coverage.WithoutAnyBudget),
		),
	}
	if len(coverage.MissingMaxRuntime) > 0 {
		parts = append(parts, "missing maxRuntimeMinutes: "+formatStringList(coverage.MissingMaxRuntime)+".")
	}
	if len(coverage.MissingReviewBudget) > 0 {
		parts = append(parts, "missing reviewBudgetMinutes: "+formatStringList(coverage.MissingReviewBudget)+".")
	}
	return strings.Join(parts, " ")
}

func budgetPolicyBoundaryIssues(path string, text string) []string {
	lower := strings.ToLower(text)
	issues := []string{}
	if !strings.Contains(lower, "budget-policy-report") {
		issues = append(issues, path+" is missing budget-policy-report boundary wording.")
	}
	if !strings.Contains(lower, "review-only") && !strings.Contains(text, "只读") {
		issues = append(issues, path+" is missing review-only/read-only budget-policy wording.")
	}
	for _, phrase := range []string{"kill workers", "automatic killing", "dispatch enforcement", "make dispatch eligibility decisions"} {
		if strings.Contains(lower, phrase) && !containsNearbyNegation(lower, phrase) {
			issues = append(issues, fmt.Sprintf("%s contains budget control wording without nearby negation: %q.", path, phrase))
		}
	}
	sort.Strings(issues)
	return issues
}

func containsNearbyNegation(text string, phrase string) bool {
	index := strings.Index(text, phrase)
	if index < 0 {
		return false
	}
	start := index - 80
	if start < 0 {
		start = 0
	}
	window := text[start : index+len(phrase)]
	for _, negation := range []string{"not ", "no ", "does not ", "must not ", "without ", "不会", "不能", "不得", "不要", "不做", "不引入"} {
		if strings.Contains(window, negation) {
			return true
		}
	}
	return false
}

func ledgerUnknownTimingEvidence(tasks []Task) []string {
	evidence := []string{}
	for _, task := range tasks {
		if task.Budget == nil {
			continue
		}
		if task.Budget.MaxRuntimeMinutes > 0 {
			if _, ok := taskRecordedAt(task); !ok {
				evidence = append(evidence, fmt.Sprintf("Task %s has a runtime budget but no usable ledger start timestamp; runtime elapsed time is unknown.", task.ID))
			}
		}
		if task.Budget.ReviewBudgetMinutes > 0 && task.Status == "completed-unreviewed" {
			if _, ok := taskReviewReadyAt(task); !ok {
				evidence = append(evidence, fmt.Sprintf("Task %s is review-ready but has no recorded review-ready timestamp; human review elapsed time is unknown.", task.ID))
			}
		}
	}
	sort.Strings(evidence)
	return evidence
}
