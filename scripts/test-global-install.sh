#!/usr/bin/env sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH= cd -- "$script_dir/.." && pwd)
test_root=$(mktemp -d "${TMPDIR:-/tmp}/codex-orchestrator-global-skill.XXXXXX")
cleanup() {
  rm -rf "$test_root"
}
trap cleanup EXIT HUP INT TERM

test_codex_home="$test_root/codex"
test_skill_dir="$test_root/skill"
test_bin_dir="$test_root/bin"

env CODEX_HOME="$test_codex_home" \
  SKILL_DIR="$test_skill_dir" \
  BIN_DIR="$test_bin_dir" \
  sh "$repo_root/scripts/update-local.sh" --skill-only

test -f "$test_skill_dir/SKILL.md"
test -f "$test_skill_dir/agents/openai.yaml"
test -f "$test_skill_dir/references/global-bootstrap.md"
test -f "$test_skill_dir/docs/v2-usage.md"
test ! -e "$test_skill_dir/.git"
test ! -e "$test_skill_dir/.codex-orchestrator"
test ! -e "$test_skill_dir/dist"
test ! -e "$test_skill_dir/codex-orchestrator"

echo "Global skill install smoke passed: $test_skill_dir"
