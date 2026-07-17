package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCampaignCommandsGuardRunModePauseUntilCampaignTerminal(t *testing.T) {
	root := t.TempDir()
	ledgerPath := filepath.Join(root, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--project-root", root, "--ledger", ledgerPath}); err != nil {
		t.Fatalf("init ledger: %v", err)
	}
	if err := cmdCampaignSet([]string{
		"--ledger", ledgerPath,
		"--id", "G2",
		"--outcome", "finish all G2 packages",
		"--exit-criterion", "all named packages are terminal",
	}); err == nil || !strings.Contains(err.Error(), "authority") {
		t.Fatalf("expected missing authority failure, got %v", err)
	}
	if err := cmdCampaignSet([]string{
		"--ledger", ledgerPath,
		"--id", "G2",
		"--outcome", "finish all G2 packages",
		"--authority", "select the next named G2 package",
		"--exit-criterion", "all named packages are terminal",
		"--remaining-package", "F4",
	}); err != nil {
		t.Fatalf("set active campaign: %v", err)
	}
	if err := cmdRunModeSet([]string{"--ledger", ledgerPath, "--dispatch-mode", "paused"}); err == nil {
		t.Fatal("active campaign must reject run-mode paused")
	}
	if err := cmdCampaignSet([]string{
		"--ledger", ledgerPath,
		"--status", "completed",
		"--clear-remaining",
		"--note", "all exit criteria verified",
	}); err != nil {
		t.Fatalf("complete campaign: %v", err)
	}
	if err := cmdRunModeSet([]string{"--ledger", ledgerPath, "--dispatch-mode", "paused"}); err != nil {
		t.Fatalf("completed campaign should allow run-mode paused: %v", err)
	}
	if err := cmdCampaignSet([]string{"--ledger", ledgerPath, "--status", "active", "--remaining-package", "NEXT"}); err == nil || !strings.Contains(err.Error(), "run-mode=paused") {
		t.Fatalf("expected active campaign / paused run-mode conflict, got %v", err)
	}
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		t.Fatalf("load ledger: %v", err)
	}
	if ledger.DispatchMode != "paused" || ledger.Campaign == nil || ledger.Campaign.Status != "completed" {
		t.Fatalf("unexpected terminal campaign state: %#v", ledger)
	}
}

func TestCampaignPauseDecisionFailsClosedWhileCampaignActive(t *testing.T) {
	campaign := &CampaignState{
		ID:                "FEATURE-62-G2",
		Outcome:           "close all G2 packages",
		Authority:         "select the next named G2 package",
		Status:            "active",
		ExitCriteria:      []string{"all named packages are terminal"},
		RemainingPackages: []string{"F4", "62-2B", "62-2C"},
		CurrentPackageID:  "F4",
	}
	decision := campaignPauseDecision(campaign)
	if decision.Allowed {
		t.Fatalf("active campaign must deny pause: %#v", decision)
	}
	if !strings.Contains(decision.Reason, "one package closing is not the campaign exit condition") {
		t.Fatalf("expected package-vs-campaign reason, got %#v", decision)
	}
}

func TestCampaignPauseDecisionAllowsOnlyExplicitTerminalDecision(t *testing.T) {
	tests := []struct {
		name     string
		campaign CampaignState
	}{
		{
			name:     "completed",
			campaign: CampaignState{ID: "C", Outcome: "done", Authority: "close C", Status: "completed", ExitCriteria: []string{"done"}, Note: "all exit criteria verified"},
		},
		{
			name:     "blocked",
			campaign: CampaignState{ID: "C", Outcome: "done", Authority: "close C", Status: "blocked", ExitCriteria: []string{"done"}, BlockedReason: "owner decision required"},
		},
		{
			name:     "user-paused",
			campaign: CampaignState{ID: "C", Outcome: "done", Authority: "close C", Status: "user-paused", ExitCriteria: []string{"done"}, Note: "user asked to stop"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decision := campaignPauseDecision(&tt.campaign)
			if !decision.Allowed {
				t.Fatalf("expected pause allowed: %#v", decision)
			}
		})
	}
	for _, campaign := range []CampaignState{
		{ID: "C", Authority: "close C", Status: "blocked", ExitCriteria: []string{"done"}, BlockedReason: "owner decision"},
		{ID: "C", Outcome: "done", Status: "user-paused", ExitCriteria: []string{"done"}, Note: "user asked to pause"},
	} {
		decision := campaignPauseDecision(&campaign)
		if decision.Allowed || !strings.Contains(decision.Reason, "inconsistent") {
			t.Fatalf("expected incomplete blocked/user-paused contract rejection: %#v", decision)
		}
	}
}

func TestCampaignPauseDecisionRejectsInconsistentCompletion(t *testing.T) {
	decision := campaignPauseDecision(&CampaignState{
		ID:                "C",
		Outcome:           "done",
		Authority:         "close C",
		Status:            "completed",
		ExitCriteria:      []string{"done"},
		RemainingPackages: []string{"NEXT"},
		Note:              "premature",
	})
	if decision.Allowed || !strings.Contains(decision.Reason, "remaining package") {
		t.Fatalf("expected inconsistent completion rejection: %#v", decision)
	}
}

func TestCampaignPauseDecisionRejectsCompletionWithoutExitCriteria(t *testing.T) {
	decision := campaignPauseDecision(&CampaignState{
		ID:        "C",
		Outcome:   "done",
		Authority: "close C",
		Status:    "completed",
		Note:      "premature",
	})
	if decision.Allowed || !strings.Contains(decision.Reason, "exit criterion") {
		t.Fatalf("expected missing exit criteria rejection: %#v", decision)
	}
}

func TestCampaignPauseDecisionRejectsIncompletePersistedTerminalContracts(t *testing.T) {
	valid := CampaignState{
		ID:           "C",
		Outcome:      "done",
		Authority:    "close C",
		Status:       "completed",
		ExitCriteria: []string{"done"},
		Note:         "all exit criteria verified",
	}
	tests := []struct {
		name   string
		mutate func(*CampaignState)
	}{
		{name: "missing id", mutate: func(c *CampaignState) { c.ID = "" }},
		{name: "missing outcome", mutate: func(c *CampaignState) { c.Outcome = "" }},
		{name: "missing authority", mutate: func(c *CampaignState) { c.Authority = "" }},
		{name: "missing exit criteria", mutate: func(c *CampaignState) { c.ExitCriteria = nil }},
		{name: "blank exit criteria", mutate: func(c *CampaignState) { c.ExitCriteria = []string{"  "} }},
		{name: "missing closure note", mutate: func(c *CampaignState) { c.Note = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			campaign := valid
			campaign.ExitCriteria = append([]string(nil), valid.ExitCriteria...)
			tt.mutate(&campaign)
			decision := campaignPauseDecision(&campaign)
			if decision.Allowed || !strings.Contains(decision.Reason, "inconsistent") {
				t.Fatalf("expected incomplete persisted campaign rejection: %#v", decision)
			}
		})
	}
}

func TestRunModePauseRejectsIncompletePersistedCampaign(t *testing.T) {
	root := t.TempDir()
	ledgerPath := filepath.Join(root, ".codex-orchestrator", "ledger.json")
	if err := cmdInit([]string{"--project-root", root, "--ledger", ledgerPath}); err != nil {
		t.Fatalf("init ledger: %v", err)
	}
	ledger, err := loadLedger(ledgerPath)
	if err != nil {
		t.Fatalf("load ledger: %v", err)
	}
	ledger.Campaign = &CampaignState{
		Authority:    "close C",
		Status:       "completed",
		ExitCriteria: []string{"done"},
	}
	if err := saveLedger(ledgerPath, &ledger); err != nil {
		t.Fatalf("save malformed campaign: %v", err)
	}
	if err := cmdRunModeSet([]string{"--ledger", ledgerPath, "--dispatch-mode", "paused"}); err == nil || !strings.Contains(err.Error(), "inconsistent") {
		t.Fatalf("expected malformed persisted campaign pause rejection, got %v", err)
	}
	if err := cmdCampaignStatus([]string{"--ledger", ledgerPath, "--json"}, true); err == nil || !strings.Contains(err.Error(), "pause denied") {
		t.Fatalf("expected pause-check rejection for malformed persisted campaign, got %v", err)
	}
}

func TestPreflightFlagsPausedActiveCampaign(t *testing.T) {
	summary := ObserveSummary{
		DispatchMode: "paused",
		Campaign: &CampaignState{
			ID:                "C",
			Outcome:           "finish all",
			Authority:         "select next package",
			Status:            "active",
			ExitCriteria:      []string{"all packages terminal"},
			RemainingPackages: []string{"NEXT"},
		},
	}
	check := preflightCampaignContinuityCheck(summary)
	if check.Status != "blocked" || !strings.Contains(check.Detail, "package completion did not satisfy") {
		t.Fatalf("expected blocked campaign continuity check: %#v", check)
	}
}

func TestPreflightBlocksIncompletePersistedCampaign(t *testing.T) {
	check := preflightCampaignContinuityCheck(ObserveSummary{
		Campaign: &CampaignState{Status: "completed"},
	})
	if check.Status != "blocked" || !strings.Contains(check.Detail, "inconsistent") {
		t.Fatalf("expected malformed campaign preflight blocker: %#v", check)
	}
}

func TestPolicyAuditorFlagsCampaignPackageCloseHeartbeatPause(t *testing.T) {
	text := "Campaign status=active and the umbrella work is unfinished. The first package is cleaned and overallStatus=dispatch-possible. I set heartbeat status=PAUSED because no same-package worker remains."
	findings := auditOrchestrationPolicyText("transcript.md", text)
	if len(findings) != 1 || findings[0].RuleID != policyRuleContinuationGuard {
		t.Fatalf("expected OPA003 campaign stop finding, got %#v", findings)
	}
}
