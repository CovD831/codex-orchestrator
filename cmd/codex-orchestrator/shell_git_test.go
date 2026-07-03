package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestShellCommandUsesNonLoginShell(t *testing.T) {
	shell, args := shellCommand("echo ok")
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(filepath.Base(shell), "cmd") && !strings.EqualFold(filepath.Base(shell), "cmd.exe") {
			t.Fatalf("expected cmd shell on windows, got %q", shell)
		}
		if len(args) != 2 || args[0] != "/C" {
			t.Fatalf("expected cmd /C args, got %#v", args)
		}
		return
	}
	if shell == "" {
		t.Fatal("expected shell")
	}
	if len(args) != 2 || args[0] != "-c" {
		t.Fatalf("expected non-login shell args, got %#v", args)
	}
}

func TestGitOutputDisablesQuotePathForUnicodePaths(t *testing.T) {
	root := t.TempDir()
	project := createRepo(t, filepath.Join(root, "repo"))
	base := gitOutputForTest(t, project, "rev-parse", "HEAD")
	dir := filepath.Join(project, "docs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "中文路径.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, project, "add", "docs/中文路径.md")
	git(t, project, "commit", "-q", "-m", "add unicode path")
	out, err := gitOutput(project, "diff", "--name-status", base+"..HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "docs/中文路径.md") || strings.Contains(out, "\\344") {
		t.Fatalf("expected unquoted unicode path, got %q", out)
	}
}
