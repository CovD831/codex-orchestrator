package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func cmdInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	eventsPath := fs.String("events", "", "events path")
	projectRoot := fs.String("project-root", ".", "project root")
	defaultBranchValue := fs.String("default-branch", "", "default branch")
	remote := fs.String("remote", "origin", "remote")
	pushPolicy := fs.String("push-policy", "manual", "push policy")
	maxConcurrency := fs.Int("max-concurrency", 2, "max concurrency")
	force := fs.Bool("force", false, "overwrite existing ledger")
	writeTemplates := fs.Bool("write-templates", false, "write starter orchestration templates under .codex-orchestrator/")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if _, err := os.Stat(expandPath(*ledgerPath)); err == nil && !*force {
		return fmt.Errorf("ledger already exists: %s (use --force to overwrite)", *ledgerPath)
	}
	root, err := filepath.Abs(*projectRoot)
	if err != nil {
		return err
	}
	branch := *defaultBranchValue
	if branch == "" {
		branch = defaultBranch(root)
	}
	now := nowISO()
	ledger := Ledger{
		Version:        1,
		ProjectRoot:    root,
		DefaultBranch:  branch,
		Remote:         *remote,
		PushPolicy:     *pushPolicy,
		MaxConcurrency: *maxConcurrency,
		CreatedAt:      now,
		UpdatedAt:      now,
		Tasks:          []Task{},
	}
	if err := writeJSON(*ledgerPath, ledger); err != nil {
		return err
	}
	resolvedEvents := *eventsPath
	if resolvedEvents == "" {
		resolvedEvents = eventsPathForLedger(*ledgerPath)
	}
	if err := appendEvent(resolvedEvents, map[string]any{
		"at":     now,
		"type":   "init",
		"status": "created",
		"ledger": *ledgerPath,
	}); err != nil {
		return err
	}
	if *writeTemplates {
		created, skipped, err := writeStarterTemplates(root, *force)
		if err != nil {
			return err
		}
		for _, path := range created {
			fmt.Printf("Initialized template: %s\n", path)
		}
		for _, path := range skipped {
			fmt.Printf("Skipped existing template: %s\n", path)
		}
	}
	fmt.Printf("Initialized ledger: %s\n", *ledgerPath)
	fmt.Printf("Initialized events: %s\n", resolvedEvents)
	return nil
}

func cmdRecordTask(args []string) error {
	fs := flag.NewFlagSet("record-task", flag.ExitOnError)
	opts, err := parseRecordTaskFlags(fs, args, "id")
	if err != nil {
		return err
	}
	if _, err := recordLedgerTask(opts); err != nil {
		return err
	}
	fmt.Printf("Recorded task: %s\n", opts.ID)
	return nil
}

func cmdDispatch(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: codex-orchestrator dispatch record|reconcile")
	}
	switch args[0] {
	case "record":
		return cmdDispatchRecord(args[1:])
	case "reconcile":
		return cmdDispatchReconcile(args[1:])
	case "help", "-h", "--help":
		fmt.Println("usage: codex-orchestrator dispatch record|reconcile")
		return nil
	default:
		return fmt.Errorf("unknown dispatch subcommand: %s", args[0])
	}
}

func cmdRunMode(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: codex-orchestrator run-mode set --dispatch-mode active|drain|paused")
	}
	switch args[0] {
	case "set":
		return cmdRunModeSet(args[1:])
	case "help", "-h", "--help":
		fmt.Println("usage: codex-orchestrator run-mode set --dispatch-mode active|drain|paused")
		return nil
	default:
		return fmt.Errorf("unknown run-mode subcommand: %s", args[0])
	}
}

func cmdRunModeSet(args []string) error {
	fs := flag.NewFlagSet("run-mode set", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	eventsPath := fs.String("events", "", "events path")
	dispatchMode := fs.String("dispatch-mode", "", "dispatch mode: active, drain, or paused")
	note := fs.String("note", "", "run mode note")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	mode := strings.TrimSpace(*dispatchMode)
	if !containsString([]string{"active", "drain", "paused"}, mode) {
		return errors.New("run-mode set requires --dispatch-mode active|drain|paused")
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	ledger, err := loadLedger(resolvedLedger)
	if err != nil {
		return err
	}
	if mode == "paused" && ledger.Campaign != nil {
		decision := campaignPauseDecision(ledger.Campaign)
		if !decision.Allowed {
			return fmt.Errorf("cannot set run-mode=paused: %s; %s", decision.Reason, decision.NextAction)
		}
	}
	ledger.DispatchMode = mode
	ledger.DispatchNote = strings.TrimSpace(*note)
	if mode == "active" && ledger.DispatchNote == "" {
		ledger.DispatchNote = ""
	}
	if err := saveLedger(resolvedLedger, &ledger); err != nil {
		return err
	}
	resolvedEvents := *eventsPath
	if resolvedEvents == "" {
		resolvedEvents = eventsPathForLedger(resolvedLedger)
	}
	event := map[string]any{
		"at":           nowISO(),
		"type":         "run-mode",
		"status":       mode,
		"dispatchMode": mode,
	}
	if ledger.DispatchNote != "" {
		event["note"] = ledger.DispatchNote
	}
	if err := appendEvent(resolvedEvents, event); err != nil {
		return err
	}
	result := map[string]any{
		"ledger":       resolvedLedger,
		"events":       resolvedEvents,
		"dispatchMode": mode,
		"dispatchNote": emptyToNil(ledger.DispatchNote),
	}
	if *jsonOut {
		return printJSON(result)
	}
	fmt.Printf("Dispatch mode: %s\n", humanDispatchModeLabel(mode))
	if ledger.DispatchNote != "" {
		fmt.Printf("Dispatch note: %s\n", ledger.DispatchNote)
	}
	fmt.Printf("Ledger: %s\n", resolvedLedger)
	fmt.Printf("Events: %s\n", resolvedEvents)
	return nil
}

func cmdDispatchRecord(args []string) error {
	fs := flag.NewFlagSet("dispatch record", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	jsonOut := fs.Bool("json", false, "print JSON")
	opts, err := parseRecordTaskFlags(fs, args, "task-id")
	if err != nil {
		return err
	}
	opts.LedgerPath = resolveDefaultLedgerPath(*repo, opts.LedgerPath, flagProvided(fs, "ledger"))
	if opts.ID == "" {
		return errors.New("dispatch record requires --task-id")
	}
	if opts.Worktree == "" && opts.PendingWorktreeID == "" {
		return errors.New("dispatch record requires --pending-worktree-id or --worktree")
	}
	if opts.Worktree != "" && opts.Branch == "" {
		return errors.New("dispatch record requires --branch when --worktree is set")
	}
	if opts.MaxRuntimeMinutes < 0 {
		return errors.New("dispatch record --max-runtime-minutes cannot be negative")
	}
	if opts.ReviewBudgetMinutes < 0 {
		return errors.New("dispatch record --review-budget-minutes cannot be negative")
	}
	if opts.Note == "" {
		opts.Note = "Dispatch recorded from Codex App setup output."
	}
	result, err := recordLedgerTask(opts)
	if err != nil {
		return err
	}
	dispatch := DispatchResult{
		Command:       "dispatch record",
		EvidenceLabel: "local/static",
		LedgerPath:    result.LedgerPath,
		EventsPath:    result.EventsPath,
		Task:          result.Task,
		Summary:       "Dispatch setup was recorded in the local ledger.",
		Warnings: []string{
			"pendingWorktreeId is local/static setup evidence only; it is not proof that a worker is running.",
			"A recorded task is not proof of task correctness; use observe/status and review gates after worktree setup resolves.",
		},
		NextActions: []string{
			"Wait for Codex App worktree setup to resolve.",
			"Run codex-orchestrator dispatch reconcile --task-id " + opts.ID + " after git worktree truth exists.",
		},
	}
	if *jsonOut {
		return printJSON(dispatch)
	}
	printDispatchResult(dispatch)
	return nil
}

func cmdDispatchReconcile(args []string) error {
	fs := flag.NewFlagSet("dispatch reconcile", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	eventsPath := fs.String("events", "", "events path")
	taskID := fs.String("task-id", "", "task id")
	worktreePath := fs.String("worktree", "", "resolved task worktree path")
	branchName := fs.String("branch", "", "resolved task branch")
	status := fs.String("status", "active", "status to record after reconciliation")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *taskID == "" {
		return errors.New("dispatch reconcile requires --task-id")
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	ledger, err := loadLedger(resolvedLedger)
	if err != nil {
		return err
	}
	taskIndex := findTaskIndex(ledger.Tasks, *taskID)
	if taskIndex < 0 {
		return fmt.Errorf("task not found: %s", *taskID)
	}
	task := &ledger.Tasks[taskIndex]
	entries, err := gitWorktreeEntries(ledger.ProjectRoot)
	if err != nil {
		return err
	}
	entry, err := resolveDispatchWorktree(entries, *worktreePath, firstNonEmpty(*branchName, task.Branch))
	if err != nil {
		return err
	}
	resolvedBranch := *branchName
	if resolvedBranch == "" {
		resolvedBranch = entry.Branch
	}
	if resolvedBranch == "" {
		return fmt.Errorf("dispatch reconcile could not determine branch for worktree: %s", entry.Path)
	}
	if task.Branch != "" && task.Branch != resolvedBranch {
		return fmt.Errorf("dispatch reconcile branch mismatch for %s: ledger has %s, git has %s", task.ID, task.Branch, resolvedBranch)
	}
	now := nowISO()
	task.Worktree = entry.Path
	task.Branch = resolvedBranch
	if *status != "" {
		task.Status = *status
	}
	task.LastObservation = map[string]string{
		"at":     now,
		"result": task.Status,
		"note":   "Dispatch reconciled to local git worktree truth.",
	}
	event := map[string]any{
		"at":       now,
		"type":     "dispatch-reconcile",
		"taskId":   task.ID,
		"status":   task.Status,
		"worktree": task.Worktree,
		"branch":   task.Branch,
		"note":     "Resolved Codex App pending setup to local git worktree truth.",
	}
	if task.PendingWorktreeID != "" {
		event["pendingWorktreeId"] = task.PendingWorktreeID
	}
	task.History = append(task.History, compactEvent(event))
	if err := saveLedger(resolvedLedger, &ledger); err != nil {
		return err
	}
	resolvedEvents := *eventsPath
	if resolvedEvents == "" {
		resolvedEvents = eventsPathForLedger(resolvedLedger)
	}
	if err := appendEvent(resolvedEvents, event); err != nil {
		return err
	}
	dispatch := DispatchResult{
		Command:       "dispatch reconcile",
		EvidenceLabel: "local/static",
		LedgerPath:    resolvedLedger,
		EventsPath:    resolvedEvents,
		Task:          *task,
		GitWorktree:   entry,
		Summary:       "Dispatch setup was reconciled to a local git worktree and branch.",
		Warnings: []string{
			"Resolved worktree/branch is local/static setup evidence only; it is not proof of task correctness.",
			"Run observe/status and the task gates before treating the worker output as reviewable or complete.",
		},
		NextActions: []string{
			"Run codex-orchestrator observe --json to classify current task state.",
			"Review the worker diff and gates before merge/push/cleanup decisions.",
		},
	}
	if *jsonOut {
		return printJSON(dispatch)
	}
	printDispatchResult(dispatch)
	return nil
}

func parseRecordTaskFlags(fs *flag.FlagSet, args []string, idFlag string) (RecordTaskOptions, error) {
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	eventsPath := fs.String("events", "", "events path")
	id := fs.String(idFlag, "", "task id")
	title := fs.String("title", "", "task title")
	packageID := fs.String("package-id", "", "feature package id")
	threadID := fs.String("thread-id", "", "Codex thread id")
	pendingWorktreeID := fs.String("pending-worktree-id", "", "opaque Codex App pending worktree setup id")
	worktree := fs.String("worktree", "", "task worktree path")
	branch := fs.String("branch", "", "task branch")
	baseCommit := fs.String("base-commit", "", "base commit")
	status := fs.String("status", "active", "task status")
	evidence := fs.String("evidence", "local", "expected evidence type")
	evidenceNote := fs.String("evidence-note", "", "evidence note")
	maxRuntimeMinutes := fs.Int("max-runtime-minutes", 0, "optional task runtime budget in minutes")
	reviewBudgetMinutes := fs.Int("review-budget-minutes", 0, "optional task review budget in minutes")
	budgetNote := fs.String("budget-note", "", "optional budget note")
	note := fs.String("note", "", "history note")
	userInstruction := fs.String("user-instruction", "", "user instruction or task contract summary")
	evidenceBoundary := fs.String("evidence-boundary", "", "evidence boundary to preserve for this task")
	packageSwitchReason := fs.String("package-switch-reason", "", "why this task is allowed in or outside the current package lane")
	var allowed stringList
	var forbidden stringList
	var gates stringList
	var constraints stringList
	var authority stringList
	fs.Var(&allowed, "allowed", "allowed write path, repeatable")
	fs.Var(&forbidden, "forbidden", "forbidden path, repeatable")
	fs.Var(&gates, "gate", "verification gate, repeatable")
	fs.Var(&constraints, "constraint", "task constraint or boundary, repeatable")
	fs.Var(&authority, "authority", "source-of-truth instruction/doc, repeatable")
	if err := fs.Parse(args); err != nil {
		return RecordTaskOptions{}, err
	}
	statusProvided := flagProvided(fs, "status")
	return RecordTaskOptions{
		LedgerPath:          *ledgerPath,
		EventsPath:          *eventsPath,
		ID:                  *id,
		Title:               *title,
		PackageID:           *packageID,
		ThreadID:            *threadID,
		PendingWorktreeID:   *pendingWorktreeID,
		Worktree:            *worktree,
		Branch:              *branch,
		BaseCommit:          *baseCommit,
		Status:              *status,
		StatusProvided:      statusProvided,
		Evidence:            *evidence,
		EvidenceNote:        *evidenceNote,
		MaxRuntimeMinutes:   *maxRuntimeMinutes,
		ReviewBudgetMinutes: *reviewBudgetMinutes,
		BudgetNote:          *budgetNote,
		Note:                *note,
		Allowed:             []string(allowed),
		Forbidden:           []string(forbidden),
		Gates:               []string(gates),
		Constraints:         []string(constraints),
		Authority:           []string(authority),
		UserInstruction:     *userInstruction,
		EvidenceBoundary:    *evidenceBoundary,
		PackageSwitchReason: *packageSwitchReason,
	}, nil
}

func recordLedgerTask(opts RecordTaskOptions) (TaskRecordResult, error) {
	if opts.ID == "" {
		return TaskRecordResult{}, errors.New("record-task requires --id")
	}
	if opts.Worktree == "" && opts.PendingWorktreeID == "" {
		return TaskRecordResult{}, errors.New("record-task requires --worktree or --pending-worktree-id")
	}
	if opts.Worktree != "" && opts.Branch == "" {
		return TaskRecordResult{}, errors.New("record-task requires --branch when --worktree is set")
	}
	if opts.MaxRuntimeMinutes < 0 {
		return TaskRecordResult{}, errors.New("record-task --max-runtime-minutes cannot be negative")
	}
	if opts.ReviewBudgetMinutes < 0 {
		return TaskRecordResult{}, errors.New("record-task --review-budget-minutes cannot be negative")
	}
	ledger, err := loadLedger(opts.LedgerPath)
	if err != nil {
		return TaskRecordResult{}, err
	}
	if findTaskIndex(ledger.Tasks, opts.ID) >= 0 {
		return TaskRecordResult{}, fmt.Errorf("task already exists: %s", opts.ID)
	}
	base := opts.BaseCommit
	if base == "" {
		base = headCommit(ledger.ProjectRoot)
	}
	now := nowISO()
	taskTitle := opts.Title
	if taskTitle == "" {
		taskTitle = opts.ID
	}
	historyNote := opts.Note
	if historyNote == "" {
		historyNote = "Task recorded."
	}
	taskStatus := opts.Status
	if !opts.StatusProvided && opts.Worktree == "" && opts.PendingWorktreeID != "" {
		taskStatus = "pending-setup"
	}
	observationNote := "Task recorded."
	if opts.Worktree == "" && opts.PendingWorktreeID != "" {
		observationNote = "Pending worktree setup recorded."
	}
	task := Task{
		ID:                opts.ID,
		Title:             taskTitle,
		PackageID:         strings.TrimSpace(opts.PackageID),
		ThreadID:          opts.ThreadID,
		PendingWorktreeID: opts.PendingWorktreeID,
		Worktree:          opts.Worktree,
		Branch:            opts.Branch,
		BaseCommit:        base,
		Status:            taskStatus,
		Budget:            taskBudgetFromFlags(opts.MaxRuntimeMinutes, opts.ReviewBudgetMinutes, opts.BudgetNote),
		WriteSet: map[string][]string{
			"allowed":   append([]string(nil), opts.Allowed...),
			"forbidden": append([]string(nil), opts.Forbidden...),
		},
		Gates: append([]string(nil), opts.Gates...),
		Evidence: map[string]any{
			"expected": opts.Evidence,
			"labels":   []string{"direct", "proxy", "blocked"},
			"notes":    opts.EvidenceNote,
		},
		ConstraintStack: taskConstraintStack(opts),
		LastObservation: map[string]string{
			"at":     now,
			"result": taskStatus,
			"note":   observationNote,
		},
		History: []map[string]string{{
			"at":     now,
			"type":   "record-task",
			"status": taskStatus,
			"note":   historyNote,
		}},
	}
	if opts.PendingWorktreeID != "" {
		task.History[0]["pendingWorktreeId"] = opts.PendingWorktreeID
	}
	if task.PackageID != "" {
		task.History[0]["packageId"] = task.PackageID
	}
	if task.ConstraintStack != nil && task.ConstraintStack.PackageSwitchReason != "" {
		task.History[0]["packageSwitchReason"] = task.ConstraintStack.PackageSwitchReason
	}
	ledger.Tasks = append(ledger.Tasks, task)
	if err := saveLedger(opts.LedgerPath, &ledger); err != nil {
		return TaskRecordResult{}, err
	}
	resolvedEvents := opts.EventsPath
	if resolvedEvents == "" {
		resolvedEvents = eventsPathForLedger(opts.LedgerPath)
	}
	event := map[string]any{
		"at":     nowISO(),
		"type":   "record-task",
		"taskId": opts.ID,
		"status": taskStatus,
	}
	if opts.PendingWorktreeID != "" {
		event["pendingWorktreeId"] = opts.PendingWorktreeID
	}
	if task.PackageID != "" {
		event["packageId"] = task.PackageID
	}
	if opts.Worktree != "" {
		event["worktree"] = opts.Worktree
	}
	if opts.Branch != "" {
		event["branch"] = opts.Branch
	}
	if task.Budget != nil {
		event["budget"] = task.Budget
	}
	if err := appendEvent(resolvedEvents, event); err != nil {
		return TaskRecordResult{}, err
	}
	return TaskRecordResult{Task: task, LedgerPath: opts.LedgerPath, EventsPath: resolvedEvents}, nil
}

func taskConstraintStack(opts RecordTaskOptions) *ConstraintStack {
	stack := ConstraintStack{
		UserInstruction:     strings.TrimSpace(opts.UserInstruction),
		Constraints:         uniqueSortedStrings(trimmedStrings(opts.Constraints)),
		AllowedPaths:        uniqueSortedStrings(trimmedStrings(opts.Allowed)),
		ForbiddenPaths:      uniqueSortedStrings(trimmedStrings(opts.Forbidden)),
		RequiredGates:       uniqueSortedStrings(trimmedStrings(opts.Gates)),
		EvidenceBoundary:    strings.TrimSpace(firstNonEmpty(opts.EvidenceBoundary, opts.Evidence)),
		Authority:           uniqueSortedStrings(trimmedStrings(opts.Authority)),
		PackageID:           strings.TrimSpace(opts.PackageID),
		PackageSwitchReason: strings.TrimSpace(opts.PackageSwitchReason),
	}
	if stack.UserInstruction == "" &&
		len(stack.Constraints) == 0 &&
		len(stack.AllowedPaths) == 0 &&
		len(stack.ForbiddenPaths) == 0 &&
		len(stack.RequiredGates) == 0 &&
		stack.EvidenceBoundary == "" &&
		len(stack.Authority) == 0 &&
		stack.PackageID == "" &&
		stack.PackageSwitchReason == "" {
		return nil
	}
	return &stack
}

func trimmedStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func cmdAppendEvent(args []string) error {
	fs := flag.NewFlagSet("append-event", flag.ExitOnError)
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	eventsPath := fs.String("events", "", "events path")
	taskID := fs.String("task-id", "", "task id")
	eventType := fs.String("type", "", "event type")
	status := fs.String("status", "", "status")
	pendingWorktreeID := fs.String("pending-worktree-id", "", "opaque Codex App pending worktree setup id")
	worktree := fs.String("worktree", "", "task worktree path to record on the ledger task")
	branch := fs.String("branch", "", "task branch to record on the ledger task")
	note := fs.String("note", "", "event note")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *eventType == "" {
		return errors.New("append-event requires --type")
	}
	if *taskID == "" && (*pendingWorktreeID != "" || *worktree != "" || *branch != "") {
		return errors.New("append-event requires --task-id when updating pending-worktree-id, worktree, or branch")
	}
	ledger, err := loadLedger(*ledgerPath)
	if err != nil {
		return err
	}
	taskIndex := -1
	if *taskID != "" {
		taskIndex = findTaskIndex(ledger.Tasks, *taskID)
		if taskIndex < 0 {
			return fmt.Errorf("task not found: %s", *taskID)
		}
	}
	now := nowISO()
	event := map[string]any{
		"at":     now,
		"type":   *eventType,
		"status": emptyToNil(*status),
		"taskId": emptyToNil(*taskID),
		"note":   *note,
	}
	if *pendingWorktreeID != "" {
		event["pendingWorktreeId"] = *pendingWorktreeID
	}
	if *worktree != "" {
		event["worktree"] = *worktree
	}
	if *branch != "" {
		event["branch"] = *branch
	}
	resolvedEvents := *eventsPath
	if resolvedEvents == "" {
		resolvedEvents = eventsPathForLedger(*ledgerPath)
	}
	if err := appendEvent(resolvedEvents, event); err != nil {
		return err
	}
	if *taskID != "" {
		task := &ledger.Tasks[taskIndex]
		if *status != "" {
			task.Status = *status
		}
		if *pendingWorktreeID != "" {
			task.PendingWorktreeID = *pendingWorktreeID
		}
		if *worktree != "" {
			task.Worktree = *worktree
		}
		if *branch != "" {
			task.Branch = *branch
		}
		task.LastObservation = map[string]string{
			"at":     now,
			"result": task.Status,
			"note":   *note,
		}
		task.History = append(task.History, compactEvent(event))
		if err := saveLedger(*ledgerPath, &ledger); err != nil {
			return err
		}
	}
	fmt.Printf("Appended event: %s\n", *eventType)
	return nil
}

func cmdMisalignment(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: codex-orchestrator misalignment record|report")
	}
	switch args[0] {
	case "record":
		return cmdMisalignmentRecord(args[1:])
	case "report":
		return cmdMisalignmentReport(args[1:])
	case "help", "-h", "--help":
		fmt.Println("usage: codex-orchestrator misalignment record|report")
		return nil
	default:
		return fmt.Errorf("unknown misalignment subcommand: %s", args[0])
	}
}

func cmdMisalignmentRecord(args []string) error {
	fs := flag.NewFlagSet("misalignment record", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	eventsPath := fs.String("events", "", "events path")
	category := fs.String("category", "", "misalignment category")
	source := fs.String("source", "", "source of the event: user-pushback, reviewer, helper, worker, etc.")
	taskID := fs.String("task-id", "", "task id")
	packageID := fs.String("package-id", "", "package id")
	severity := fs.String("severity", "medium", "severity: low, medium, or high")
	status := fs.String("status", "open", "status: open, resolved, or blocked")
	evidenceLabel := fs.String("evidence-label", "local/static", "evidence label")
	note := fs.String("note", "", "event note")
	resolution := fs.String("resolution", "", "resolution note")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*category) == "" {
		return errors.New("misalignment record requires --category")
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	ledger, err := loadLedger(resolvedLedger)
	if err != nil {
		return err
	}
	event := MisalignmentEvent{
		At:            nowISO(),
		Category:      strings.TrimSpace(*category),
		Source:        strings.TrimSpace(*source),
		TaskID:        strings.TrimSpace(*taskID),
		PackageID:     strings.TrimSpace(*packageID),
		Severity:      normalizedMisalignmentSeverity(*severity),
		Status:        normalizedMisalignmentStatus(*status),
		EvidenceLabel: firstNonEmpty(strings.TrimSpace(*evidenceLabel), "local/static"),
		Note:          strings.TrimSpace(*note),
		Resolution:    strings.TrimSpace(*resolution),
	}
	if event.PackageID == "" && event.TaskID != "" {
		if idx := findTaskIndex(ledger.Tasks, event.TaskID); idx >= 0 {
			event.PackageID = ledger.Tasks[idx].PackageID
		}
	}
	ledger.MisalignmentEvents = append(ledger.MisalignmentEvents, event)
	if err := saveLedger(resolvedLedger, &ledger); err != nil {
		return err
	}
	resolvedEvents := *eventsPath
	if resolvedEvents == "" {
		resolvedEvents = eventsPathForLedger(resolvedLedger)
	}
	if err := appendEvent(resolvedEvents, map[string]any{
		"at":            event.At,
		"type":          "misalignment",
		"category":      event.Category,
		"source":        emptyToNil(event.Source),
		"taskId":        emptyToNil(event.TaskID),
		"packageId":     emptyToNil(event.PackageID),
		"severity":      event.Severity,
		"status":        event.Status,
		"evidenceLabel": event.EvidenceLabel,
		"note":          event.Note,
		"resolution":    emptyToNil(event.Resolution),
	}); err != nil {
		return err
	}
	result := map[string]any{
		"ledger":        resolvedLedger,
		"events":        resolvedEvents,
		"evidenceLabel": "local/static",
		"event":         event,
	}
	if *jsonOut {
		return printJSON(result)
	}
	fmt.Printf("Recorded misalignment event: %s (%s)\n", event.Category, event.Status)
	fmt.Printf("Ledger: %s\n", resolvedLedger)
	fmt.Printf("Evidence: local/static event log only; no orchestration action was performed.\n")
	return nil
}

func cmdMisalignmentReport(args []string) error {
	fs := flag.NewFlagSet("misalignment report", flag.ExitOnError)
	repo := fs.String("repo", ".", "repository path used to resolve the default ledger")
	ledgerPath := fs.String("ledger", defaultLedger, "ledger path")
	writeReport := fs.String("write-report", "", "write report JSON")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	resolvedLedger := resolveDefaultLedgerPath(*repo, *ledgerPath, flagProvided(fs, "ledger"))
	report, err := buildMisalignmentInsightsReport(expandPath(*repo), resolvedLedger)
	if err != nil {
		return err
	}
	if *writeReport != "" {
		if err := writeJSON(expandPath(*writeReport), report); err != nil {
			return err
		}
	}
	if *jsonOut {
		return printJSON(report)
	}
	fmt.Printf("Misalignment status: %s\n", report.Status)
	fmt.Printf("Events: %d\n", report.Total)
	fmt.Printf("Trust risk: %s - %s\n", report.TrustRisk.Status, report.TrustRisk.Summary)
	if *writeReport != "" {
		fmt.Printf("Wrote report: %s\n", expandPath(*writeReport))
	}
	return nil
}

func normalizedMisalignmentSeverity(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "low", "medium", "high":
		return strings.ToLower(strings.TrimSpace(value))
	case "blocker", "critical":
		return "high"
	case "":
		return "medium"
	default:
		return "medium"
	}
}

func normalizedMisalignmentStatus(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "open", "resolved", "blocked":
		return strings.ToLower(strings.TrimSpace(value))
	case "closed", "fixed":
		return "resolved"
	case "":
		return "open"
	default:
		return "open"
	}
}

func buildMisalignmentInsightsReport(repoPath string, ledgerPath string) (MisalignmentInsightsReport, error) {
	ledger, err := loadLedger(ledgerPath)
	report := MisalignmentInsightsReport{
		SchemaVersion:    1,
		Command:          "misalignment report",
		GeneratedAt:      nowISO(),
		Status:           "passed",
		EvidenceLabel:    "local/static",
		Boundary:         "This report reads local ledger/status evidence only. It does not prove model intent, Codex App runtime delivery, direct device/runtime behavior, or production state.",
		RepoPath:         repoPath,
		LedgerPath:       ledgerPath,
		CountsByCategory: map[string]int{},
		CountsByStatus:   map[string]int{},
		Evidence: normalizedEvidence(map[string][]string{
			"local": {"Loaded local ledger misalignment events and local/static status heuristics."},
		}),
		ActionsTaken:        []string{"Generated local/static misalignment insights report"},
		NextSuggestedAction: "Review open/high trust risks before accepting worker claims, dispatching more work, or closing a package.",
	}
	if err != nil {
		report.Status = "blocked"
		report.NeedsHuman = true
		report.BlockedReason = "could not load ledger"
		report.Evidence["blocked"] = append(report.Evidence["blocked"], err.Error())
		return report, nil
	}
	report.RepoPath = firstNonEmpty(ledger.ProjectRoot, repoPath)
	events := append([]MisalignmentEvent(nil), ledger.MisalignmentEvents...)
	report.Total = len(events)
	for _, event := range events {
		report.CountsByCategory[firstNonEmpty(event.Category, "unknown")]++
		report.CountsByStatus[firstNonEmpty(event.Status, "unknown")]++
	}
	sort.SliceStable(events, func(i, j int) bool {
		return events[i].At > events[j].At
	})
	if len(events) > 10 {
		events = events[:10]
	}
	report.Recent = events
	summary, observeErr := observe(ledgerPath)
	if observeErr != nil {
		report.Status = "warning"
		report.NeedsHuman = true
		report.Evidence["blocked"] = append(report.Evidence["blocked"], "Could not build observe trust-risk context: "+observeErr.Error())
		report.TrustRisk = buildTrustRiskReport(ledger, nil, nil)
		return report, nil
	}
	report.TrustRisk = buildTrustRiskReport(ledger, summary.Observations, summary.HeartbeatStatus)
	if report.TrustRisk.Status == "blocked" {
		report.Status = "blocked"
		report.NeedsHuman = true
	} else if report.TrustRisk.Status == "warning" && report.Status == "passed" {
		report.Status = "warning"
	}
	return report, nil
}

func buildTrustRiskReport(ledger Ledger, observations []Observation, heartbeat *HeartbeatStatus) TrustRiskReport {
	report := TrustRiskReport{
		EvidenceLabel: "local/static",
		Status:        "ok",
		Summary:       "No open trust-risk signal found in local ledger/status evidence.",
	}
	addRisk := func(kind, severity, taskID, packageID, summary, next string) {
		report.Items = append(report.Items, TrustRiskItem{
			Kind:          kind,
			Severity:      severity,
			TaskID:        taskID,
			PackageID:     packageID,
			Summary:       summary,
			EvidenceLabel: "local/static",
			NextAction:    next,
		})
		if severity == "high" {
			report.Status = "blocked"
		} else if report.Status == "ok" {
			report.Status = "warning"
		}
		if next != "" {
			report.RecommendedActions = append(report.RecommendedActions, next)
		}
	}
	for _, event := range ledger.MisalignmentEvents {
		if normalizedMisalignmentStatus(event.Status) == "resolved" {
			continue
		}
		severity := normalizedMisalignmentSeverity(event.Severity)
		addRisk(
			"misalignment-event",
			severity,
			event.TaskID,
			event.PackageID,
			fmt.Sprintf("%s: %s", firstNonEmpty(event.Category, "unknown"), firstNonEmpty(event.Note, "open misalignment event")),
			"Resolve or explicitly accept this misalignment event before claiming the package is closed.",
		)
	}
	for _, observation := range observations {
		switch observation.Status {
		case "completed-unreviewed":
			addRisk("unverified-completion", "medium", observation.ID, "", "worker has a clean task commit but has not passed orchestrator acceptance", "Run merge-readiness/acceptance checks before merge/push/cleanup.")
		case "stale-needs-inspection":
			addRisk("stale-worker", "medium", observation.ID, "", "worker is stale and needs repo-truth inspection", "Inspect worktree truth; do not wait indefinitely or dispatch filler work.")
		case "blocked":
			addRisk("blocked-worker", "high", observation.ID, "", firstNonEmpty(observation.Note, "worker is blocked"), "Record the blocker and avoid claiming progress from weak evidence.")
		}
		if observation.PendingWorktreeID != "" && observation.Worktree == "" && observation.Status != "pending-setup" {
			addRisk("setup-reconcile-gap", "medium", observation.ID, "", "pendingWorktreeId exists without a resolved worktree in local status", "Run dispatch reconcile after git worktree truth appears, or mark setup blocked.")
		}
	}
	for _, task := range ledger.Tasks {
		if task.ConstraintStack == nil {
			continue
		}
		if task.ConstraintStack.PackageID != "" && task.PackageID != "" && task.ConstraintStack.PackageID != task.PackageID {
			addRisk("constraint-stack-drift", "medium", task.ID, task.PackageID, "task package differs from its recorded constraint snapshot", "Review the task contract before using this ledger record for dispatch or acceptance.")
		}
		if task.Status == "completed-unreviewed" && len(task.Gates) == 0 {
			addRisk("claim-without-gates", "medium", task.ID, task.PackageID, "completed-unreviewed task has no recorded gates", "Record credible gates or keep acceptance blocked.")
		}
	}
	if heartbeat != nil && heartbeat.Status == "missed" {
		addRisk("missed-heartbeat", "medium", "", "", fmt.Sprintf("heartbeat gap=%s estimatedMissedRuns=%d", heartbeat.Gap, heartbeat.EstimatedMissedRuns), "Report the missed wakeup before continuing normal dispatch/review work.")
	}
	sort.SliceStable(report.Items, func(i, j int) bool {
		if report.Items[i].Severity != report.Items[j].Severity {
			return riskSeverityRank(report.Items[i].Severity) < riskSeverityRank(report.Items[j].Severity)
		}
		return report.Items[i].Kind < report.Items[j].Kind
	})
	report.RecommendedActions = uniqueSortedStrings(report.RecommendedActions)
	if len(report.Items) > 0 {
		report.Summary = fmt.Sprintf("%d local/static trust-risk signal(s): %s.", len(report.Items), trustRiskKinds(report.Items))
	}
	return report
}

func riskSeverityRank(severity string) int {
	switch normalizedMisalignmentSeverity(severity) {
	case "high":
		return 0
	case "medium":
		return 1
	default:
		return 2
	}
}

func trustRiskKinds(items []TrustRiskItem) string {
	counts := map[string]int{}
	for _, item := range items {
		counts[item.Kind]++
	}
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", key, counts[key]))
	}
	return strings.Join(parts, ", ")
}
