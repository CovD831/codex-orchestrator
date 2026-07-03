package main

import (
	"fmt"
	"strings"
)

func packageReviewStatus(current string, run RoutineRun) string {
	reviewer := strings.TrimSpace(run.Reviewer)
	if reviewer == "" {
		reviewer = "external"
	}
	status := reviewer + ":" + strings.TrimSpace(run.Status)
	if current == "" {
		return status
	}
	if strings.Contains(current, reviewer+":") {
		parts := strings.Split(current, ", ")
		for index, part := range parts {
			if strings.HasPrefix(part, reviewer+":") {
				parts[index] = status
			}
		}
		return strings.Join(parts, ", ")
	}
	return current + ", " + status
}

func applyPackageReviewPolicy(row *PackageStatusItem) {
	risk := packageReviewRisk(*row)
	decision := reviewDecisionForRisk(defaultReviewPolicy(), risk, row.TaskCount)
	row.ReviewDecision = decision
	row.ReviewRequired = decision == "one-reviewer" || decision == "two-reviewers"
	if !row.ReviewRequired {
		return
	}
	if !packageExternalReviewMissing(row.ReviewStatus) {
		return
	}
	row.ReviewNextAction = fmt.Sprintf("Generate a package review pack and run/import the required reviewer evidence before treating `%s` as fully closed.", row.ID)
	if row.Status == "cleaned" || row.Status == "review-only" {
		row.Status = "review-needed"
		row.NextSuggestedAction = row.ReviewNextAction
	}
}

func applyPackageCloseoutHint(row *PackageStatusItem) {
	row.CloseoutStatus = "open"
	row.CloseoutReason = "package still has local orchestration pressure."
	row.CloseoutNextAction = firstNonEmpty(row.NextSuggestedAction, "Continue the current package lane.")
	switch row.Status {
	case "blocked":
		row.CloseoutStatus = "blocked"
		row.CloseoutReason = "one or more package workers are blocked."
		row.CloseoutNextAction = "Resolve, defer, or explicitly record the blocker before switching packages."
	case "review-needed":
		row.CloseoutStatus = "review-needed"
		row.CloseoutReason = "package has completed worker(s) or review debt that still need orchestrator acceptance."
		row.CloseoutNextAction = firstNonEmpty(row.ReviewNextAction, "Review completed worker(s), run gates, then merge or reject.")
	case "cleanup-needed":
		row.CloseoutStatus = "cleanup-needed"
		row.CloseoutReason = "accepted package work still has worktree/branch cleanup pressure."
		row.CloseoutNextAction = "Clean accepted package worktree/branch, then refresh status."
	case "attention-needed":
		row.CloseoutStatus = "attention-needed"
		row.CloseoutReason = "package contains task states that are not cleanly terminal."
		row.CloseoutNextAction = "Inspect package task status before treating this lane as closed."
	case "active":
		row.CloseoutStatus = "active"
		row.CloseoutReason = "package has active or pending worker progress."
		row.CloseoutNextAction = "Wait for same-package worker progress; do not fill capacity with unrelated work."
	case "review-only":
		row.CloseoutStatus = "review-only"
		row.CloseoutReason = "package has no worker tasks and only package-level routine output."
		row.CloseoutNextAction = "Review package routine output before closing or dispatching package work."
	case "cleaned":
		if row.TaskCount > 0 && packageTerminalCount(*row) >= row.TaskCount {
			row.CloseoutStatus = "candidate-closed"
			row.CloseoutReason = "all recorded package workers are terminal and no local review/cleanup/blocked pressure remains."
			row.CloseoutNextAction = "If the roadmap has no same-package next worker, record package closed/no-next before switching product lanes."
		} else {
			row.CloseoutStatus = "idle"
			row.CloseoutReason = "package has no current local pressure, but task progress is not fully terminal."
			row.CloseoutNextAction = "Choose the next coherent worker in this package or explicitly close/defer it."
		}
	default:
		row.CloseoutStatus = "unknown"
		row.CloseoutReason = "package status is not recognized by the closeout helper."
		row.CloseoutNextAction = "Inspect package row before dispatching or switching lanes."
	}
}

func packageTerminalCount(row PackageStatusItem) int {
	total := 0
	for _, status := range []string{"merged", "released", "cleaned", "rejected", "abandoned"} {
		total += row.Counts[status]
	}
	return total
}

func packageExternalReviewMissing(reviewStatus string) bool {
	reviewStatus = strings.TrimSpace(strings.ToLower(reviewStatus))
	return reviewStatus == "" || reviewStatus == "external-review-not-recorded"
}

func packageReviewRisk(row PackageStatusItem) string {
	return packageReviewRiskWithPolicy(row, defaultReviewPolicy())
}

func packageReviewRiskWithPolicy(row PackageStatusItem, policy ReviewPolicy) string {
	id := normalizedRiskText(row.ID)
	for _, requirement := range policy.Trigger.RequireForRisk {
		if riskRequirementMatchesPackageID(requirement, id) {
			return "high"
		}
	}
	// Domain aliases intentionally stay narrower than arbitrary substring
	// matching. In particular, do not match bare "pre"; it would catch
	// unrelated words such as preview or preflight.
	for _, alias := range []string{
		"protocol", "proto", "schema", "permission", "rbac", "pax", "printer",
		"device", "sms", "email", "webhook", "prod",
	} {
		if riskRequirementMatchesPackageID(alias, id) {
			return "high"
		}
	}
	if row.TaskCount >= policy.Trigger.MinTasksInPackage {
		return "medium"
	}
	return "low"
}

func riskRequirementMatchesPackageID(requirement string, normalizedID string) bool {
	requirement = normalizedRiskText(requirement)
	if requirement == "" || normalizedID == "" {
		return false
	}
	if strings.Contains(normalizedID, requirement) {
		return true
	}
	parts := strings.Fields(requirement)
	if len(parts) <= 1 {
		return riskTokenPresent(normalizedID, requirement)
	}
	for _, part := range parts {
		if !riskTokenPresent(normalizedID, part) {
			return false
		}
	}
	return true
}

func riskTokenPresent(normalizedID string, token string) bool {
	for _, part := range strings.Fields(normalizedID) {
		if part == token {
			return true
		}
	}
	return false
}

func normalizedRiskText(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastSpace := true
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastSpace = false
			continue
		}
		if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func packageProgressLabel(row PackageStatusItem) string {
	done := row.Counts["merged"] + row.Counts["released"] + row.Counts["cleaned"]
	if row.TaskCount == 0 {
		return "0/0"
	}
	return fmt.Sprintf("%d/%d worker 已收口", done, row.TaskCount)
}

func packageProgressPercent(row PackageStatusItem) int {
	if row.TaskCount <= 0 {
		return 0
	}
	done := row.Counts["merged"] + row.Counts["released"] + row.Counts["cleaned"]
	percent := (done * 100) / row.TaskCount
	if percent < 0 {
		return 0
	}
	if percent > 100 {
		return 100
	}
	return percent
}

func packageHumanSummary(row PackageStatusItem) string {
	pieces := []string{packageProgressLabel(row)}
	if len(row.ActiveTaskIDs) > 0 {
		pieces = append(pieces, fmt.Sprintf("%d 个进行中", len(row.ActiveTaskIDs)))
	}
	if len(row.ReviewTaskIDs) > 0 {
		pieces = append(pieces, fmt.Sprintf("%d 个待验收", len(row.ReviewTaskIDs)))
	}
	if len(row.BlockedTaskIDs) > 0 {
		pieces = append(pieces, fmt.Sprintf("%d 个阻塞", len(row.BlockedTaskIDs)))
	}
	if len(row.CleanupTaskIDs) > 0 {
		pieces = append(pieces, fmt.Sprintf("%d 个待清理", len(row.CleanupTaskIDs)))
	}
	switch row.CloseoutStatus {
	case "candidate-closed":
		pieces = append(pieces, "候选收口：无本地待审/待清理压力")
	case "blocked":
		pieces = append(pieces, "未收口：有阻塞")
	case "review-needed":
		pieces = append(pieces, "未收口：待验收或 review")
	case "active":
		pieces = append(pieces, "未收口：有 worker 进行中")
	case "cleanup-needed":
		pieces = append(pieces, "未收口：待清理")
	}
	return strings.Join(pieces, "，")
}

func packageStatusAndAction(row PackageStatusItem) (string, string) {
	switch {
	case len(row.BlockedTaskIDs) > 0:
		return "blocked", "Resolve or explicitly defer package blockers before dispatching unrelated package work."
	case len(row.ReviewTaskIDs) > 0:
		return "review-needed", "Review completed package worker(s), run gates, then merge/push/cleanup if accepted; keep active workers in the same lane monitored."
	case len(row.CleanupTaskIDs) > 0:
		return "cleanup-needed", "Clean accepted package worktree/branch before continuing the package lane."
	case len(row.OtherTaskIDs) > 0:
		return "attention-needed", "Inspect package task status before treating this lane as closed."
	case len(row.ActiveTaskIDs) > 0:
		return "active", "Wait for active package worker progress; do not dispatch unrelated filler tasks."
	case row.TaskCount == 0:
		return "review-only", "Review package-level routine output before deciding whether package work is complete."
	default:
		return "cleaned", "Package has no active local task pressure; choose the next worker in the same lane or close the package."
	}
}

func packageStatusRank(status string) int {
	switch status {
	case "blocked":
		return 0
	case "review-needed":
		return 1
	case "cleanup-needed":
		return 2
	case "attention-needed":
		return 3
	case "active":
		return 4
	case "review-only":
		return 5
	case "cleaned":
		return 6
	default:
		return 7
	}
}

func jobStatusRank(status string) int {
	switch status {
	case "blocked":
		return 0
	case "completed-unreviewed":
		return 1
	case "cleanup-needed":
		return 2
	case "stale-needs-inspection":
		return 3
	case "pending-setup":
		return 4
	case "active":
		return 5
	case "merged", "released", "cleaned", "rejected", "abandoned":
		return 6
	default:
		return 7
	}
}
