package main

import (
	"errors"
	"flag"
	"fmt"
	"strings"
)

func cmdCampaign(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: codex-orchestrator campaign set|status|pause-check")
	}
	switch args[0] {
	case "set":
		return cmdCampaignSet(args[1:])
	case "status":
		return cmdCampaignStatus(args[1:], false)
	case "pause-check":
		return cmdCampaignStatus(args[1:], true)
	case "help", "-h", "--help":
		fmt.Println("usage: codex-orchestrator campaign set|status|pause-check")
		return nil
	default:
		return fmt.Errorf("unknown campaign subcommand: %s", args[0])
	}
}

func cmdCampaignSet(args []string) error {
	fs := flag.NewFlagSet("campaign set", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	eventsPath := fs.String("events", "", "events path")
	id := fs.String("id", "", "campaign id")
	outcome := fs.String("outcome", "", "umbrella user/operator outcome")
	authority := fs.String("authority", "", "durable cross-package dispatch/switch authority")
	status := fs.String("status", "", "campaign status: active, blocked, completed, or user-paused")
	currentPackage := fs.String("current-package", "", "current package id")
	blockedReason := fs.String("blocked-reason", "", "exact blocker when status=blocked")
	note := fs.String("note", "", "decision or evidence note")
	clearRemaining := fs.Bool("clear-remaining", false, "clear the remaining package list")
	jsonOut := fs.Bool("json", false, "print JSON")
	var exitCriteria stringList
	var remainingPackages stringList
	fs.Var(&exitCriteria, "exit-criterion", "campaign exit criterion, repeatable")
	fs.Var(&remainingPackages, "remaining-package", "remaining package id, repeatable")
	if err := fs.Parse(args); err != nil {
		return err
	}

	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	ledger, err := loadLedger(resolvedLedger)
	if err != nil {
		return err
	}
	campaign := CampaignState{}
	if ledger.Campaign != nil {
		campaign = *ledger.Campaign
		campaign.ExitCriteria = append([]string(nil), ledger.Campaign.ExitCriteria...)
		campaign.RemainingPackages = append([]string(nil), ledger.Campaign.RemainingPackages...)
	}
	if strings.TrimSpace(*id) != "" {
		campaign.ID = strings.TrimSpace(*id)
	}
	if strings.TrimSpace(*outcome) != "" {
		campaign.Outcome = strings.TrimSpace(*outcome)
	}
	if strings.TrimSpace(*authority) != "" {
		campaign.Authority = strings.TrimSpace(*authority)
	}
	if strings.TrimSpace(*status) != "" {
		campaign.Status = strings.TrimSpace(*status)
	}
	if flagProvided(fs, "current-package") {
		campaign.CurrentPackageID = strings.TrimSpace(*currentPackage)
	}
	if flagProvided(fs, "blocked-reason") {
		campaign.BlockedReason = strings.TrimSpace(*blockedReason)
	}
	if flagProvided(fs, "note") {
		campaign.Note = strings.TrimSpace(*note)
	}
	if len(exitCriteria) > 0 {
		campaign.ExitCriteria = uniqueStringsPreserveOrder(exitCriteria)
	}
	if *clearRemaining {
		campaign.RemainingPackages = nil
	}
	if len(remainingPackages) > 0 {
		campaign.RemainingPackages = uniqueStringsPreserveOrder(remainingPackages)
	}
	if campaign.Status == "" {
		campaign.Status = "active"
	}
	if campaign.ID == "" || campaign.Outcome == "" || campaign.Authority == "" || len(campaign.ExitCriteria) == 0 {
		return errors.New("campaign set requires durable --id, --outcome, --authority, and at least one --exit-criterion")
	}
	if !containsString([]string{"active", "blocked", "completed", "user-paused"}, campaign.Status) {
		return errors.New("campaign status must be active, blocked, completed, or user-paused")
	}
	if campaign.Status == "blocked" && campaign.BlockedReason == "" {
		return errors.New("campaign status=blocked requires --blocked-reason")
	}
	if campaign.Status == "completed" {
		if len(campaign.RemainingPackages) > 0 {
			return errors.New("campaign status=completed requires an empty remaining package list; use --clear-remaining after checking every exit criterion")
		}
		if campaign.Note == "" {
			return errors.New("campaign status=completed requires --note with the closure evidence")
		}
	}
	if campaign.Status == "user-paused" && campaign.Note == "" {
		return errors.New("campaign status=user-paused requires --note with the user's pause instruction")
	}
	if campaign.Status == "active" && normalizedDispatchMode(ledger.DispatchMode) == "paused" {
		return errors.New("campaign status=active conflicts with run-mode=paused; restore run-mode=active before activating the campaign")
	}
	if campaign.Status != "blocked" {
		campaign.BlockedReason = ""
	}
	if campaign.Status == "active" && !flagProvided(fs, "note") {
		campaign.Note = ""
	}
	campaign.UpdatedAt = nowISO()
	ledger.Campaign = &campaign
	if err := saveLedger(resolvedLedger, &ledger); err != nil {
		return err
	}
	resolvedEvents := *eventsPath
	if resolvedEvents == "" {
		resolvedEvents = eventsPathForLedger(resolvedLedger)
	}
	if err := appendEvent(resolvedEvents, map[string]any{
		"at":                campaign.UpdatedAt,
		"type":              "campaign",
		"status":            campaign.Status,
		"campaignId":        campaign.ID,
		"currentPackageId":  campaign.CurrentPackageID,
		"remainingPackages": campaign.RemainingPackages,
		"note":              campaign.Note,
	}); err != nil {
		return err
	}
	result := map[string]any{
		"ledger":        resolvedLedger,
		"events":        resolvedEvents,
		"campaign":      campaign,
		"campaignPause": campaignPauseDecision(&campaign),
	}
	if *jsonOut {
		return printJSON(result)
	}
	fmt.Printf("Campaign: %s (%s)\n", campaign.ID, campaign.Status)
	fmt.Printf("Outcome: %s\n", campaign.Outcome)
	fmt.Printf("Remaining packages: %d\n", len(campaign.RemainingPackages))
	fmt.Printf("Ledger: %s\n", resolvedLedger)
	return nil
}

func cmdCampaignStatus(args []string, pauseCheck bool) error {
	name := "campaign status"
	if pauseCheck {
		name = "campaign pause-check"
	}
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	ledger, err := loadLedger(resolvedLedger)
	if err != nil {
		return err
	}
	decision := campaignPauseDecision(ledger.Campaign)
	result := map[string]any{
		"ledger":        resolvedLedger,
		"campaign":      ledger.Campaign,
		"campaignPause": decision,
	}
	if *jsonOut {
		if err := printJSON(result); err != nil {
			return err
		}
	} else {
		if ledger.Campaign == nil {
			fmt.Println("Campaign: not recorded")
		} else {
			fmt.Printf("Campaign: %s (%s)\n", ledger.Campaign.ID, ledger.Campaign.Status)
			fmt.Printf("Outcome: %s\n", ledger.Campaign.Outcome)
			fmt.Printf("Remaining packages: %d\n", len(ledger.Campaign.RemainingPackages))
		}
		fmt.Printf("Pause allowed: %t\n", decision.Allowed)
		fmt.Printf("Reason: %s\n", decision.Reason)
		fmt.Printf("Next action: %s\n", decision.NextAction)
	}
	if pauseCheck && !decision.Allowed {
		return fmt.Errorf("campaign pause denied: %s", decision.Reason)
	}
	return nil
}

func campaignPauseDecision(campaign *CampaignState) CampaignPauseDecision {
	decision := CampaignPauseDecision{
		Allowed:       false,
		EvidenceLabel: "local/static",
		Campaign:      campaign,
	}
	if campaign == nil {
		decision.Reason = "no durable campaign is recorded, so package completion cannot prove the umbrella user outcome is complete"
		decision.NextAction = "record the campaign outcome and exit criteria before pausing a continuous heartbeat"
		return decision
	}
	switch campaign.Status {
	case "completed":
		if strings.TrimSpace(campaign.Authority) == "" {
			decision.Reason = "campaign is marked completed without durable cross-package authority"
			decision.NextAction = "record the campaign authority inherited by package orchestrators before pausing"
			return decision
		}
		if len(campaign.ExitCriteria) == 0 {
			decision.Reason = "campaign is marked completed without durable exit criteria"
			decision.NextAction = "record and verify the campaign exit criteria before pausing"
			return decision
		}
		if len(campaign.RemainingPackages) > 0 {
			decision.Reason = "campaign is marked completed but still has remaining packages"
			decision.NextAction = "reconcile the campaign before pausing"
			return decision
		}
		decision.Allowed = true
		decision.Reason = "campaign is explicitly completed and has no remaining packages"
		decision.NextAction = "pause or delete the campaign heartbeat after verifying the persisted automation"
	case "blocked":
		if strings.TrimSpace(campaign.BlockedReason) == "" {
			decision.Reason = "campaign is marked blocked without an exact blocked reason"
			decision.NextAction = "record the owner/live/environment blocker before pausing"
			return decision
		}
		decision.Allowed = true
		decision.Reason = "campaign is explicitly blocked with a recorded reason"
		decision.NextAction = "pause the heartbeat and send a decision-ready blocker brief"
	case "user-paused":
		if strings.TrimSpace(campaign.Note) == "" {
			decision.Reason = "campaign is marked user-paused without the user's pause instruction"
			decision.NextAction = "record the user's pause instruction before pausing the heartbeat"
			return decision
		}
		decision.Allowed = true
		decision.Reason = "campaign is explicitly paused by the user"
		decision.NextAction = "pause the heartbeat without claiming campaign completion"
	default:
		decision.Reason = fmt.Sprintf("campaign %s is still %s; one package closing is not the campaign exit condition", campaign.ID, campaign.Status)
		decision.NextAction = "select the next campaign package, or record an exact blocked/user-paused/completed campaign decision"
	}
	return decision
}
