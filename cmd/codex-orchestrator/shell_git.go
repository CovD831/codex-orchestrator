package main

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

func defaultBranch(repo string) string {
	if branch, err := gitOutput(repo, "branch", "--show-current"); err == nil && strings.TrimSpace(branch) != "" {
		return strings.TrimSpace(branch)
	}
	if ref, err := gitOutput(repo, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil && strings.Contains(ref, "/") {
		parts := strings.SplitN(strings.TrimSpace(ref), "/", 2)
		return parts[1]
	}
	return "main"
}

func headCommit(repo string) string {
	if repo == "" {
		repo = "."
	}
	if commit, err := gitOutput(expandPath(repo), "rev-parse", "HEAD"); err == nil {
		return strings.TrimSpace(commit)
	}
	return ""
}

func eventsPathForLedger(ledgerPath string) string {
	return filepath.Join(filepath.Dir(expandPath(ledgerPath)), "events.jsonl")
}

// gitOutput keeps path output human-readable for review/status checks, including
// non-ASCII repo paths that would otherwise be quoted by Git.
func gitOutput(cwd string, args ...string) (string, error) {
	gitArgs := append([]string{"-c", "core.quotePath=false"}, args...)
	cmd := exec.Command("git", gitArgs...)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s", strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func shellOutput(cwd string, timeout time.Duration, command string) (string, error) {
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	shell, args := shellCommand(command)
	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	output := strings.TrimSpace(string(out))
	if ctx.Err() == context.DeadlineExceeded {
		return output, fmt.Errorf("command timed out after %s", timeout)
	}
	if err != nil {
		return output, err
	}
	return output, nil
}

func shellCommand(command string) (string, []string) {
	if runtime.GOOS == "windows" {
		shell := os.Getenv("COMSPEC")
		if shell == "" {
			shell = "cmd"
		}
		return shell, []string{"/C", command}
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	return shell, []string{"-c", command}
}

func commandOutput(cwd string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	output := strings.TrimSpace(string(out))
	if err != nil {
		if output == "" {
			return "", err
		}
		return "", fmt.Errorf("%s", output)
	}
	return output, nil
}

func currentBranch(statusOutput string) string {
	lines := strings.Split(statusOutput, "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "## ") {
		return ""
	}
	branch := strings.TrimSpace(strings.TrimPrefix(lines[0], "## "))
	branch = strings.SplitN(branch, "...", 2)[0]
	if branch == "HEAD (no branch)" {
		return ""
	}
	return branch
}

func defaultReleaseVerifierAssets() []string {
	return []string{
		"codex-orchestrator_darwin_amd64",
		"codex-orchestrator_darwin_amd64.tar.gz",
		"codex-orchestrator_darwin_arm64",
		"codex-orchestrator_darwin_arm64.tar.gz",
		"codex-orchestrator_linux_amd64",
		"codex-orchestrator_linux_amd64.tar.gz",
		"codex-orchestrator_linux_arm64",
		"codex-orchestrator_linux_arm64.tar.gz",
		"codex-orchestrator_windows_amd64.exe",
		"codex-orchestrator_windows_amd64.exe.zip",
	}
}

func isPrereleaseTag(tag string) bool {
	return strings.Contains(tag, "-alpha") || strings.Contains(tag, "-beta") || strings.Contains(tag, "-rc")
}

func releaseAssetNames(assets []githubReleaseAsset) []string {
	names := make([]string, 0, len(assets))
	for _, asset := range assets {
		if strings.TrimSpace(asset.Name) != "" {
			names = append(names, asset.Name)
		}
	}
	sort.Strings(names)
	return names
}

func missingStrings(expected []string, actual []string) []string {
	actualSet := map[string]bool{}
	for _, value := range actual {
		actualSet[value] = true
	}
	var missing []string
	for _, value := range expected {
		if !actualSet[value] {
			missing = append(missing, value)
		}
	}
	return missing
}

func formatStringList(values []string) string {
	if len(values) == 0 {
		return "(none)"
	}
	return strings.Join(values, ", ")
}

func isNotFoundError(value string) bool {
	lower := strings.ToLower(value)
	return strings.Contains(lower, "not found") || strings.Contains(lower, "release not found") || strings.Contains(lower, "could not resolve to a release")
}

func isGitRepositoryError(value string) bool {
	lower := strings.ToLower(value)
	return strings.Contains(lower, "not a git repository") || strings.Contains(lower, "not a git repo")
}

func containsString(values []string, needle string) bool {
	for _, value := range values {
		if value == needle {
			return true
		}
	}
	return false
}

func hasDirtyChanges(statusOutput string) bool {
	for _, line := range strings.Split(statusOutput, "\n") {
		if line != "" && !strings.HasPrefix(line, "## ") {
			return true
		}
	}
	return false
}

func hasDirtyChangesIgnoringStateDir(statusOutput string) bool {
	for _, line := range strings.Split(statusOutput, "\n") {
		if line == "" || strings.HasPrefix(line, "## ") {
			continue
		}
		if isStateDirStatusLine(line) {
			continue
		}
		return true
	}
	return false
}

func stateDirStatusLines(statusOutput string) []string {
	lines := []string{}
	for _, line := range strings.Split(statusOutput, "\n") {
		if isStateDirStatusLine(line) {
			lines = append(lines, line)
		}
	}
	return lines
}

func businessStatusLines(statusOutput string) []string {
	lines := []string{}
	for _, line := range strings.Split(statusOutput, "\n") {
		if line == "" || strings.HasPrefix(line, "## ") || isStateDirStatusLine(line) {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}

func isStateDirStatusLine(line string) bool {
	if strings.HasPrefix(line, "?? "+defaultStateDir+"/") || strings.HasPrefix(line, "?? "+defaultStateDir) {
		return true
	}
	return strings.Contains(line, " "+defaultStateDir+"/")
}

func hasCommitsAfterBase(worktree string, baseCommit string) (bool, bool) {
	if baseCommit == "" || allZeros(baseCommit) {
		return false, false
	}
	out, err := gitOutput(worktree, "rev-list", "--count", baseCommit+"..HEAD")
	if err != nil {
		return false, false
	}
	return strings.TrimSpace(out) != "0", true
}

func allZeros(value string) bool {
	for _, ch := range value {
		if ch != '0' {
			return false
		}
	}
	return value != ""
}

func fileExists(path string) bool {
	_, err := os.Stat(expandPath(path))
	return err == nil
}

func defaultWatchdogLabelSuffix(repo string) string {
	repoName := sanitizeWatchdogComponent(filepath.Base(repo))
	hash := "unknown"
	cmd := exec.Command("cksum")
	cmd.Stdin = strings.NewReader(repo)
	if out, err := cmd.Output(); err == nil {
		fields := strings.Fields(string(out))
		if len(fields) > 0 {
			hash = fields[0]
		}
	} else {
		hash = strconv.FormatUint(uint64(crc32.ChecksumIEEE([]byte(repo))), 10)
	}
	return repoName + "-" + hash
}

func sanitizeWatchdogComponent(value string) string {
	var b strings.Builder
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	result := b.String()
	if result == "" {
		return "repo"
	}
	return result
}

func watchdogPlistPath(label string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "~"
	}
	return filepath.Join(home, "Library", "LaunchAgents", label+".plist")
}

func findWatchdogPlistForRepo(repo string) (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	matches, err := filepath.Glob(filepath.Join(home, "Library", "LaunchAgents", "com.indiekitai.codex-orchestrator.watchdog.*.plist"))
	if err != nil {
		return "", false
	}
	needle := xmlEscape(repo)
	for _, path := range matches {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		text := string(data)
		if plistRepoMatches(text, repo) || plistRepoMatches(text, needle) {
			return path, true
		}
	}
	return "", false
}

func plistRepoMatches(plistText string, repo string) bool {
	repoKey := "<key>REPO</key>"
	keyIndex := strings.Index(plistText, repoKey)
	if keyIndex < 0 {
		return false
	}
	afterKey := plistText[keyIndex+len(repoKey):]
	startTag := "<string>"
	endTag := "</string>"
	start := strings.Index(afterKey, startTag)
	if start < 0 {
		return false
	}
	afterStart := afterKey[start+len(startTag):]
	end := strings.Index(afterStart, endTag)
	if end < 0 {
		return false
	}
	return strings.TrimSpace(afterStart[:end]) == repo
}

func xmlEscape(value string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return replacer.Replace(value)
}

func inspectLaunchAgentLoaded(label string) (string, string) {
	if runtime.GOOS != "darwin" {
		return "unsupported", "launchctl status is only available on macOS."
	}
	if _, err := exec.LookPath("launchctl"); err != nil {
		return "unknown", "launchctl was not found."
	}
	target := fmt.Sprintf("gui/%d/%s", os.Getuid(), label)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "launchctl", "print", target)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return "unknown", "launchctl print timed out."
	}
	detail := strings.TrimSpace(string(out))
	if err != nil {
		if detail == "" {
			detail = err.Error()
		}
		return "not-loaded", truncateForStatus(detail, 240)
	}
	return "loaded", ""
}

func readWatchdogHeartbeatReport(path string) (string, *HeartbeatStatus, error) {
	data, err := os.ReadFile(expandPath(path))
	if err != nil {
		return "", nil, err
	}
	var summary ObserveSummary
	if err := json.Unmarshal(data, &summary); err == nil {
		return summary.ObservedAt, summary.HeartbeatStatus, nil
	}
	var partial struct {
		ObservedAt      string           `json:"observedAt"`
		HeartbeatStatus *HeartbeatStatus `json:"heartbeatStatus"`
	}
	if err := json.Unmarshal(data, &partial); err != nil {
		return "", nil, err
	}
	return partial.ObservedAt, partial.HeartbeatStatus, nil
}

func readSmallSnippet(path string, limit int) string {
	data, err := os.ReadFile(expandPath(path))
	if err != nil {
		return ""
	}
	return truncateForStatus(strings.TrimSpace(string(data)), limit)
}

func truncateForStatus(value string, limit int) string {
	value = strings.TrimSpace(value)
	if limit <= 0 || len(value) <= limit {
		return value
	}
	if limit <= 3 {
		return value[:limit]
	}
	return value[:limit-3] + "..."
}

func shellQuote(value string) string {
	if value == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func expandPath(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

func nowISO() string {
	return time.Now().Format(time.RFC3339)
}
