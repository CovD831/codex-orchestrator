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
	}); err == nil || !strings.Contains(err.Error(), "--authority") {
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
	if err := cmdCampaignSet([]string{"--ledger", ledgerPath, "--status", "active"}); err == nil || !strings.Contains(err.Error(), "run-mode=paused") {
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
	if decision.Allowed || !strings.Contains(decision.Reason, "remaining packages") {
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
	if decision.Allowed || !strings.Contains(decision.Reason, "exit criteria") {
		t.Fatalf("expected missing exit criteria rejection: %#v", decision)
	}
}

func TestPreflightFlagsPausedActiveCampaign(t *testing.T) {
	summary := ObserveSummary{
		DispatchMode: "paused",
		Campaign: &CampaignState{
			ID:           "C",
			Outcome:      "finish all",
			Authority:    "select next package",
			Status:       "active",
			ExitCriteria: []string{"all packages terminal"},
		},
	}
	check := preflightCampaignContinuityCheck(summary)
	if check.Status != "blocked" || !strings.Contains(check.Detail, "package completion did not satisfy") {
		t.Fatalf("expected blocked campaign continuity check: %#v", check)
	}
}

func TestPolicyAuditorFlagsCampaignPackageCloseHeartbeatPause(t *testing.T) {
	text := "Campaign status=active and the umbrella work is unfinished. The first package is cleaned and overallStatus=dispatch-possible. I set heartbeat status=PAUSED because no same-package worker remains."
	findings := auditOrchestrationPolicyText("transcript.md", text)
	if len(findings) != 1 || findings[0].RuleID != policyRuleContinuationGuard {
		t.Fatalf("expected OPA003 campaign stop finding, got %#v", findings)
	}
}
