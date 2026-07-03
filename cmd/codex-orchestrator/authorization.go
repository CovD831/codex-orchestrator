package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func postCleanupClaimVerification(task Task) ClaimVerificationReport {
	report := ClaimVerificationReport{
		EvidenceLabel: "local/static",
		Status:        "passed",
		Summary:       "Terminal ledger closeout exists; fresh worker worktree checks were intentionally skipped in post-cleanup mode.",
		Checks: []ClaimCheck{
			{
				Claim:            "task has terminal closeout state",
				Status:           "passed",
				RequiredEvidence: "ledger task status is merged, released, or cleaned",
				Evidence:         []string{"status=" + firstNonEmpty(task.Status, "unknown")},
			},
			{
				Claim:            "post-cleanup mode did not recreate worker state",
				Status:           "passed",
				RequiredEvidence: "report explicitly labels worktree proof as unavailable after cleanup",
				Evidence:         []string{"local/static post-cleanup ledger evidence only"},
			},
		},
	}
	if len(task.Gates) == 0 {
		report.Status = "needs-evidence"
		report.Summary = "Terminal ledger closeout exists, but no recorded gates were available in the task ledger."
		report.MissingEvidence = []string{"No ledger gates were recorded before cleanup."}
		report.Checks = append(report.Checks, ClaimCheck{
			Claim:            "verification gates were recorded before cleanup",
			Status:           "needs-evidence",
			RequiredEvidence: "task ledger includes credible gate commands",
			MissingEvidence:  []string{"No ledger gates were recorded before cleanup."},
		})
	} else {
		report.Checks = append(report.Checks, ClaimCheck{
			Claim:            "verification gates were recorded before cleanup",
			Status:           "passed",
			RequiredEvidence: "task ledger includes credible gate commands",
			Evidence:         []string{"recordedGates=" + strings.Join(task.Gates, " | ")},
		})
	}
	return report
}

func mergeLiveProofGates(current LiveProofGate, next LiveProofGate) LiveProofGate {
	if current.Status == "" {
		return next
	}
	if next.Status == "" {
		return current
	}
	current.Required = current.Required || next.Required
	current.WaiverRequired = current.WaiverRequired || next.WaiverRequired
	current.Evidence = uniqueSortedStrings(append(current.Evidence, next.Evidence...))
	current.MissingEvidence = uniqueSortedStrings(append(current.MissingEvidence, next.MissingEvidence...))
	if current.WaiverRequired || next.WaiverRequired {
		current.Status = "blocked-or-waiver-required"
	}
	if current.Boundary == "" {
		current.Boundary = next.Boundary
	}
	return current
}

func mergeClaimVerificationReports(current ClaimVerificationReport, next ClaimVerificationReport) ClaimVerificationReport {
	if current.EvidenceLabel == "" {
		current = ClaimVerificationReport{
			EvidenceLabel: "local/static",
			Status:        "passed",
			Summary:       "All selected task claim checks passed.",
		}
	}
	if next.EvidenceLabel == "" {
		return current
	}
	current.Checks = append(current.Checks, next.Checks...)
	current.MissingEvidence = append(current.MissingEvidence, next.MissingEvidence...)
	if next.Status == "failed" {
		current.Status = "failed"
	} else if next.Status == "needs-evidence" && current.Status == "passed" {
		current.Status = "needs-evidence"
	}
	current.MissingEvidence = uniqueSortedStrings(current.MissingEvidence)
	switch current.Status {
	case "failed":
		current.Summary = fmt.Sprintf("One or more package task claim checks failed; missing evidence items=%d.", len(current.MissingEvidence))
	case "needs-evidence":
		current.Summary = fmt.Sprintf("One or more package task claim checks need evidence; missing evidence items=%d.", len(current.MissingEvidence))
	default:
		current.Summary = "All selected task claim checks passed with local/static evidence."
	}
	return current
}

func packageAcceptanceAuthorizationMatrix() []AuthorizationCheck {
	return []AuthorizationCheck{
		{Action: "review", Status: "authorized-output", Reason: "The report summarizes local/static package acceptance evidence for orchestrator review."},
		{Action: "merge", Status: "requires-separate-orchestrator-decision", Reason: "Even a clean package report does not merge by itself; the Codex App orchestrator must decide and execute closeout."},
		{Action: "push", Status: "requires-separate-orchestrator-decision", Reason: "Push is a closeout action after accepted merge, not part of report generation."},
		{Action: "cleanup", Status: "requires-separate-orchestrator-decision", Reason: "Cleanup requires accepted merge, rejection, or abandonment decision."},
		{Action: "direct-proof", Status: "not-provided-by-report", Reason: "The report is local/static unless separate direct runtime/device/provider evidence is attached."},
	}
}

func reviewPackAuthorizationMatrix() []AuthorizationCheck {
	return []AuthorizationCheck{
		{Action: "external-review", Status: "authorized-output", Reason: "The pack is portable local/static review material for an independent reviewer."},
		{Action: "implementation", Status: "not-authorized-by-pack", Reason: "A review pack does not authorize code changes."},
		{Action: "merge", Status: "not-authorized-by-pack", Reason: "A review pack or external reviewer output is input to an acceptance decision, not merge authorization."},
		{Action: "push", Status: "not-authorized-by-pack", Reason: "Push requires a separate accepted closeout path."},
		{Action: "cleanup", Status: "not-authorized-by-pack", Reason: "Cleanup requires a separate merge/reject/abandon decision."},
	}
}

func reviewPackLiveProofGate(report ReviewPack) LiveProofGate {
	combined := strings.Join(append(append([]string{report.PackageID}, report.ChangedPaths...), report.ResidualRisks...), "\n")
	required := textSuggestsLiveProofRequired(combined)
	gate := LiveProofGate{
		Status:   "not-collected-by-review-pack",
		Required: required,
		Boundary: "Package review packs collect local/static handoff material only. Direct live/runtime/device/provider proof must be collected separately when required.",
	}
	if required {
		gate.Status = "blocked-or-waiver-required"
		gate.WaiverRequired = true
		gate.MissingEvidence = []string{"No direct live proof is collected by this package review pack."}
	} else {
		gate.MissingEvidence = []string{"Reviewer must still verify whether this package actually requires direct proof."}
	}
	return gate
}

func externalReviewAuthorizationMatrix() []AuthorizationCheck {
	return []AuthorizationCheck{
		{Action: "review", Status: "advisory-output", Reason: "External model output is useful reviewer signal, not a final acceptance decision."},
		{Action: "implementation", Status: "not-authorized-by-review", Reason: "Fixes require a separate task or orchestrator decision."},
		{Action: "merge", Status: "not-authorized-by-review", Reason: "Merge requires Codex App orchestrator acceptance after reviewing findings."},
		{Action: "push", Status: "not-authorized-by-review", Reason: "Push is outside the external reviewer boundary."},
		{Action: "cleanup", Status: "not-authorized-by-review", Reason: "Cleanup requires separate closeout after merge/reject/abandon."},
	}
}

func mergeReadinessAuthorizationMatrix(report MergeReadinessPack) []AuthorizationCheck {
	status := "available-for-review"
	reason := "The pack collected local/static review evidence, but the acceptance decision remains separate."
	if report.Status == "failed" {
		status = "blocked"
		reason = "The pack found a local/static failure; return to the worker before any merge decision."
	}
	if report.Status == "blocked" {
		status = "blocked"
		reason = firstNonEmpty(report.BlockedReason, "The pack could not collect required local/static evidence.")
	}
	return []AuthorizationCheck{
		{
			Action: "review",
			Status: status,
			Reason: reason,
		},
		{
			Action: "merge",
			Status: "requires-separate-orchestrator-acceptance",
			Reason: "This pack is an input to review, not authorization to merge.",
		},
		{
			Action: "push",
			Status: "requires-separate-closeout-authorization",
			Reason: "Push is only a closeout step after an accepted merge decision and project policy check.",
		},
		{
			Action: "cleanup",
			Status: "requires-separate-closeout-authorization",
			Reason: "Branch/worktree cleanup must happen only after the merge/reject/abandon decision is recorded.",
		},
		{
			Action: "release",
			Status: "not-authorized-by-pack",
			Reason: "Release, tag, registry publish, deploy, or production mutation requires explicit release authorization.",
		},
	}
}

func consultationAuthorizationMatrix(report ConsultationRequestPack) []AuthorizationCheck {
	return []AuthorizationCheck{
		{
			Action: "ask-owner",
			Status: "authorized-output",
			Reason: "The consultation pack may be sent as a decision brief because it does not mutate git, ledger, worktrees, network, or external systems.",
		},
		{
			Action: "implementation",
			Status: "blocked-until-decision",
			Reason: "Implementation should wait for the required human input or owner decision named in the pack.",
		},
		{
			Action: "merge",
			Status: "not-authorized-by-consultation",
			Reason: "A consultation request is not an acceptance report and cannot authorize merge.",
		},
		{
			Action: "push",
			Status: "not-authorized-by-consultation",
			Reason: "Push is outside this local/static pack and requires a separate accepted closeout path.",
		},
		{
			Action: "cleanup",
			Status: "defer-to-branch-worktree-disposition",
			Reason: report.BranchWorktreeDisposition.Reason,
		},
		{
			Action: "release",
			Status: "not-authorized-by-consultation",
			Reason: "Release, deploy, tag, registry publish, or production mutation requires explicit release authorization.",
		},
	}
}

func mergeReadinessLiveProofGate(report MergeReadinessPack) LiveProofGate {
	combined := strings.Join(append(append([]string{
		report.Task.ID,
		report.Task.Title,
		report.ObservedStatus,
		report.BlockedReason,
		strings.Join(report.RecordedGates, " "),
		strings.Join(report.SuggestedGates, " "),
	}, report.ChangedPaths...), report.ResidualRisks...), "\n")
	required := textSuggestsLiveProofRequired(combined)
	evidence := proofEvidenceFromMap(report.Evidence)
	gate := LiveProofGate{
		Status:   "not-required-by-local-static-pack",
		Required: required,
		Boundary: "Live proof must be verified on the real affected boundary when the task changes runtime, production, device, payment, hardware, provider, or external-service behavior. This local/static pack only reports recorded evidence.",
	}
	if len(evidence) > 0 {
		gate.Status = "recorded-direct-evidence-needs-review"
		gate.Evidence = evidence
		return gate
	}
	if required {
		gate.Status = "blocked-or-waiver-required"
		gate.WaiverRequired = true
		gate.MissingEvidence = []string{
			"No direct live/runtime/device/provider proof is recorded in this local/static pack.",
			"Either collect direct proof on the real affected boundary or record an explicit item-specific waiver before landing.",
		}
		return gate
	}
	gate.MissingEvidence = []string{
		"No direct proof was collected by this pack; reviewer must confirm whether the task actually needs live proof.",
	}
	return gate
}

func consultationLiveProofGate(report ConsultationRequestPack) LiveProofGate {
	combined := strings.Join([]string{
		report.Task.ID,
		report.Task.Title,
		report.Blocker,
		report.BlockedReason,
		strings.Join(report.RecordedGates, " "),
		strings.Join(report.EvidenceLabels, " "),
		consultationInputsText(report.RequiredHumanInput),
	}, "\n")
	required := textSuggestsLiveProofRequired(combined)
	evidence := proofEvidenceFromMap(report.Evidence)
	gate := LiveProofGate{
		Status:   "blocked-outside-pack",
		Required: required,
		Boundary: "A consultation pack can name missing live proof, access, or human action, but the actual live proof or waiver remains outside this local/static report.",
	}
	if len(evidence) > 0 {
		gate.Status = "recorded-direct-evidence-needs-review"
		gate.Evidence = evidence
		return gate
	}
	if required {
		gate.WaiverRequired = true
		gate.MissingEvidence = []string{
			"Direct live/runtime/device/provider proof is not present in this consultation pack.",
			"Ask for the exact access, physical action, live target, or item-specific waiver named in the owner decision brief.",
		}
		return gate
	}
	gate.Status = "not-determined"
	gate.MissingEvidence = []string{
		"The pack did not infer a live-proof requirement from local metadata; reviewer must still check the task's real affected boundary.",
	}
	return gate
}

func mergeReadinessClaimVerification(report MergeReadinessPack) ClaimVerificationReport {
	verification := ClaimVerificationReport{
		EvidenceLabel: "local/static",
		Status:        "passed",
		Summary:       "Core merge-readiness claims have local/static evidence.",
	}
	addCheck := func(claim, status, required string, evidence []string, missing []string) {
		check := ClaimCheck{
			Claim:            claim,
			Status:           status,
			RequiredEvidence: required,
			Evidence:         uniqueSortedStrings(trimmedStrings(evidence)),
			MissingEvidence:  uniqueSortedStrings(trimmedStrings(missing)),
		}
		verification.Checks = append(verification.Checks, check)
		if len(check.MissingEvidence) > 0 {
			verification.MissingEvidence = append(verification.MissingEvidence, check.MissingEvidence...)
		}
		if status == "failed" {
			verification.Status = "failed"
		} else if status == "needs-evidence" && verification.Status == "passed" {
			verification.Status = "needs-evidence"
		}
	}
	commitEvidence := []string{}
	commitMissing := []string{}
	commitStatus := "needs-evidence"
	if report.CommitCountAfterBase != nil {
		commitEvidence = append(commitEvidence, fmt.Sprintf("commitCountAfterBase=%d", *report.CommitCountAfterBase))
		if *report.CommitCountAfterBase > 0 {
			commitStatus = "passed"
		} else {
			commitMissing = append(commitMissing, "No commits after baseCommit; worker completion claim is not reviewable.")
		}
	} else {
		commitMissing = append(commitMissing, "Commit count after baseCommit was not collected.")
	}
	addCheck("worker produced reviewable committed work", commitStatus, "commit count after baseCommit greater than zero", commitEvidence, commitMissing)

	pathStatus := "passed"
	pathMissing := []string{}
	pathEvidence := []string{"pathCheck=" + report.PathCheck.Status}
	if report.PathCheck.Status != "passed" {
		pathStatus = "failed"
		pathMissing = append(pathMissing, "Allowed/forbidden path check did not pass.")
	}
	addCheck("changed paths stayed inside task contract", pathStatus, "allowed/forbidden path check passed", pathEvidence, pathMissing)

	diffStatus := "passed"
	diffMissing := []string{}
	diffEvidence := []string{"diffCheck=" + report.DiffCheck.Status}
	if report.DiffCheck.Status != "passed" {
		diffStatus = "failed"
		diffMissing = append(diffMissing, "git diff --check did not pass.")
	}
	addCheck("diff is whitespace/conflict-marker clean", diffStatus, "git diff --check passed", diffEvidence, diffMissing)

	gateStatus := "passed"
	gateMissing := []string{}
	gateEvidence := []string{}
	if len(report.RecordedGates) == 0 {
		gateStatus = "needs-evidence"
		gateMissing = append(gateMissing, "No ledger gates were recorded for this task.")
	} else {
		gateEvidence = append(gateEvidence, "recordedGates="+strings.Join(report.RecordedGates, " | "))
	}
	addCheck("verification gates are recorded", gateStatus, "task ledger includes credible gate commands", gateEvidence, gateMissing)

	selfReviewStatus := "passed"
	selfReviewMissing := []string{}
	selfReviewEvidence := append([]string{}, report.Signals.SelfReview...)
	if len(selfReviewEvidence) == 0 {
		selfReviewStatus = "needs-evidence"
		selfReviewMissing = append(selfReviewMissing, "No self-review signal was found in local review/docs/artifact scan.")
	}
	addCheck("worker self-review exists", selfReviewStatus, "self-review signal in review docs, artifacts, or handoff material", selfReviewEvidence, selfReviewMissing)

	evidenceStatus := "passed"
	evidenceMissing := []string{}
	evidenceEvidence := append([]string{}, report.Signals.EvidenceLabel...)
	if len(evidenceEvidence) == 0 {
		evidenceStatus = "needs-evidence"
		evidenceMissing = append(evidenceMissing, "No evidence label signal was found.")
	}
	if report.LiveProofGate.Required && len(report.LiveProofGate.Evidence) == 0 {
		evidenceStatus = "needs-evidence"
		evidenceMissing = append(evidenceMissing, "Live proof gate requires direct proof or explicit waiver before direct/live claims.")
	}
	addCheck("evidence labels are present and bounded", evidenceStatus, "review material contains local/proxy/direct/blocked labels and live-proof gate is respected", evidenceEvidence, evidenceMissing)

	verification.MissingEvidence = uniqueSortedStrings(verification.MissingEvidence)
	switch verification.Status {
	case "failed":
		verification.Summary = fmt.Sprintf("Claim verifier failed: %d missing evidence item(s).", len(verification.MissingEvidence))
	case "needs-evidence":
		verification.Summary = fmt.Sprintf("Claim verifier needs evidence: %d missing evidence item(s).", len(verification.MissingEvidence))
	default:
		verification.Summary = "Claim verifier passed with local/static evidence for committed work, path boundaries, diff cleanliness, gates, self-review, and evidence labels."
	}
	return verification
}

func mergeReadinessAcceptanceReport(report MergeReadinessPack) AcceptanceReport {
	decision := "review-ready"
	next := "Review this pack, rerun appropriate gates, then record a separate accept/reject decision."
	why := []string{
		"Local/static merge-readiness evidence was collected from ledger and git worktree truth.",
	}
	if report.Status == "failed" {
		decision = "reject-for-fixup"
		next = "Return to the same worker for bounded fixups, then regenerate the pack."
		why = append(why, "The pack found a failed local/static precondition.")
	}
	if report.Status == "blocked" {
		decision = "blocked"
		next = "Resolve the blocked local/static precondition before review continues."
		why = append(why, firstNonEmpty(report.BlockedReason, "The pack could not collect required local/static evidence."))
	}
	if report.NeedsHuman && report.Status == "passed" {
		decision = "needs-review"
		why = append(why, "Some review signals are missing or advisory, so a human/orchestrator reviewer must decide.")
	}
	evidenceReviewed := []string{
		"ledger task metadata",
		"worker git status",
		"commit count after baseCommit",
		"diff name-status",
		"allowed/forbidden path check",
		"git diff --check",
		"review/self-review/docs/evidence-label signals",
	}
	if report.LiveProofGate.Status != "" {
		evidenceReviewed = append(evidenceReviewed, "live proof gate: "+report.LiveProofGate.Status)
	}
	if report.ClaimVerification.Status != "" {
		evidenceReviewed = append(evidenceReviewed, "claim verification: "+report.ClaimVerification.Status)
	}
	return AcceptanceReport{
		Decision:            decision,
		Why:                 uniqueSortedStrings(why),
		EvidenceReviewed:    uniqueSortedStrings(evidenceReviewed),
		GatesReviewed:       append([]string(nil), report.RecordedGates...),
		AuthorizationMatrix: append([]AuthorizationCheck(nil), report.AuthorizationMatrix...),
		LiveProofGate:       report.LiveProofGate,
		ClaimVerification:   report.ClaimVerification,
		ResidualRisks:       append([]string(nil), report.ResidualRisks...),
		NextAction:          next,
	}
}

func consultationOwnerDecisionBrief(report ConsultationRequestPack) OwnerDecisionBrief {
	choices := append([]ConsultationDecisionOption(nil), report.DecisionOptions...)
	proof := []string{}
	for _, attempt := range report.AttemptedPaths {
		piece := strings.TrimSpace(strings.Join([]string{attempt.Type, attempt.Status, attempt.Note, attempt.Evidence}, " | "))
		if piece != "" {
			proof = append(proof, piece)
		}
	}
	if len(report.RecordedGates) > 0 {
		proof = append(proof, "Recorded gates: "+strings.Join(report.RecordedGates, " | "))
	}
	if len(report.EvidenceLabels) > 0 {
		proof = append(proof, "Evidence labels: "+strings.Join(report.EvidenceLabels, ", "))
	}
	missing := append([]string(nil), report.LiveProofGate.MissingEvidence...)
	for _, input := range report.RequiredHumanInput {
		if input.Required {
			missing = append(missing, input.Kind+": "+input.Request)
		}
	}
	recommendation := report.NextSafeAction
	if recommendation == "" {
		recommendation = "Ask the owner for the exact missing decision or action before continuing."
	}
	return OwnerDecisionBrief{
		Title:           firstNonEmpty(report.Task.Title, report.Task.ID),
		WhyNeededNow:    firstNonEmpty(report.Blocker, report.BlockedReason, "A human decision or review is required before the orchestrator can safely continue."),
		WhatChanges:     fmt.Sprintf("Task %s is at %s; this brief summarizes what is blocked and what choices are safe.", report.Task.ID, emptyToUnknown(firstNonEmpty(report.ObservedStatus, report.Task.Status))),
		CompletedProof:  uniqueSortedStrings(proof),
		Tradeoffs:       consultationDecisionTradeoffs(choices),
		Recommendation:  recommendation,
		Choices:         choices,
		ResidualRisks:   append([]string(nil), report.ResidualRisks...),
		MissingEvidence: uniqueSortedStrings(missing),
	}
}

func consultationDecisionTradeoffs(options []ConsultationDecisionOption) []string {
	tradeoffs := []string{}
	for _, option := range options {
		if strings.TrimSpace(option.Tradeoff) != "" {
			tradeoffs = append(tradeoffs, option.Option+": "+option.Tradeoff)
		}
	}
	return uniqueSortedStrings(tradeoffs)
}

func consultationInputsText(inputs []ConsultationHumanInput) string {
	parts := []string{}
	for _, input := range inputs {
		parts = append(parts, input.Kind, input.Request, input.Reason)
	}
	return strings.Join(parts, "\n")
}

func proofEvidenceFromMap(evidence map[string][]string) []string {
	proof := []string{}
	for _, item := range evidence["direct"] {
		if strings.TrimSpace(item) != "" {
			proof = append(proof, item)
		}
	}
	return uniqueSortedStrings(proof)
}

func textSuggestsLiveProofRequired(text string) bool {
	return containsAnyFold(text, []string{
		"live", "runtime", "production", "prod", "pre", "device", "hardware",
		"payment", "pax", "printer", "sms", "provider", "webhook", "dns", "ssl",
		"external service", "real service", "real account", "real device",
		"真实", "生产", "设备", "硬件", "支付", "打印", "短信", "域名", "部署",
	})
}

func consultationTaskSummary(task Task) ConsultationTaskSummary {
	return ConsultationTaskSummary{
		ID:                task.ID,
		Title:             task.Title,
		Status:            task.Status,
		ThreadID:          task.ThreadID,
		PendingWorktreeID: task.PendingWorktreeID,
		Worktree:          task.Worktree,
		Branch:            task.Branch,
		BaseCommit:        task.BaseCommit,
	}
}

func consultationAttempts(task Task, runs []RoutineRun) []ConsultationAttempt {
	attempts := []ConsultationAttempt{}
	for _, event := range task.History {
		attempt := ConsultationAttempt{
			At:       strings.TrimSpace(event["at"]),
			Type:     strings.TrimSpace(event["type"]),
			Status:   firstNonEmpty(strings.TrimSpace(event["status"]), strings.TrimSpace(event["result"])),
			Note:     strings.TrimSpace(event["note"]),
			Evidence: strings.TrimSpace(event["evidence"]),
		}
		if attempt.Type != "" || attempt.Status != "" || attempt.Note != "" || attempt.Evidence != "" {
			attempts = append(attempts, attempt)
		}
	}
	if len(task.LastObservation) > 0 {
		attempt := ConsultationAttempt{
			At:     strings.TrimSpace(task.LastObservation["at"]),
			Type:   "last-observation",
			Status: firstNonEmpty(strings.TrimSpace(task.LastObservation["status"]), strings.TrimSpace(task.LastObservation["result"])),
			Note:   strings.TrimSpace(task.LastObservation["note"]),
		}
		if attempt.Status != "" || attempt.Note != "" {
			attempts = append(attempts, attempt)
		}
	}
	for _, run := range runs {
		if run.TaskID != task.ID {
			continue
		}
		attempts = append(attempts, ConsultationAttempt{
			At:           run.At,
			Type:         "routine:" + run.RoutineID,
			Status:       run.Status,
			Note:         firstNonEmpty(run.BlockedReason, run.NextSuggestedAction),
			Evidence:     strings.Join(run.ActionsTaken, " | "),
			EvidenceType: strings.Join(nonEmptyEvidenceLabels(run.Evidence), ","),
		})
	}
	return attempts
}

func consultationEvidenceLabels(task Task, runs []RoutineRun) []string {
	labels := []string{"local/static", "blocked"}
	for _, label := range evidenceLabelsFromTask(task) {
		labels = append(labels, label)
	}
	for _, run := range runs {
		if run.TaskID != task.ID {
			continue
		}
		labels = append(labels, nonEmptyEvidenceLabels(run.Evidence)...)
		if run.Status == "blocked" || run.BlockedReason != "" {
			labels = append(labels, "blocked")
		}
	}
	return uniqueSortedStrings(labels)
}

func evidenceLabelsFromTask(task Task) []string {
	labels := []string{}
	if len(task.Evidence) == 0 {
		return labels
	}
	for key, value := range task.Evidence {
		switch typed := value.(type) {
		case string:
			if key == "expected" && strings.TrimSpace(typed) != "" {
				labels = append(labels, strings.TrimSpace(typed))
			}
		}
	}
	return labels
}

func nonEmptyEvidenceLabels(evidence map[string][]string) []string {
	labels := []string{}
	for _, label := range []string{"direct", "proxy", "local", "blocked"} {
		if len(evidence[label]) > 0 {
			labels = append(labels, label)
		}
	}
	return labels
}

func consultationBlocker(task Task, observation Observation, runs []RoutineRun) string {
	for index := len(runs) - 1; index >= 0; index-- {
		run := runs[index]
		if run.TaskID == task.ID && strings.TrimSpace(run.BlockedReason) != "" {
			return strings.TrimSpace(run.BlockedReason)
		}
	}
	for index := len(task.History) - 1; index >= 0; index-- {
		event := task.History[index]
		status := firstNonEmpty(event["status"], event["result"])
		note := strings.TrimSpace(event["note"])
		if status == "blocked" && note != "" {
			return note
		}
		if containsAnyFold(note, []string{"blocked", "blocker", "needs human", "human action", "device", "physical", "product decision", "owner decision"}) {
			return note
		}
	}
	if strings.TrimSpace(task.LastObservation["note"]) != "" && (task.Status == "blocked" || observation.Status == "blocked") {
		return strings.TrimSpace(task.LastObservation["note"])
	}
	if observation.Status == "blocked" || observation.Status == "stale-needs-inspection" {
		return observation.Note
	}
	if task.Status == "blocked" {
		return "Task status is blocked, but no detailed blocked reason is recorded in the ledger."
	}
	return ""
}

func consultationHumanInputs(task Task, observation Observation, runs []RoutineRun, blocker string) []ConsultationHumanInput {
	inputs := []ConsultationHumanInput{}
	combined := strings.Join([]string{
		task.ID,
		task.Title,
		task.Status,
		blocker,
		observation.Note,
		consultationHistoryText(task, runs),
	}, "\n")
	switch {
	case containsAnyFold(combined, []string{"device", "hardware", "physical", "pax", "printer", "card reader", "phone", "simulator", "emulator", "manual action", "human action", "人", "设备", "硬件", "刷卡", "打印机"}):
		inputs = append(inputs, ConsultationHumanInput{
			Kind:     "human-physical-action",
			Request:  "Perform or confirm the required human/device action, then report the observable result back to the orchestrator.",
			Reason:   firstNonEmpty(blocker, "Ledger/history mentions a human, physical, or device-dependent action."),
			Required: true,
		})
	case containsAnyFold(combined, []string{"product decision", "owner decision", "decision", "approve", "approval", "choose", "tradeoff", "scope", "用户决定", "产品决策", "确认"}):
		inputs = append(inputs, ConsultationHumanInput{
			Kind:     "product-decision",
			Request:  "Choose the product or scope direction before the worker continues.",
			Reason:   firstNonEmpty(blocker, "Ledger/history indicates that the next implementation path depends on a decision."),
			Required: true,
		})
	}
	if observation.Signal == "pending-setup-stale" || observation.Signal == "missing-worktree-stale" {
		inputs = append(inputs, ConsultationHumanInput{
			Kind:     "setup-decision",
			Request:  "Decide whether to re-dispatch this task, abandon it, or wait for setup evidence.",
			Reason:   observation.Note,
			Required: true,
		})
	}
	if blocker != "" && len(inputs) == 0 {
		inputs = append(inputs, ConsultationHumanInput{
			Kind:     "blocker-clarification",
			Request:  "Answer the blocker or provide the missing input before further implementation.",
			Reason:   blocker,
			Required: true,
		})
	}
	for _, run := range runs {
		if run.TaskID == task.ID && run.NeedsHuman {
			inputs = append(inputs, ConsultationHumanInput{
				Kind:     "routine-review",
				Request:  "Review the routine result and provide the missing input it requested.",
				Reason:   firstNonEmpty(run.BlockedReason, run.NextSuggestedAction),
				Required: true,
			})
		}
	}
	if len(inputs) == 0 {
		inputs = append(inputs, ConsultationHumanInput{
			Kind:     "review",
			Request:  "Review this local/static pack before deciding whether the task should continue, wait, or be cleaned up.",
			Reason:   "No specific human action was inferable from local metadata.",
			Required: true,
		})
	}
	return inputs
}

func consultationHistoryText(task Task, runs []RoutineRun) string {
	parts := []string{}
	for _, event := range task.History {
		parts = append(parts, event["type"], event["status"], event["result"], event["note"])
	}
	for _, run := range runs {
		if run.TaskID == task.ID {
			parts = append(parts, run.RoutineID, run.Status, run.BlockedReason, run.NextSuggestedAction, strings.Join(run.ActionsTaken, " "))
		}
	}
	return strings.Join(parts, "\n")
}

func consultationNeedsHuman(task Task, runs []RoutineRun) bool {
	if task.Status == "blocked" {
		return true
	}
	for _, run := range runs {
		if run.TaskID == task.ID && (run.NeedsHuman || run.Status == "blocked") {
			return true
		}
	}
	return false
}

func consultationBranchDisposition(task Task, observation Observation) ConsultationBranchDisposition {
	disposition := ConsultationBranchDisposition{
		Recommendation: "keep",
		Reason:         "Keep the task branch/worktree until the consultation decision is resolved.",
		Branch:         task.Branch,
		Worktree:       task.Worktree,
	}
	if task.Worktree == "" && task.Branch == "" {
		disposition.Recommendation = "not-applicable"
		disposition.Reason = "No branch or worktree is recorded in the ledger."
		return disposition
	}
	if observation.Status == "cleanup-needed" {
		disposition.Recommendation = "clean-after-review"
		disposition.Reason = "The task is terminal but the worktree still exists; cleanup should happen only after explicit review."
		return disposition
	}
	if observation.Status == "completed-unreviewed" {
		disposition.Recommendation = "keep-until-review"
		disposition.Reason = "The task appears reviewable; preserve branch/worktree until review and merge/cleanup decisions are separate."
		return disposition
	}
	if observation.Status == "blocked" || observation.Status == "stale-needs-inspection" {
		disposition.Recommendation = "keep"
		disposition.Reason = "The task is blocked or stale; preserving the branch/worktree avoids losing local evidence before the human decision."
		return disposition
	}
	return disposition
}

func defaultConsultationDecisionOptions(disposition ConsultationBranchDisposition) []ConsultationDecisionOption {
	options := []ConsultationDecisionOption{
		{
			Option:   "Answer the blocker and continue in the same task branch/worktree.",
			Tradeoff: "Preserves context and local evidence, but waits for the missing decision or human action before more implementation.",
		},
		{
			Option:   "Pause the task and keep the branch/worktree unchanged.",
			Tradeoff: "Avoids unsafe progress while the decision is pending, but consumes review/orchestration attention.",
		},
		{
			Option:   "Abandon or clean the branch/worktree only after explicit review.",
			Tradeoff: "Frees local state, but may discard evidence or worker context if done before the blocker is resolved.",
		},
	}
	if disposition.Recommendation == "clean-after-review" {
		options = append([]ConsultationDecisionOption{{
			Option:   "Clean the terminal task branch/worktree after confirming no follow-up is needed.",
			Tradeoff: "Reduces local clutter, but should remain separate from any merge/push decision.",
		}}, options...)
	}
	return options
}

func consultationNextSafeAction(task Task, observation Observation, inputs []ConsultationHumanInput) string {
	if len(inputs) > 0 {
		return fmt.Sprintf("Send the consultation request for %s and wait for %s before continuing; do not dispatch, merge, push, or cleanup in this command.", task.ID, inputs[0].Kind)
	}
	if observation.Status == "cleanup-needed" {
		return "Confirm cleanup is safe in a separate review step; this command did not clean the branch or worktree."
	}
	return "Review this local/static consultation pack, then choose whether to continue, pause, or clean the task in a separate step."
}

func uniqueConsultationAttempts(attempts []ConsultationAttempt) []ConsultationAttempt {
	seen := map[string]bool{}
	out := []ConsultationAttempt{}
	for _, attempt := range attempts {
		key := strings.Join([]string{attempt.At, attempt.Type, attempt.Status, attempt.Note, attempt.Evidence, attempt.EvidenceType}, "\x00")
		if key == "\x00\x00\x00\x00\x00" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, attempt)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At == out[j].At {
			return out[i].Type < out[j].Type
		}
		return out[i].At < out[j].At
	})
	return out
}

func uniqueConsultationHumanInputs(inputs []ConsultationHumanInput) []ConsultationHumanInput {
	seen := map[string]bool{}
	out := []ConsultationHumanInput{}
	for _, input := range inputs {
		key := strings.Join([]string{input.Kind, input.Request, input.Reason, strconv.FormatBool(input.Required)}, "\x00")
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, input)
	}
	return out
}

func uniqueConsultationDecisionOptions(options []ConsultationDecisionOption) []ConsultationDecisionOption {
	seen := map[string]bool{}
	out := []ConsultationDecisionOption{}
	for _, option := range options {
		key := option.Option + "\x00" + option.Tradeoff
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, option)
	}
	return out
}

func mergeReadinessTaskSummary(task Task) MergeReadinessTaskSummary {
	return MergeReadinessTaskSummary{
		ID:                task.ID,
		Title:             task.Title,
		Status:            task.Status,
		ThreadID:          task.ThreadID,
		PendingWorktreeID: task.PendingWorktreeID,
		Worktree:          task.Worktree,
		Branch:            task.Branch,
		BaseCommit:        task.BaseCommit,
	}
}

func parseNameStatusEntries(nameStatus string) []NameStatusEntry {
	entries := []NameStatusEntry{}
	for _, line := range strings.Split(nameStatus, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "(") {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		entry := NameStatusEntry{Status: fields[0]}
		for _, path := range fields[1:] {
			path = normalizeRepoPath(path)
			if path != "" {
				entry.Paths = append(entry.Paths, path)
			}
		}
		if len(entry.Paths) > 0 {
			entries = append(entries, entry)
		}
	}
	return entries
}

func evaluateMergeReadinessPathCheck(task Task, changedPaths []string) MergeReadinessPathCheck {
	allowed := cleanPathPatterns(task.WriteSet["allowed"])
	forbidden := cleanPathPatterns(task.WriteSet["forbidden"])
	check := MergeReadinessPathCheck{
		Status:            "passed",
		AllowedPatterns:   allowed,
		ForbiddenPatterns: forbidden,
	}
	if len(allowed) == 0 && len(forbidden) == 0 {
		check.Status = "warning"
		check.Summary = "Path check warning: ledger writeSet has no allowed/forbidden paths; path-boundary check is advisory-only."
		return check
	}
	if len(allowed) > 0 {
		check.OutsideAllowed = pathsOutsidePatterns(changedPaths, allowed)
		check.AllowedMatches = pathsMatchingPatternRules(changedPaths, allowed)
	}
	if len(forbidden) > 0 {
		check.ForbiddenHits = pathsMatchingPatterns(changedPaths, forbidden)
		check.ForbiddenMatches = pathsMatchingPatternRules(changedPaths, forbidden)
	}
	if len(check.OutsideAllowed) > 0 || len(check.ForbiddenHits) > 0 {
		check.Status = "failed"
		parts := []string{}
		if len(check.OutsideAllowed) > 0 {
			parts = append(parts, "outside allowed="+formatStringList(check.OutsideAllowed))
		}
		if len(check.ForbiddenHits) > 0 {
			parts = append(parts, "forbidden hits="+formatStringList(check.ForbiddenHits))
		}
		check.Summary = "Path check failed: " + strings.Join(parts, "; ") + "."
		return check
	}
	matchSummary := ""
	if len(check.AllowedMatches) > 0 {
		matchSummary += " allowed matches=" + formatStringList(check.AllowedMatches) + "."
	}
	if len(check.ForbiddenMatches) > 0 {
		matchSummary += " forbidden matches=" + formatStringList(check.ForbiddenMatches) + "."
	}
	check.Summary = fmt.Sprintf("Path check passed: changed paths fit allowed=%s forbidden=%s.%s", formatStringList(allowed), formatStringList(forbidden), matchSummary)
	return check
}

func detectMergeReadinessSignals(task Task, changedPaths []string) MergeReadinessSignals {
	signals := MergeReadinessSignals{}
	for _, path := range changedPaths {
		normalized := normalizeRepoPath(path)
		lower := strings.ToLower(normalized)
		switch {
		case normalized == "README.md" || normalized == "README.zh-CN.md" || strings.HasPrefix(normalized, "docs/"):
			signals.DocsDrift = append(signals.DocsDrift, normalized)
		}
		if strings.HasPrefix(normalized, "docs/reviews/") {
			signals.ReviewDocs = append(signals.ReviewDocs, normalized)
		}
		if strings.Contains(lower, "artifact") || strings.Contains(lower, "report") || strings.Contains(lower, "evidence") || strings.HasPrefix(lower, "examples/routine-reports/") || strings.HasPrefix(lower, ".codex-orchestrator/") {
			signals.Artifacts = append(signals.Artifacts, normalized)
		}
		if containsAnyFold(normalized, []string{"self-review", "self_review", "selfreview", "handoff", "review"}) {
			signals.SelfReview = append(signals.SelfReview, normalized)
		}
		if containsAnyFold(normalized, []string{"evidence", "proof", "report", "review", "blocked", "local", "proxy", "direct"}) {
			signals.EvidenceLabel = append(signals.EvidenceLabel, normalized)
		}
	}
	if len(task.Evidence) > 0 {
		signals.EvidenceLabel = append(signals.EvidenceLabel, "ledger evidence metadata present")
	}
	signals.ReviewDocs = uniqueSortedStrings(signals.ReviewDocs)
	signals.Artifacts = uniqueSortedStrings(signals.Artifacts)
	signals.SelfReview = uniqueSortedStrings(signals.SelfReview)
	signals.EvidenceLabel = uniqueSortedStrings(signals.EvidenceLabel)
	signals.DocsDrift = uniqueSortedStrings(signals.DocsDrift)
	if len(signals.ReviewDocs) == 0 {
		signals.Missing = append(signals.Missing, "No committed review document under docs/reviews/ was detected.")
	}
	if len(signals.Artifacts) == 0 {
		signals.Missing = append(signals.Missing, "No committed artifact/report/evidence path was detected.")
	}
	if len(signals.SelfReview) == 0 {
		signals.Missing = append(signals.Missing, "Worker self-review or handoff evidence is not locally detectable from committed filenames.")
	}
	if len(signals.EvidenceLabel) == 0 {
		signals.Missing = append(signals.Missing, "Evidence-label boundary review is not locally detectable from committed filenames or ledger evidence metadata.")
	}
	if len(signals.DocsDrift) == 0 && pathsLikelyNeedDocs(changedPaths) {
		signals.Missing = append(signals.Missing, "Code or user-facing files changed without a committed README/docs/review docs-drift signal.")
	}
	signals.Missing = uniqueSortedStrings(signals.Missing)
	return signals
}

func pathsLikelyNeedDocs(paths []string) bool {
	for _, path := range paths {
		normalized := normalizeRepoPath(path)
		if strings.HasPrefix(normalized, "cmd/") || strings.HasPrefix(normalized, "internal/") || strings.HasPrefix(normalized, "routines/") || normalized == "SKILL.md" {
			return true
		}
	}
	return false
}

func suggestedMergeReadinessGates(task Task, changedPaths []string, base string) []string {
	gates := append([]string(nil), task.Gates...)
	if base != "" && !allZeros(base) {
		gates = append(gates, "git diff --check "+base+"..HEAD")
	}
	if pathsLikelyNeedDocs(changedPaths) || len(filterDocsPaths(changedPaths)) > 0 {
		gates = append(gates, "codex-orchestrator run-routine docs-drift-checker --repo .")
		gates = append(gates, "codex-orchestrator run-routine evidence-label-auditor --repo .")
	}
	return uniqueSortedStrings(gates)
}

func filterDocsPaths(paths []string) []string {
	docs := []string{}
	for _, path := range paths {
		normalized := normalizeRepoPath(path)
		if normalized == "README.md" || normalized == "README.zh-CN.md" || strings.HasPrefix(normalized, "docs/") {
			docs = append(docs, normalized)
		}
	}
	return uniqueSortedStrings(docs)
}

func cleanPathPatterns(patterns []string) []string {
	cleaned := []string{}
	for _, pattern := range patterns {
		pattern = normalizeRepoPath(pattern)
		if pattern != "" {
			cleaned = append(cleaned, pattern)
		}
	}
	return uniqueSortedStrings(cleaned)
}

func pathsOutsidePatterns(paths []string, patterns []string) []string {
	outside := []string{}
	for _, path := range paths {
		if !pathMatchesAnyPattern(path, patterns) {
			outside = append(outside, path)
		}
	}
	return uniqueSortedStrings(outside)
}

func pathsMatchingPatterns(paths []string, patterns []string) []string {
	matches := []string{}
	for _, path := range paths {
		if pathMatchesAnyPattern(path, patterns) {
			matches = append(matches, path)
		}
	}
	return uniqueSortedStrings(matches)
}

func pathsMatchingPatternRules(paths []string, patterns []string) []string {
	matches := []string{}
	for _, path := range paths {
		if pattern, ok := firstMatchingPattern(path, patterns); ok {
			matches = append(matches, normalizeRepoPath(path)+" <= "+pattern)
		}
	}
	return uniqueSortedStrings(matches)
}

func pathMatchesAnyPattern(path string, patterns []string) bool {
	_, ok := firstMatchingPattern(path, patterns)
	return ok
}

func firstMatchingPattern(path string, patterns []string) (string, bool) {
	for _, pattern := range patterns {
		if repoPathMatchesPattern(path, pattern) {
			return pattern, true
		}
	}
	return "", false
}

func repoPathMatchesPattern(path string, pattern string) bool {
	path = normalizeRepoPath(path)
	pattern = normalizeRepoPath(pattern)
	if path == "" || pattern == "" {
		return false
	}
	if pattern == "." || pattern == "**" || pattern == "*" {
		return true
	}
	if strings.HasSuffix(pattern, "/**") {
		prefix := strings.TrimSuffix(pattern, "/**")
		if !strings.ContainsAny(prefix, "*?[") {
			return path == prefix || strings.HasPrefix(path, prefix+"/")
		}
	}
	if strings.HasSuffix(pattern, "/") {
		prefix := strings.TrimSuffix(pattern, "/")
		if !strings.ContainsAny(prefix, "*?[") {
			return path == prefix || strings.HasPrefix(path, prefix+"/")
		}
	}
	if strings.ContainsAny(pattern, "*?[") {
		if repoPathSegmentsMatch(strings.Split(pattern, "/"), strings.Split(path, "/")) {
			return true
		}
	}
	return path == pattern || strings.HasPrefix(path, pattern+"/")
}

func repoPathSegmentsMatch(patternSegments []string, pathSegments []string) bool {
	if len(patternSegments) == 0 {
		return len(pathSegments) == 0
	}
	if patternSegments[0] == "**" {
		if repoPathSegmentsMatch(patternSegments[1:], pathSegments) {
			return true
		}
		return len(pathSegments) > 0 && repoPathSegmentsMatch(patternSegments, pathSegments[1:])
	}
	if len(pathSegments) == 0 {
		return false
	}
	matched, err := filepath.Match(patternSegments[0], pathSegments[0])
	if err != nil || !matched {
		return false
	}
	return repoPathSegmentsMatch(patternSegments[1:], pathSegments[1:])
}

func normalizeRepoPath(path string) string {
	path = strings.TrimSpace(path)
	path = strings.TrimPrefix(path, "./")
	path = filepath.ToSlash(path)
	return strings.Trim(path, "/")
}

func anyPathHasPrefix(paths []string, prefix string) bool {
	prefix = normalizeRepoPath(prefix)
	for _, path := range paths {
		path = normalizeRepoPath(path)
		if path == prefix || strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

func anyPathLooksLikeArtifact(paths []string) bool {
	for _, path := range paths {
		normalized := strings.ToLower(normalizeRepoPath(path))
		if strings.Contains(normalized, "artifact") ||
			strings.Contains(normalized, "report") ||
			strings.Contains(normalized, "evidence") ||
			strings.HasPrefix(normalized, "examples/routine-reports/") ||
			strings.HasPrefix(normalized, ".codex-orchestrator/") {
			return true
		}
	}
	return false
}

func anyPathContainsFold(paths []string, terms []string) bool {
	for _, path := range paths {
		if containsAnyFold(path, terms) {
			return true
		}
	}
	return false
}
