package main

import (
	"os"
	"strings"
	"testing"
)

func TestSkillKeepsDispatchHardGuardsVisible(t *testing.T) {
	raw, err := os.ReadFile("../../SKILL.md")
	if err != nil {
		t.Fatalf("read SKILL.md: %v", err)
	}

	text := string(raw)
	if lines := strings.Count(text, "\n") + 1; lines > 500 {
		t.Fatalf("SKILL.md has %d lines; keep the core skill under 500 lines and move details to references", lines)
	}

	required := []string{
		"## Campaign Continuity",
		"campaign pause-check",
		"Do not narrow a finish-all campaign",
		"fresh **Project Orchestrator**",
		"Never manually wrap the prompt",
		"### 3. Contract reachability",
		"View the persisted automation through the app tool",
		"original worker/session",
		"global bootstrap and fallback",
	}
	for _, fragment := range required {
		if !strings.Contains(text, fragment) {
			t.Errorf("SKILL.md is missing dispatch guard %q", fragment)
		}
	}
	for _, path := range []string{
		"../../references/global-bootstrap.md",
		"../../agents/openai.yaml",
		"../../scripts/test-global-install.sh",
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("global skill resource is missing: %s: %v", path, err)
		}
	}
}
