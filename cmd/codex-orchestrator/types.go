package main

const (
	defaultStateDir = ".codex-orchestrator"
	defaultLedger   = defaultStateDir + "/ledger.json"
	defaultEvents   = defaultStateDir + "/events.jsonl"
)

type Ledger struct {
	Version            int                 `json:"version"`
	ProjectRoot        string              `json:"projectRoot"`
	DefaultBranch      string              `json:"defaultBranch"`
	Remote             string              `json:"remote"`
	PushPolicy         string              `json:"pushPolicy"`
	DispatchMode       string              `json:"dispatchMode,omitempty"`
	DispatchNote       string              `json:"dispatchNote,omitempty"`
	Campaign           *CampaignState      `json:"campaign,omitempty"`
	MaxConcurrency     int                 `json:"maxConcurrency"`
	CreatedAt          string              `json:"createdAt"`
	UpdatedAt          string              `json:"updatedAt"`
	Tasks              []Task              `json:"tasks"`
	RoutineRuns        []RoutineRun        `json:"routineRuns,omitempty"`
	MisalignmentEvents []MisalignmentEvent `json:"misalignmentEvents,omitempty"`

	// persistenceSnapshot is the exact JSON bytes observed by loadLedger. It is
	// intentionally not serialized; saveLedger uses it for optimistic
	// stale-writer detection and unknown-field preservation while holding the
	// cross-process persistence lock.
	persistenceSnapshot []byte
}

type CampaignState struct {
	ID                string   `json:"id"`
	Outcome           string   `json:"outcome"`
	Authority         string   `json:"authority"`
	Status            string   `json:"status"`
	ExitCriteria      []string `json:"exitCriteria,omitempty"`
	RemainingPackages []string `json:"remainingPackages,omitempty"`
	CurrentPackageID  string   `json:"currentPackageId,omitempty"`
	BlockedReason     string   `json:"blockedReason,omitempty"`
	Note              string   `json:"note,omitempty"`
	UpdatedAt         string   `json:"updatedAt"`
}

type CampaignPauseDecision struct {
	Allowed       bool           `json:"allowed"`
	EvidenceLabel string         `json:"evidenceLabel"`
	Reason        string         `json:"reason"`
	NextAction    string         `json:"nextAction"`
	Campaign      *CampaignState `json:"campaign,omitempty"`
}

type Task struct {
	ID                string              `json:"id"`
	Title             string              `json:"title,omitempty"`
	PackageID         string              `json:"packageId,omitempty"`
	ThreadID          string              `json:"threadId,omitempty"`
	PendingWorktreeID string              `json:"pendingWorktreeId,omitempty"`
	Worktree          string              `json:"worktree,omitempty"`
	Branch            string              `json:"branch,omitempty"`
	BaseCommit        string              `json:"baseCommit,omitempty"`
	Status            string              `json:"status"`
	Budget            *BudgetMetadata     `json:"budget,omitempty"`
	WriteSet          map[string][]string `json:"writeSet,omitempty"`
	Gates             []string            `json:"gates,omitempty"`
	Evidence          map[string]any      `json:"evidence,omitempty"`
	ConstraintStack   *ConstraintStack    `json:"constraintStack,omitempty"`
	LastObservation   map[string]string   `json:"lastObservation,omitempty"`
	History           []map[string]string `json:"history,omitempty"`
}

type ConstraintStack struct {
	UserInstruction     string   `json:"userInstruction,omitempty"`
	Constraints         []string `json:"constraints,omitempty"`
	AllowedPaths        []string `json:"allowedPaths,omitempty"`
	ForbiddenPaths      []string `json:"forbiddenPaths,omitempty"`
	RequiredGates       []string `json:"requiredGates,omitempty"`
	EvidenceBoundary    string   `json:"evidenceBoundary,omitempty"`
	Authority           []string `json:"authority,omitempty"`
	PackageID           string   `json:"packageId,omitempty"`
	PackageSwitchReason string   `json:"packageSwitchReason,omitempty"`
}

type MisalignmentEvent struct {
	At            string `json:"at"`
	Category      string `json:"category"`
	Source        string `json:"source,omitempty"`
	TaskID        string `json:"taskId,omitempty"`
	PackageID     string `json:"packageId,omitempty"`
	Severity      string `json:"severity"`
	Status        string `json:"status"`
	EvidenceLabel string `json:"evidenceLabel"`
	Note          string `json:"note,omitempty"`
	Resolution    string `json:"resolution,omitempty"`
}

type ContextPackReport struct {
	SchemaVersion       int                   `json:"schemaVersion"`
	Command             string                `json:"command"`
	GeneratedAt         string                `json:"generatedAt"`
	Status              string                `json:"status"`
	EvidenceLabel       string                `json:"evidenceLabel"`
	Boundary            string                `json:"boundary"`
	RepoPath            string                `json:"repoPath"`
	LedgerPath          string                `json:"ledgerPath"`
	CurrentLane         string                `json:"currentLane"`
	DispatchMode        string                `json:"dispatchMode"`
	Campaign            *CampaignState        `json:"campaign,omitempty"`
	CampaignPause       CampaignPauseDecision `json:"campaignPause"`
	Counts              map[string]int        `json:"counts"`
	ReadFirst           []string              `json:"readFirst"`
	CurrentWork         []string              `json:"currentWork,omitempty"`
	Completed           []string              `json:"completed,omitempty"`
	Risks               []string              `json:"risks,omitempty"`
	NextAction          string                `json:"nextAction"`
	RestartPolicy       string                `json:"restartPolicy"`
	ContractPolicy      string                `json:"contractPolicy"`
	SubjectiveRubric    []string              `json:"subjectiveRubric,omitempty"`
	ActionsTaken        []string              `json:"actionsTaken"`
	NextSuggestedAction string                `json:"nextSuggestedAction"`
}

type BudgetMetadata struct {
	MaxRuntimeMinutes   int    `json:"maxRuntimeMinutes,omitempty"`
	ReviewBudgetMinutes int    `json:"reviewBudgetMinutes,omitempty"`
	Note                string `json:"note,omitempty"`
}

type Observation struct {
	ID                string          `json:"id,omitempty"`
	Status            string          `json:"status"`
	Action            string          `json:"action"`
	Note              string          `json:"note"`
	Signal            string          `json:"signal,omitempty"`
	State             LocalTaskState  `json:"state"`
	LedgerStatus      string          `json:"ledgerStatus,omitempty"`
	Branch            string          `json:"branch,omitempty"`
	Worktree          string          `json:"worktree,omitempty"`
	LastUpdatedAt     string          `json:"lastUpdatedAt,omitempty"`
	GitStatus         string          `json:"gitStatus,omitempty"`
	PendingWorktreeID string          `json:"pendingWorktreeId,omitempty"`
	Budget            *BudgetMetadata `json:"budget,omitempty"`
	BudgetPressure    *BudgetPressure `json:"budgetPressure,omitempty"`
}

type RecordTaskOptions struct {
	LedgerPath          string
	EventsPath          string
	ID                  string
	Title               string
	PackageID           string
	ThreadID            string
	PendingWorktreeID   string
	Worktree            string
	Branch              string
	BaseCommit          string
	Status              string
	StatusProvided      bool
	Evidence            string
	EvidenceNote        string
	MaxRuntimeMinutes   int
	ReviewBudgetMinutes int
	BudgetNote          string
	Note                string
	Allowed             []string
	Forbidden           []string
	Gates               []string
	Constraints         []string
	Authority           []string
	UserInstruction     string
	EvidenceBoundary    string
	PackageSwitchReason string
}

type TaskRecordResult struct {
	Task       Task   `json:"task"`
	LedgerPath string `json:"ledger"`
	EventsPath string `json:"events"`
}

type DispatchResult struct {
	Command       string            `json:"command"`
	EvidenceLabel string            `json:"evidenceLabel"`
	LedgerPath    string            `json:"ledger"`
	EventsPath    string            `json:"events,omitempty"`
	Task          Task              `json:"task"`
	GitWorktree   *GitWorktreeEntry `json:"gitWorktree,omitempty"`
	Summary       string            `json:"summary"`
	Warnings      []string          `json:"warnings,omitempty"`
	NextActions   []string          `json:"nextActions,omitempty"`
}

type ObserveReconciliationReport struct {
	EvidenceLabel string   `json:"evidenceLabel"`
	Status        string   `json:"status"`
	Updated       int      `json:"updated"`
	Actions       []string `json:"actions,omitempty"`
	Warnings      []string `json:"warnings,omitempty"`
}

type GitWorktreeEntry struct {
	Path   string `json:"path"`
	Head   string `json:"head,omitempty"`
	Branch string `json:"branch,omitempty"`
	Bare   bool   `json:"bare,omitempty"`
}

type LocalTaskState struct {
	EvidenceLabel string `json:"evidenceLabel"`
	Lifecycle     string `json:"lifecycle"`
	Setup         string `json:"setup"`
	Worktree      string `json:"worktree"`
	Branch        string `json:"branch"`
	Diff          string `json:"diff"`
	Review        string `json:"review"`
	Cleanup       string `json:"cleanup"`
}

type IntegrationState struct {
	Path              string `json:"path"`
	Dirty             bool   `json:"dirty"`
	StateDirChanges   bool   `json:"stateDirChanges,omitempty"`
	StateDirOnly      bool   `json:"stateDirOnly,omitempty"`
	StateDirStatus    string `json:"stateDirStatus,omitempty"`
	BusinessGitStatus string `json:"businessGitStatus,omitempty"`
	GitStatus         string `json:"gitStatus,omitempty"`
	Error             string `json:"error,omitempty"`
}

type ReviewPressure struct {
	MaxConcurrency   int `json:"maxConcurrency"`
	Active           int `json:"active"`
	PendingSetup     int `json:"pendingSetup"`
	ReviewNeeded     int `json:"reviewNeeded"`
	Stale            int `json:"stale"`
	Blocked          int `json:"blocked"`
	CleanupNeeded    int `json:"cleanupNeeded"`
	AvailableSlots   int `json:"availableSlots"`
	ReviewQueueLimit int `json:"reviewQueueLimit"`
}

type BudgetSummary struct {
	TasksWithBudget           int `json:"tasksWithBudget"`
	TasksMissingBudget        int `json:"tasksMissingBudget"`
	TotalMaxRuntimeMinutes    int `json:"totalMaxRuntimeMinutes,omitempty"`
	TotalReviewBudgetMinutes  int `json:"totalReviewBudgetMinutes,omitempty"`
	RoutineSpecsWithBudget    int `json:"routineSpecsWithBudget,omitempty"`
	RoutineSpecsMissingBudget int `json:"routineSpecsMissingBudget,omitempty"`
}

type BudgetPressure struct {
	Status                 string   `json:"status"`
	EvidenceLabel          string   `json:"evidenceLabel"`
	Warnings               []string `json:"warnings,omitempty"`
	RuntimeElapsedMinutes  int      `json:"runtimeElapsedMinutes,omitempty"`
	RuntimeBudgetMinutes   int      `json:"runtimeBudgetMinutes,omitempty"`
	ReviewElapsedMinutes   int      `json:"reviewElapsedMinutes,omitempty"`
	ReviewBudgetMinutes    int      `json:"reviewBudgetMinutes,omitempty"`
	ReviewTimestampMissing bool     `json:"reviewTimestampMissing,omitempty"`
}

type BudgetPressureSummary struct {
	EvidenceLabel              string   `json:"evidenceLabel"`
	Warnings                   []string `json:"warnings,omitempty"`
	TasksMissingBudget         int      `json:"tasksMissingBudget"`
	TasksNearLimit             int      `json:"tasksNearLimit"`
	TasksExceeded              int      `json:"tasksExceeded"`
	TasksWithUnknownReviewTime int      `json:"tasksWithUnknownReviewTime"`
	RoutineSpecsMissingBudget  int      `json:"routineSpecsMissingBudget,omitempty"`
}

type RuntimeStatusItem struct {
	ID                string         `json:"id"`
	Title             string         `json:"title,omitempty"`
	PackageID         string         `json:"packageId,omitempty"`
	LedgerStatus      string         `json:"ledgerStatus,omitempty"`
	ObservedStatus    string         `json:"observedStatus,omitempty"`
	Signal            string         `json:"signal,omitempty"`
	Branch            string         `json:"branch,omitempty"`
	Worktree          string         `json:"worktree,omitempty"`
	PendingWorktreeID string         `json:"pendingWorktreeId,omitempty"`
	LastUpdatedAt     string         `json:"lastUpdatedAt,omitempty"`
	Action            string         `json:"action,omitempty"`
	Note              string         `json:"note,omitempty"`
	State             LocalTaskState `json:"state"`
}

type RuntimeStatusReport struct {
	EvidenceLabel          string              `json:"evidenceLabel"`
	Summary                string              `json:"summary"`
	RecentWindowHours      int                 `json:"recentWindowHours"`
	MaxConcurrency         int                 `json:"maxConcurrency"`
	UsedDispatchSlots      int                 `json:"usedDispatchSlots"`
	AvailableDispatchSlots int                 `json:"availableDispatchSlots"`
	ActiveWorkers          []RuntimeStatusItem `json:"activeWorkers,omitempty"`
	PendingSetup           []RuntimeStatusItem `json:"pendingSetup,omitempty"`
	DirtyUncommitted       []RuntimeStatusItem `json:"dirtyUncommitted,omitempty"`
	CompletedUnreviewed    []RuntimeStatusItem `json:"completedUnreviewed,omitempty"`
	StaleNeedsInspection   []RuntimeStatusItem `json:"staleNeedsInspection,omitempty"`
	Blockers               []RuntimeStatusItem `json:"blockers,omitempty"`
	CleanupNeeded          []RuntimeStatusItem `json:"cleanupNeeded,omitempty"`
	RecentMergedOrCleaned  []RuntimeStatusItem `json:"recentMergedOrCleaned,omitempty"`
}

type JobSummary struct {
	EvidenceLabel            string            `json:"evidenceLabel"`
	Total                    int               `json:"total"`
	Counts                   map[string]int    `json:"counts"`
	Acceptance               AcceptanceSummary `json:"acceptance"`
	LegacyTerminalUngrouped  int               `json:"legacyTerminalUngrouped,omitempty"`
	UngroupedNonTerminal     int               `json:"ungroupedNonTerminal,omitempty"`
	Rows                     []JobStatusItem   `json:"rows,omitempty"`
	VisibleRows              []JobStatusItem   `json:"visibleRows,omitempty"`
	LegacyTerminalHiddenRows []JobStatusItem   `json:"legacyTerminalHiddenRows,omitempty"`
}

type AcceptanceSummary struct {
	EvidenceLabel      string `json:"evidenceLabel"`
	Accepted           int    `json:"accepted"`
	Rejected           int    `json:"rejected"`
	Abandoned          int    `json:"abandoned"`
	Blocked            int    `json:"blocked"`
	Reviewable         int    `json:"reviewable"`
	InProgress         int    `json:"inProgress"`
	CleanupNeeded      int    `json:"cleanupNeeded"`
	TerminalDecisions  int    `json:"terminalDecisions"`
	AcceptedChangeRate string `json:"acceptedChangeRate,omitempty"`
	Interpretation     string `json:"interpretation"`
}

type PackageSummary struct {
	EvidenceLabel         string              `json:"evidenceLabel"`
	Total                 int                 `json:"total"`
	CurrentLane           *PackageStatusItem  `json:"currentLane,omitempty"`
	HistoricalReviewDebt  []PackageStatusItem `json:"historicalReviewDebt,omitempty"`
	CleanedPackageHistory []PackageStatusItem `json:"cleanedPackageHistory,omitempty"`
	Rows                  []PackageStatusItem `json:"rows,omitempty"`
}

type PackageStatusItem struct {
	ID                  string         `json:"id"`
	Status              string         `json:"status"`
	CloseoutStatus      string         `json:"closeoutStatus,omitempty"`
	CloseoutReason      string         `json:"closeoutReason,omitempty"`
	CloseoutNextAction  string         `json:"closeoutNextAction,omitempty"`
	ProgressLabel       string         `json:"progressLabel,omitempty"`
	ReviewStatus        string         `json:"reviewStatus,omitempty"`
	ReviewRequired      bool           `json:"reviewRequired,omitempty"`
	ReviewDecision      string         `json:"reviewDecision,omitempty"`
	ReviewNextAction    string         `json:"reviewNextAction,omitempty"`
	HumanSummary        string         `json:"humanSummary,omitempty"`
	TaskCount           int            `json:"taskCount"`
	Counts              map[string]int `json:"counts"`
	ActiveTaskIDs       []string       `json:"activeTaskIds,omitempty"`
	ReviewTaskIDs       []string       `json:"reviewTaskIds,omitempty"`
	BlockedTaskIDs      []string       `json:"blockedTaskIds,omitempty"`
	CleanupTaskIDs      []string       `json:"cleanupTaskIds,omitempty"`
	RecentTaskIDs       []string       `json:"recentTaskIds,omitempty"`
	OtherTaskIDs        []string       `json:"otherTaskIds,omitempty"`
	LatestUpdatedAt     string         `json:"latestUpdatedAt,omitempty"`
	NextSuggestedAction string         `json:"nextSuggestedAction,omitempty"`
}

type JobStatusItem struct {
	ID                string `json:"id"`
	Status            string `json:"status"`
	Signal            string `json:"signal,omitempty"`
	Title             string `json:"title,omitempty"`
	PackageID         string `json:"packageId,omitempty"`
	Branch            string `json:"branch,omitempty"`
	Worktree          string `json:"worktree,omitempty"`
	PendingWorktreeID string `json:"pendingWorktreeId,omitempty"`
	LastUpdatedAt     string `json:"lastUpdatedAt,omitempty"`
	Action            string `json:"action,omitempty"`
}

type ProjectMapStatus struct {
	EvidenceLabel     string   `json:"evidenceLabel"`
	Status            string   `json:"status"`
	Path              string   `json:"path,omitempty"`
	CheckedPaths      []string `json:"checkedPaths"`
	RecommendedAction string   `json:"recommendedAction,omitempty"`
}

type ThreadMapStatus struct {
	EvidenceLabel     string   `json:"evidenceLabel"`
	Status            string   `json:"status"`
	Path              string   `json:"path,omitempty"`
	CheckedPaths      []string `json:"checkedPaths"`
	RecommendedAction string   `json:"recommendedAction,omitempty"`
}

type ConceptsStatus struct {
	EvidenceLabel     string   `json:"evidenceLabel"`
	Status            string   `json:"status"`
	Path              string   `json:"path,omitempty"`
	CheckedPaths      []string `json:"checkedPaths"`
	RecommendedAction string   `json:"recommendedAction,omitempty"`
}

type InboxStatus struct {
	EvidenceLabel     string   `json:"evidenceLabel"`
	Status            string   `json:"status"`
	Path              string   `json:"path,omitempty"`
	CheckedPaths      []string `json:"checkedPaths"`
	RecommendedAction string   `json:"recommendedAction,omitempty"`
}

type PreflightReport struct {
	SchemaVersion       int                 `json:"schemaVersion"`
	Command             string              `json:"command"`
	GeneratedAt         string              `json:"generatedAt"`
	Status              string              `json:"status"`
	EvidenceLabel       string              `json:"evidenceLabel"`
	Boundary            string              `json:"boundary"`
	RepoPath            string              `json:"repoPath"`
	LedgerPath          string              `json:"ledgerPath"`
	Summary             string              `json:"summary"`
	Checks              []PreflightCheck    `json:"checks"`
	RecommendedActions  []string            `json:"recommendedActions,omitempty"`
	NeedsHuman          bool                `json:"needsHuman"`
	Evidence            map[string][]string `json:"evidence"`
	NextSuggestedAction string              `json:"nextSuggestedAction"`
}

type PreflightCheck struct {
	Name          string `json:"name"`
	Status        string `json:"status"`
	EvidenceLabel string `json:"evidenceLabel"`
	Detail        string `json:"detail"`
	Action        string `json:"action,omitempty"`
}

type HealthReport struct {
	SchemaVersion       int                    `json:"schemaVersion"`
	Command             string                 `json:"command"`
	GeneratedAt         string                 `json:"generatedAt"`
	Status              string                 `json:"status"`
	EvidenceLabel       string                 `json:"evidenceLabel"`
	Boundary            string                 `json:"boundary"`
	RepoPath            string                 `json:"repoPath"`
	LedgerPath          string                 `json:"ledgerPath"`
	Summary             string                 `json:"summary"`
	Checks              []PreflightCheck       `json:"checks"`
	RecommendedActions  []string               `json:"recommendedActions,omitempty"`
	NextSuggestedAction string                 `json:"nextSuggestedAction"`
	Preflight           *PreflightReport       `json:"preflight,omitempty"`
	Watchdog            *WatchdogStatusReport  `json:"watchdog,omitempty"`
	Dispatch            DispatchRecommendation `json:"dispatchRecommendation"`
	PackageLaneGuard    PackageLaneGuard       `json:"packageLaneGuard"`
	TrustRisk           TrustRiskReport        `json:"trustRisk"`
}

type PackageLaneGuard struct {
	EvidenceLabel       string   `json:"evidenceLabel"`
	Status              string   `json:"status"`
	CurrentPackageID    string   `json:"currentPackageId,omitempty"`
	ActivePackageIDs    []string `json:"activePackageIds,omitempty"`
	RecommendedAction   string   `json:"recommendedAction"`
	Warnings            []string `json:"warnings,omitempty"`
	DoNotDispatchReason string   `json:"doNotDispatchReason,omitempty"`
}

type DispatchRecommendation struct {
	EvidenceLabel    string `json:"evidenceLabel"`
	Recommended      bool   `json:"recommended"`
	Reason           string `json:"reason"`
	NextAction       string `json:"nextAction"`
	AvailableSlots   int    `json:"availableSlots"`
	CapacityOnly     bool   `json:"capacityOnly"`
	CapacityWarning  string `json:"capacityWarning,omitempty"`
	CurrentPackageID string `json:"currentPackageId,omitempty"`
}

type TimelineItem struct {
	At        string `json:"at,omitempty"`
	Kind      string `json:"kind"`
	ID        string `json:"id,omitempty"`
	PackageID string `json:"packageId,omitempty"`
	Status    string `json:"status,omitempty"`
	Title     string `json:"title,omitempty"`
	Note      string `json:"note,omitempty"`
}

type routineBudgetCoverage struct {
	Total               int
	WithMaxRuntime      int
	WithReviewBudget    int
	WithBoth            int
	MissingMaxRuntime   []string
	MissingReviewBudget []string
	WithAnyBudget       int
	WithoutAnyBudget    []string
}

type ObserveSummary struct {
	Ledger                 string                       `json:"ledger"`
	Version                int                          `json:"version"`
	ProjectRoot            string                       `json:"projectRoot"`
	DefaultBranch          string                       `json:"defaultBranch"`
	DispatchMode           string                       `json:"dispatchMode,omitempty"`
	DispatchNote           string                       `json:"dispatchNote,omitempty"`
	Campaign               *CampaignState               `json:"campaign,omitempty"`
	CampaignPause          CampaignPauseDecision        `json:"campaignPause"`
	HeartbeatStatus        *HeartbeatStatus             `json:"heartbeatStatus,omitempty"`
	ObservedAt             string                       `json:"observedAt"`
	OverallStatus          string                       `json:"overallStatus"`
	RecommendedActions     []string                     `json:"recommendedActions"`
	Counts                 map[string]int               `json:"counts"`
	ReviewPressure         ReviewPressure               `json:"reviewPressure"`
	BudgetSummary          BudgetSummary                `json:"budgetSummary"`
	BudgetPressure         BudgetPressureSummary        `json:"budgetPressure"`
	Integration            IntegrationState             `json:"integration"`
	RuntimeStatus          RuntimeStatusReport          `json:"runtimeStatus"`
	TrustRisk              TrustRiskReport              `json:"trustRisk"`
	JobSummary             JobSummary                   `json:"jobSummary"`
	PackageSummary         PackageSummary               `json:"packageSummary"`
	PackageLaneGuard       PackageLaneGuard             `json:"packageLaneGuard"`
	DispatchRecommendation DispatchRecommendation       `json:"dispatchRecommendation"`
	ProjectMap             ProjectMapStatus             `json:"projectMap"`
	ThreadMap              ThreadMapStatus              `json:"threadMap"`
	Concepts               ConceptsStatus               `json:"concepts"`
	Inbox                  InboxStatus                  `json:"inbox"`
	Preflight              *PreflightReport             `json:"preflight,omitempty"`
	Timeline               []TimelineItem               `json:"timeline,omitempty"`
	Observations           []Observation                `json:"observations"`
	Reconciliation         *ObserveReconciliationReport `json:"reconciliation,omitempty"`
	RecentRoutineRuns      []RoutineRun                 `json:"recentRoutineRuns,omitempty"`
}

type TrustRiskReport struct {
	EvidenceLabel      string          `json:"evidenceLabel"`
	Status             string          `json:"status"`
	Summary            string          `json:"summary"`
	Items              []TrustRiskItem `json:"items,omitempty"`
	RecommendedActions []string        `json:"recommendedActions,omitempty"`
}

type TrustRiskItem struct {
	Kind          string `json:"kind"`
	Severity      string `json:"severity"`
	TaskID        string `json:"taskId,omitempty"`
	PackageID     string `json:"packageId,omitempty"`
	Summary       string `json:"summary"`
	EvidenceLabel string `json:"evidenceLabel"`
	NextAction    string `json:"nextAction,omitempty"`
}

type MisalignmentInsightsReport struct {
	SchemaVersion       int                 `json:"schemaVersion"`
	Command             string              `json:"command"`
	GeneratedAt         string              `json:"generatedAt"`
	Status              string              `json:"status"`
	EvidenceLabel       string              `json:"evidenceLabel"`
	Boundary            string              `json:"boundary"`
	RepoPath            string              `json:"repoPath"`
	LedgerPath          string              `json:"ledgerPath"`
	Total               int                 `json:"total"`
	CountsByCategory    map[string]int      `json:"countsByCategory"`
	CountsByStatus      map[string]int      `json:"countsByStatus"`
	Recent              []MisalignmentEvent `json:"recent,omitempty"`
	TrustRisk           TrustRiskReport     `json:"trustRisk"`
	Evidence            map[string][]string `json:"evidence"`
	ActionsTaken        []string            `json:"actionsTaken"`
	NeedsHuman          bool                `json:"needsHuman"`
	BlockedReason       string              `json:"blockedReason,omitempty"`
	NextSuggestedAction string              `json:"nextSuggestedAction"`
}

type HeartbeatStatus struct {
	EvidenceLabel       string `json:"evidenceLabel"`
	Status              string `json:"status"`
	LastHeartbeatAt     string `json:"lastHeartbeatAt,omitempty"`
	CurrentHeartbeatAt  string `json:"currentHeartbeatAt"`
	ExpectedInterval    string `json:"expectedInterval"`
	MissedAfter         string `json:"missedAfter"`
	Gap                 string `json:"gap,omitempty"`
	GapMinutes          int    `json:"gapMinutes,omitempty"`
	EstimatedMissedRuns int    `json:"estimatedMissedRuns,omitempty"`
	Note                string `json:"note"`
}

type WatchdogStatusReport struct {
	EvidenceLabel        string           `json:"evidenceLabel"`
	Repo                 string           `json:"repo"`
	Label                string           `json:"label"`
	LabelSuffix          string           `json:"labelSuffix"`
	PlistPath            string           `json:"plistPath"`
	Installed            bool             `json:"installed"`
	LoadedStatus         string           `json:"loadedStatus"`
	LoadedDetail         string           `json:"loadedDetail,omitempty"`
	StateDir             string           `json:"stateDir"`
	ReportPath           string           `json:"reportPath"`
	ReportExists         bool             `json:"reportExists"`
	SummaryPath          string           `json:"summaryPath"`
	SummaryExists        bool             `json:"summaryExists"`
	StdoutLogPath        string           `json:"stdoutLogPath"`
	StdoutLogExists      bool             `json:"stdoutLogExists"`
	StderrLogPath        string           `json:"stderrLogPath"`
	StderrLogExists      bool             `json:"stderrLogExists"`
	LastStdoutPath       string           `json:"lastStdoutPath"`
	LastStdoutExists     bool             `json:"lastStdoutExists"`
	LastErrorPath        string           `json:"lastErrorPath"`
	LastErrorExists      bool             `json:"lastErrorExists"`
	LastErrorSnippet     string           `json:"lastErrorSnippet,omitempty"`
	LastReportObservedAt string           `json:"lastReportObservedAt,omitempty"`
	HeartbeatStatus      *HeartbeatStatus `json:"heartbeatStatus,omitempty"`
	RecommendedActions   []string         `json:"recommendedActions,omitempty"`
}

type RoutineSpec struct {
	SchemaVersion       int               `json:"schemaVersion"`
	ID                  string            `json:"id"`
	Title               string            `json:"title"`
	Purpose             string            `json:"purpose"`
	Trigger             string            `json:"trigger"`
	Inputs              []string          `json:"inputs"`
	AllowedActions      []string          `json:"allowedActions"`
	ForbiddenActions    []string          `json:"forbiddenActions"`
	Gates               []string          `json:"gates"`
	EvidenceLabels      []string          `json:"evidenceLabels"`
	OutputSchema        RoutineOutputSpec `json:"outputSchema"`
	Escalation          []string          `json:"escalation"`
	MaxRuntimeMinutes   int               `json:"maxRuntimeMinutes,omitempty"`
	ReviewBudgetMinutes int               `json:"reviewBudgetMinutes,omitempty"`
}

type RoutineOutputSpec struct {
	RequiredFields []string          `json:"requiredFields"`
	StatusValues   []string          `json:"statusValues"`
	Evidence       map[string]string `json:"evidence,omitempty"`
}

type RoutineValidationReport struct {
	Directory string                    `json:"directory"`
	CheckedAt string                    `json:"checkedAt"`
	Valid     bool                      `json:"valid"`
	Specs     []RoutineValidationResult `json:"specs"`
	Errors    []string                  `json:"errors,omitempty"`
}

type RoutineValidationResult struct {
	Path   string   `json:"path"`
	ID     string   `json:"id,omitempty"`
	Valid  bool     `json:"valid"`
	Errors []string `json:"errors,omitempty"`
}

type RoutineRun struct {
	At                  string              `json:"at"`
	RoutineID           string              `json:"routineId"`
	TaskID              string              `json:"taskId,omitempty"`
	PackageID           string              `json:"packageId,omitempty"`
	Reviewer            string              `json:"reviewer,omitempty"`
	ReportPath          string              `json:"reportPath,omitempty"`
	Status              string              `json:"status"`
	FindingCounts       ReviewFindingCounts `json:"findingCounts,omitempty"`
	Evidence            map[string][]string `json:"evidence"`
	ActionsTaken        []string            `json:"actionsTaken"`
	NeedsHuman          bool                `json:"needsHuman"`
	BlockedReason       string              `json:"blockedReason,omitempty"`
	NextSuggestedAction string              `json:"nextSuggestedAction"`
}

type RoutineRunReport struct {
	RoutineID           string              `json:"routineId"`
	TaskID              string              `json:"taskId,omitempty"`
	PackageID           string              `json:"packageId,omitempty"`
	Reviewer            string              `json:"reviewer,omitempty"`
	ReportPath          string              `json:"reportPath,omitempty"`
	Status              string              `json:"status"`
	Evidence            map[string][]string `json:"evidence"`
	ActionsTaken        []string            `json:"actionsTaken"`
	NeedsHuman          bool                `json:"needsHuman"`
	BlockedReason       string              `json:"blockedReason,omitempty"`
	NextSuggestedAction string              `json:"nextSuggestedAction"`
}

type RoadmapScoreConfig struct {
	Sources []string `json:"sources"`
}

type RoadmapScoreReport struct {
	SchemaVersion       int                     `json:"schemaVersion"`
	Command             string                  `json:"command"`
	GeneratedAt         string                  `json:"generatedAt"`
	Status              string                  `json:"status"`
	EvidenceLabel       string                  `json:"evidenceLabel"`
	RepoPath            string                  `json:"repoPath"`
	ConfigPath          string                  `json:"configPath,omitempty"`
	LedgerPath          string                  `json:"ledgerPath,omitempty"`
	Sources             []RoadmapScoreSource    `json:"sources"`
	Candidates          []RoadmapScoreCandidate `json:"candidates"`
	Summary             RoadmapScoreSummary     `json:"summary"`
	Evidence            map[string][]string     `json:"evidence"`
	ActionsTaken        []string                `json:"actionsTaken"`
	NeedsHuman          bool                    `json:"needsHuman"`
	BlockedReason       string                  `json:"blockedReason,omitempty"`
	NextSuggestedAction string                  `json:"nextSuggestedAction"`
}

type RoadmapScoreSource struct {
	Path       string `json:"path"`
	Status     string `json:"status"`
	Candidates int    `json:"candidates,omitempty"`
	Error      string `json:"error,omitempty"`
}

type RoadmapScoreCandidate struct {
	Title                   string   `json:"title"`
	Source                  string   `json:"source"`
	Line                    int      `json:"line"`
	EvidenceSnippet         string   `json:"evidenceSnippet"`
	Classification          string   `json:"classification"`
	Score                   int      `json:"score"`
	SuggestedAction         string   `json:"suggestedAction"`
	WriteSetHints           []string `json:"writeSetHints,omitempty"`
	SharedResourceHints     []string `json:"sharedResourceHints,omitempty"`
	CommonRiskHints         []string `json:"commonRiskHints,omitempty"`
	ExternalDependencyHints []string `json:"externalDependencyHints,omitempty"`
	RiskHints               []string `json:"riskHints,omitempty"`
	LedgerMatch             string   `json:"ledgerMatch,omitempty"`
}

type RoadmapScoreSummary struct {
	TotalCandidates int            `json:"totalCandidates"`
	ByClass         map[string]int `json:"byClass"`
	TopAction       string         `json:"topAction,omitempty"`
}

type MergeReadinessPack struct {
	SchemaVersion        int                       `json:"schemaVersion"`
	Command              string                    `json:"command"`
	GeneratedAt          string                    `json:"generatedAt"`
	Status               string                    `json:"status"`
	EvidenceLabel        string                    `json:"evidenceLabel"`
	Boundary             string                    `json:"boundary"`
	LedgerPath           string                    `json:"ledgerPath"`
	RepoPath             string                    `json:"repoPath"`
	Task                 MergeReadinessTaskSummary `json:"task"`
	ObservedStatus       string                    `json:"observedStatus,omitempty"`
	GitStatus            CommandResult             `json:"gitStatus"`
	CommitCountAfterBase *int                      `json:"commitCountAfterBase,omitempty"`
	DiffNameStatus       []NameStatusEntry         `json:"diffNameStatus,omitempty"`
	ChangedPaths         []string                  `json:"changedPaths,omitempty"`
	PathCheck            MergeReadinessPathCheck   `json:"pathCheck"`
	DiffCheck            CommandResult             `json:"diffCheck"`
	Signals              MergeReadinessSignals     `json:"signals"`
	RecordedGates        []string                  `json:"recordedGates,omitempty"`
	SuggestedGates       []string                  `json:"suggestedGates,omitempty"`
	NeedsHuman           bool                      `json:"needsHuman"`
	ResidualRisks        []string                  `json:"residualRisks,omitempty"`
	Evidence             map[string][]string       `json:"evidence"`
	ActionsTaken         []string                  `json:"actionsTaken"`
	BlockedReason        string                    `json:"blockedReason,omitempty"`
	NextSuggestedAction  string                    `json:"nextSuggestedAction"`
	AuthorizationMatrix  []AuthorizationCheck      `json:"authorizationMatrix"`
	LiveProofGate        LiveProofGate             `json:"liveProofGate"`
	ClaimVerification    ClaimVerificationReport   `json:"claimVerification"`
	AcceptanceReport     AcceptanceReport          `json:"acceptanceReport"`
}

type MergeReadinessTaskSummary struct {
	ID                string `json:"id"`
	Title             string `json:"title,omitempty"`
	Status            string `json:"status"`
	ThreadID          string `json:"threadId,omitempty"`
	PendingWorktreeID string `json:"pendingWorktreeId,omitempty"`
	Worktree          string `json:"worktree,omitempty"`
	Branch            string `json:"branch,omitempty"`
	ActualBranch      string `json:"actualBranch,omitempty"`
	BaseCommit        string `json:"baseCommit,omitempty"`
}

type CommandResult struct {
	Command string `json:"command"`
	Status  string `json:"status"`
	Output  string `json:"output,omitempty"`
}

type NameStatusEntry struct {
	Status string   `json:"status"`
	Paths  []string `json:"paths"`
}

type MergeReadinessPathCheck struct {
	Status            string   `json:"status"`
	AllowedPatterns   []string `json:"allowedPatterns,omitempty"`
	ForbiddenPatterns []string `json:"forbiddenPatterns,omitempty"`
	AllowedMatches    []string `json:"allowedMatches,omitempty"`
	ForbiddenMatches  []string `json:"forbiddenMatches,omitempty"`
	OutsideAllowed    []string `json:"outsideAllowed,omitempty"`
	ForbiddenHits     []string `json:"forbiddenHits,omitempty"`
	Summary           string   `json:"summary"`
}

type MergeReadinessSignals struct {
	ReviewDocs    []string `json:"reviewDocs,omitempty"`
	Artifacts     []string `json:"artifacts,omitempty"`
	SelfReview    []string `json:"selfReview,omitempty"`
	EvidenceLabel []string `json:"evidenceLabel,omitempty"`
	DocsDrift     []string `json:"docsDrift,omitempty"`
	Missing       []string `json:"missing,omitempty"`
}

type ClaimVerificationReport struct {
	EvidenceLabel   string       `json:"evidenceLabel"`
	Status          string       `json:"status"`
	Summary         string       `json:"summary"`
	Checks          []ClaimCheck `json:"checks,omitempty"`
	MissingEvidence []string     `json:"missingEvidence,omitempty"`
}

type ClaimCheck struct {
	Claim            string   `json:"claim"`
	Status           string   `json:"status"`
	RequiredEvidence string   `json:"requiredEvidence,omitempty"`
	Evidence         []string `json:"evidence,omitempty"`
	MissingEvidence  []string `json:"missingEvidence,omitempty"`
}

type ConsultationRequestPack struct {
	SchemaVersion             int                           `json:"schemaVersion"`
	Command                   string                        `json:"command"`
	GeneratedAt               string                        `json:"generatedAt"`
	Status                    string                        `json:"status"`
	EvidenceLabel             string                        `json:"evidenceLabel"`
	Boundary                  string                        `json:"boundary"`
	LedgerPath                string                        `json:"ledgerPath"`
	RepoPath                  string                        `json:"repoPath"`
	Task                      ConsultationTaskSummary       `json:"task"`
	ObservedStatus            string                        `json:"observedStatus,omitempty"`
	Blocker                   string                        `json:"blocker,omitempty"`
	BlockedReason             string                        `json:"blockedReason,omitempty"`
	AttemptedPaths            []ConsultationAttempt         `json:"attemptedPaths,omitempty"`
	RecordedGates             []string                      `json:"recordedGates,omitempty"`
	EvidenceLabels            []string                      `json:"evidenceLabels"`
	RequiredHumanInput        []ConsultationHumanInput      `json:"requiredHumanInput"`
	DecisionOptions           []ConsultationDecisionOption  `json:"decisionOptions"`
	NextSafeAction            string                        `json:"nextSafeAction"`
	BranchWorktreeDisposition ConsultationBranchDisposition `json:"branchWorktreeDisposition"`
	NeedsHuman                bool                          `json:"needsHuman"`
	ResidualRisks             []string                      `json:"residualRisks,omitempty"`
	Evidence                  map[string][]string           `json:"evidence"`
	ActionsTaken              []string                      `json:"actionsTaken"`
	NextSuggestedAction       string                        `json:"nextSuggestedAction"`
	OwnerDecisionBrief        OwnerDecisionBrief            `json:"ownerDecisionBrief"`
	AuthorizationMatrix       []AuthorizationCheck          `json:"authorizationMatrix"`
	LiveProofGate             LiveProofGate                 `json:"liveProofGate"`
}

type OwnerDecisionBrief struct {
	Title           string                       `json:"title"`
	WhyNeededNow    string                       `json:"whyNeededNow"`
	WhatChanges     string                       `json:"whatChanges"`
	CompletedProof  []string                     `json:"completedProof,omitempty"`
	Tradeoffs       []string                     `json:"tradeoffs,omitempty"`
	Recommendation  string                       `json:"recommendation"`
	Choices         []ConsultationDecisionOption `json:"choices,omitempty"`
	ResidualRisks   []string                     `json:"residualRisks,omitempty"`
	MissingEvidence []string                     `json:"missingEvidence,omitempty"`
}

type AuthorizationCheck struct {
	Action string `json:"action"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type LiveProofGate struct {
	Status          string   `json:"status"`
	Required        bool     `json:"required"`
	WaiverRequired  bool     `json:"waiverRequired"`
	Evidence        []string `json:"evidence,omitempty"`
	MissingEvidence []string `json:"missingEvidence,omitempty"`
	Boundary        string   `json:"boundary"`
}

type AcceptanceReport struct {
	Decision            string                  `json:"decision"`
	Why                 []string                `json:"why"`
	EvidenceReviewed    []string                `json:"evidenceReviewed"`
	GatesReviewed       []string                `json:"gatesReviewed,omitempty"`
	AuthorizationMatrix []AuthorizationCheck    `json:"authorizationMatrix"`
	LiveProofGate       LiveProofGate           `json:"liveProofGate"`
	ClaimVerification   ClaimVerificationReport `json:"claimVerification"`
	ResidualRisks       []string                `json:"residualRisks,omitempty"`
	NextAction          string                  `json:"nextAction"`
}

type PackageAcceptanceReport struct {
	SchemaVersion       int                         `json:"schemaVersion"`
	Command             string                      `json:"command"`
	GeneratedAt         string                      `json:"generatedAt"`
	Status              string                      `json:"status"`
	EvidenceLabel       string                      `json:"evidenceLabel"`
	Boundary            string                      `json:"boundary"`
	PackageID           string                      `json:"packageId"`
	LedgerPath          string                      `json:"ledgerPath"`
	RepoPath            string                      `json:"repoPath"`
	Tasks               []MergeReadinessTaskSummary `json:"tasks,omitempty"`
	TaskReports         []AcceptanceReport          `json:"taskReports,omitempty"`
	ExternalReviewRuns  []RoutineRun                `json:"externalReviewRuns,omitempty"`
	Decision            string                      `json:"decision"`
	Why                 []string                    `json:"why"`
	EvidenceReviewed    []string                    `json:"evidenceReviewed"`
	GatesReviewed       []string                    `json:"gatesReviewed,omitempty"`
	AuthorizationMatrix []AuthorizationCheck        `json:"authorizationMatrix"`
	LiveProofGate       LiveProofGate               `json:"liveProofGate"`
	ClaimVerification   ClaimVerificationReport     `json:"claimVerification"`
	FindingTracker      ReviewFindingTracker        `json:"findingTracker"`
	IntegrationGate     IntegrationGateReport       `json:"integrationGate"`
	ResidualRisks       []string                    `json:"residualRisks,omitempty"`
	NeedsHuman          bool                        `json:"needsHuman"`
	BlockedReason       string                      `json:"blockedReason,omitempty"`
	NextAction          string                      `json:"nextAction"`
	Evidence            map[string][]string         `json:"evidence"`
	ActionsTaken        []string                    `json:"actionsTaken"`
}

type ReviewFindingCounts struct {
	P0    int `json:"p0,omitempty"`
	P1    int `json:"p1,omitempty"`
	P2    int `json:"p2,omitempty"`
	P3    int `json:"p3,omitempty"`
	Other int `json:"other,omitempty"`
}

type ReviewFindingTracker struct {
	Status      string              `json:"status"`
	Summary     string              `json:"summary"`
	Counts      ReviewFindingCounts `json:"counts"`
	AgingPolicy string              `json:"agingPolicy"`
	Actions     []string            `json:"actions,omitempty"`
}

type IntegrationGateReport struct {
	Status          string   `json:"status"`
	Summary         string   `json:"summary"`
	DetectedGates   []string `json:"detectedGates,omitempty"`
	MissingEvidence []string `json:"missingEvidence,omitempty"`
}

type PackageCloseoutReport struct {
	SchemaVersion       int                     `json:"schemaVersion"`
	Command             string                  `json:"command"`
	GeneratedAt         string                  `json:"generatedAt"`
	Status              string                  `json:"status"`
	EvidenceLabel       string                  `json:"evidenceLabel"`
	Boundary            string                  `json:"boundary"`
	PackageID           string                  `json:"packageId"`
	LedgerPath          string                  `json:"ledgerPath"`
	RepoPath            string                  `json:"repoPath"`
	Package             *PackageStatusItem      `json:"package,omitempty"`
	Acceptance          PackageAcceptanceReport `json:"acceptance"`
	CloseoutDecision    string                  `json:"closeoutDecision"`
	ReviewStatus        string                  `json:"reviewStatus,omitempty"`
	NextSuggestedAction string                  `json:"nextSuggestedAction"`
	NeedsHuman          bool                    `json:"needsHuman"`
	BlockedReason       string                  `json:"blockedReason,omitempty"`
	Evidence            map[string][]string     `json:"evidence"`
	ActionsTaken        []string                `json:"actionsTaken"`
}

type PackageSpecReport struct {
	SchemaVersion       int                 `json:"schemaVersion"`
	Command             string              `json:"command"`
	GeneratedAt         string              `json:"generatedAt"`
	Status              string              `json:"status"`
	EvidenceLabel       string              `json:"evidenceLabel"`
	Boundary            string              `json:"boundary"`
	PackageID           string              `json:"packageId"`
	LedgerPath          string              `json:"ledgerPath"`
	RepoPath            string              `json:"repoPath"`
	SpecPath            string              `json:"specPath,omitempty"`
	Template            string              `json:"template,omitempty"`
	RequiredSections    []string            `json:"requiredSections"`
	MissingSections     []string            `json:"missingSections,omitempty"`
	NextSuggestedAction string              `json:"nextSuggestedAction"`
	NeedsHuman          bool                `json:"needsHuman"`
	Evidence            map[string][]string `json:"evidence"`
	ActionsTaken        []string            `json:"actionsTaken"`
}

type PackageEvaluationReport struct {
	SchemaVersion       int                    `json:"schemaVersion"`
	Command             string                 `json:"command"`
	GeneratedAt         string                 `json:"generatedAt"`
	Status              string                 `json:"status"`
	EvidenceLabel       string                 `json:"evidenceLabel"`
	Boundary            string                 `json:"boundary"`
	PackageID           string                 `json:"packageId"`
	LedgerPath          string                 `json:"ledgerPath"`
	RepoPath            string                 `json:"repoPath"`
	Matrix              []EvaluationMatrixItem `json:"matrix"`
	MissingRequired     []string               `json:"missingRequired,omitempty"`
	LoopControl         LoopControlReport      `json:"loopControl"`
	NextSuggestedAction string                 `json:"nextSuggestedAction"`
	NeedsHuman          bool                   `json:"needsHuman"`
	Evidence            map[string][]string    `json:"evidence"`
	ActionsTaken        []string               `json:"actionsTaken"`
}

type LoopControlReport struct {
	EvidenceLabel       string   `json:"evidenceLabel"`
	Decision            string   `json:"decision"`
	ContinueRecommended bool     `json:"continueRecommended"`
	Rationale           []string `json:"rationale,omitempty"`
	StopConditions      []string `json:"stopConditions,omitempty"`
	NextAction          string   `json:"nextAction"`
}

type EvaluationMatrixItem struct {
	Layer         string `json:"layer"`
	Status        string `json:"status"`
	EvidenceLabel string `json:"evidenceLabel"`
	Required      bool   `json:"required"`
	Source        string `json:"source,omitempty"`
	Details       string `json:"details,omitempty"`
	NextAction    string `json:"nextAction,omitempty"`
}

type PackageReconcileReport struct {
	SchemaVersion       int                     `json:"schemaVersion"`
	Command             string                  `json:"command"`
	GeneratedAt         string                  `json:"generatedAt"`
	Status              string                  `json:"status"`
	EvidenceLabel       string                  `json:"evidenceLabel"`
	Boundary            string                  `json:"boundary"`
	PackageID           string                  `json:"packageId"`
	LedgerPath          string                  `json:"ledgerPath"`
	RepoPath            string                  `json:"repoPath"`
	DesiredState        map[string]string       `json:"desiredState"`
	ObservedState       map[string]string       `json:"observedState"`
	Diff                []string                `json:"diff,omitempty"`
	DispatchAllowed     bool                    `json:"dispatchAllowed"`
	DispatchReason      string                  `json:"dispatchReason"`
	Spec                PackageSpecReport       `json:"spec"`
	Evaluation          PackageEvaluationReport `json:"evaluation"`
	Closeout            PackageCloseoutReport   `json:"closeout"`
	NextSuggestedAction string                  `json:"nextSuggestedAction"`
	NeedsHuman          bool                    `json:"needsHuman"`
	Evidence            map[string][]string     `json:"evidence"`
	ActionsTaken        []string                `json:"actionsTaken"`
}

type ReviewPack struct {
	SchemaVersion       int                         `json:"schemaVersion"`
	Command             string                      `json:"command"`
	GeneratedAt         string                      `json:"generatedAt"`
	Status              string                      `json:"status"`
	EvidenceLabel       string                      `json:"evidenceLabel"`
	Boundary            string                      `json:"boundary"`
	PackageID           string                      `json:"packageId"`
	LedgerPath          string                      `json:"ledgerPath"`
	RepoPath            string                      `json:"repoPath"`
	OutputDir           string                      `json:"outputDir,omitempty"`
	Tasks               []MergeReadinessTaskSummary `json:"tasks"`
	ChangedPaths        []string                    `json:"changedPaths,omitempty"`
	RecordedGates       []string                    `json:"recordedGates,omitempty"`
	SuggestedGates      []string                    `json:"suggestedGates,omitempty"`
	TaskPacks           []MergeReadinessPack        `json:"taskPacks,omitempty"`
	ReviewerPromptPath  string                      `json:"reviewerPromptPath,omitempty"`
	ReviewMaterialPaths []string                    `json:"reviewMaterialPaths,omitempty"`
	NeedsHuman          bool                        `json:"needsHuman"`
	ResidualRisks       []string                    `json:"residualRisks,omitempty"`
	Evidence            map[string][]string         `json:"evidence"`
	ActionsTaken        []string                    `json:"actionsTaken"`
	BlockedReason       string                      `json:"blockedReason,omitempty"`
	NextSuggestedAction string                      `json:"nextSuggestedAction"`
	AuthorizationMatrix []AuthorizationCheck        `json:"authorizationMatrix"`
	LiveProofGate       LiveProofGate               `json:"liveProofGate"`
}

type ExternalReviewReport struct {
	SchemaVersion       int                  `json:"schemaVersion"`
	Command             string               `json:"command"`
	GeneratedAt         string               `json:"generatedAt"`
	Status              string               `json:"status"`
	EvidenceLabel       string               `json:"evidenceLabel"`
	Boundary            string               `json:"boundary"`
	PackageID           string               `json:"packageId"`
	TaskIDs             []string             `json:"taskIds,omitempty"`
	Reviewer            string               `json:"reviewer"`
	ReviewPackPath      string               `json:"reviewPackPath,omitempty"`
	ReviewerPromptPath  string               `json:"reviewerPromptPath,omitempty"`
	ReportPath          string               `json:"reportPath,omitempty"`
	OutputPath          string               `json:"outputPath,omitempty"`
	RunnerCommand       []string             `json:"runnerCommand,omitempty"`
	RunnerOutput        string               `json:"runnerOutput,omitempty"`
	TimeoutMinutes      int                  `json:"timeoutMinutes,omitempty"`
	TimeoutSeconds      int                  `json:"timeoutSeconds,omitempty"`
	FindingCounts       ReviewFindingCounts  `json:"findingCounts,omitempty"`
	NeedsHuman          bool                 `json:"needsHuman"`
	ResidualRisks       []string             `json:"residualRisks,omitempty"`
	Evidence            map[string][]string  `json:"evidence"`
	ActionsTaken        []string             `json:"actionsTaken"`
	BlockedReason       string               `json:"blockedReason,omitempty"`
	NextSuggestedAction string               `json:"nextSuggestedAction"`
	AuthorizationMatrix []AuthorizationCheck `json:"authorizationMatrix"`
}

type ReviewPolicy struct {
	ReviewPolicyVersion int                             `json:"reviewPolicyVersion"`
	DefaultMode         string                          `json:"defaultMode"`
	PrimaryReviewer     string                          `json:"primaryReviewer"`
	SecondaryReviewer   string                          `json:"secondaryReviewer"`
	FallbackReviewers   []string                        `json:"fallbackReviewers,omitempty"`
	ManualReviewers     []string                        `json:"manualReviewers,omitempty"`
	Trigger             ReviewPolicyTrigger             `json:"trigger"`
	Decision            ReviewPolicyDecision            `json:"decision"`
	Reviewers           map[string]ReviewPolicyReviewer `json:"reviewers"`
}

type ReviewPolicyTrigger struct {
	MinTasksInPackage    int      `json:"minTasksInPackage"`
	MaxTasksBeforeReview int      `json:"maxTasksBeforeReview"`
	RequireForRisk       []string `json:"requireForRisk,omitempty"`
}

type ReviewPolicyDecision struct {
	LowRisk                string `json:"lowRisk"`
	MediumRisk             string `json:"mediumRisk"`
	HighRisk               string `json:"highRisk"`
	ExternalReviewEvidence string `json:"externalReviewEvidence"`
}

type ReviewPolicyReviewer struct {
	Enabled        bool     `json:"enabled"`
	TimeoutMinutes int      `json:"timeoutMinutes,omitempty"`
	Tools          []string `json:"tools,omitempty"`
	PermissionMode string   `json:"permissionMode,omitempty"`
	MaxBudgetUSD   float64  `json:"maxBudgetUsd,omitempty"`
	Note           string   `json:"note,omitempty"`
	ManualOnly     bool     `json:"manualOnly,omitempty"`
	Command        string   `json:"command,omitempty"`
}

type ReviewPolicyReport struct {
	SchemaVersion        int                            `json:"schemaVersion"`
	Command              string                         `json:"command"`
	GeneratedAt          string                         `json:"generatedAt"`
	Status               string                         `json:"status"`
	EvidenceLabel        string                         `json:"evidenceLabel"`
	Boundary             string                         `json:"boundary"`
	RepoPath             string                         `json:"repoPath"`
	ConfigPath           string                         `json:"configPath,omitempty"`
	PackageID            string                         `json:"packageId,omitempty"`
	Risk                 string                         `json:"risk,omitempty"`
	TaskCount            int                            `json:"taskCount,omitempty"`
	Policy               ReviewPolicy                   `json:"policy"`
	ReviewRequired       bool                           `json:"reviewRequired"`
	ReviewDecision       string                         `json:"reviewDecision"`
	RecommendedReviewers []ReviewPolicyReviewerDecision `json:"recommendedReviewers,omitempty"`
	ReviewerAvailability []ReviewPolicyReviewerStatus   `json:"reviewerAvailability,omitempty"`
	MissingReviewers     []string                       `json:"missingReviewers,omitempty"`
	ManualReviewers      []string                       `json:"manualReviewers,omitempty"`
	Evidence             map[string][]string            `json:"evidence"`
	ActionsTaken         []string                       `json:"actionsTaken"`
	NeedsHuman           bool                           `json:"needsHuman"`
	BlockedReason        string                         `json:"blockedReason,omitempty"`
	NextSuggestedAction  string                         `json:"nextSuggestedAction"`
}

type ReviewPolicyReviewerDecision struct {
	Name           string `json:"name"`
	Role           string `json:"role"`
	Status         string `json:"status"`
	Reason         string `json:"reason"`
	TimeoutMinutes int    `json:"timeoutMinutes,omitempty"`
	EvidenceLabel  string `json:"evidenceLabel"`
}

type ReviewPolicyReviewerStatus struct {
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Available bool   `json:"available"`
	Command   string `json:"command,omitempty"`
	Path      string `json:"path,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type ConsultationTaskSummary struct {
	ID                string `json:"id"`
	Title             string `json:"title,omitempty"`
	Status            string `json:"status"`
	ThreadID          string `json:"threadId,omitempty"`
	PendingWorktreeID string `json:"pendingWorktreeId,omitempty"`
	Worktree          string `json:"worktree,omitempty"`
	Branch            string `json:"branch,omitempty"`
	BaseCommit        string `json:"baseCommit,omitempty"`
}

type ConsultationAttempt struct {
	At           string `json:"at,omitempty"`
	Type         string `json:"type,omitempty"`
	Status       string `json:"status,omitempty"`
	Note         string `json:"note,omitempty"`
	Evidence     string `json:"evidence,omitempty"`
	EvidenceType string `json:"evidenceType,omitempty"`
}

type ConsultationHumanInput struct {
	Kind     string `json:"kind"`
	Request  string `json:"request"`
	Reason   string `json:"reason,omitempty"`
	Required bool   `json:"required"`
}

type ConsultationDecisionOption struct {
	Option   string `json:"option"`
	Tradeoff string `json:"tradeoff"`
}

type ConsultationBranchDisposition struct {
	Recommendation string `json:"recommendation"`
	Reason         string `json:"reason"`
	Branch         string `json:"branch,omitempty"`
	Worktree       string `json:"worktree,omitempty"`
}
