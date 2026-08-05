#!/usr/bin/env sh
set -eu

# Regression test for normal checkouts and Git linked worktrees. The install
# path uses a true(1) stub in place of launchctl, so no launchd service is
# required.

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
INSTALL_SCRIPT="$SCRIPT_DIR/install-macos-watchdog.sh"
RUN_SCRIPT="$SCRIPT_DIR/macos-watchdog-run.sh"

test_root=$(mktemp -d "${TMPDIR:-/tmp}/codex-watchdog-repository-test.XXXXXX")
cleanup() {
  rm -rf "$test_root"
}
trap cleanup EXIT HUP INT TERM

main_repo="$test_root/main"
linked_repo="$test_root/linked"
amp_repo="$test_root/ampersand&repo"
non_git="$test_root/not-a-repo"
bare_repo="$test_root/bare.git"
env_non_git="$test_root/env-not-a-repo"
fake_bin_dir="$test_root/fake-bin"
fake_home="$test_root/home"
main_state="$test_root/main-state"
linked_state="$test_root/linked-state"
linked_nested_state_name=.codex-orchestrator-linked-nested-state
true_bin=/usr/bin/true
if [ ! -x "$true_bin" ]; then
  true_bin=/bin/true
fi
[ -x "$true_bin" ] || {
  echo "test requires an executable true(1) binary" >&2
  exit 1
}
test_path="$fake_bin_dir:$PATH"

mkdir -p "$main_repo" "$amp_repo" "$non_git" "$env_non_git" "$fake_bin_dir" "$fake_home"
git init -q "$main_repo"
git -C "$main_repo" config user.email watchdog-test@example.invalid
git -C "$main_repo" config user.name watchdog-test
touch "$main_repo/README.md"
git -C "$main_repo" add README.md
git -C "$main_repo" commit -qm initial
git -C "$main_repo" worktree add -q "$linked_repo" HEAD
git init --bare -q "$bare_repo"
git init -q "$amp_repo"
git -C "$amp_repo" config user.email watchdog-test@example.invalid
git -C "$amp_repo" config user.name watchdog-test
touch "$amp_repo/README.md"
git -C "$amp_repo" add README.md
git -C "$amp_repo" commit -qm initial
main_root=$(git -C "$main_repo" rev-parse --show-toplevel)
linked_root=$(git -C "$linked_repo" rev-parse --show-toplevel)
amp_root=$(git -C "$amp_repo" rev-parse --show-toplevel)
mkdir -p "$main_repo/nested" "$linked_repo/nested"
ln -s "$true_bin" "$fake_bin_dir/launchctl"

[ -d "$main_repo/.git" ] || {
  echo "test setup did not create a normal checkout" >&2
  exit 1
}
[ -f "$linked_repo/.git" ] || {
  echo "test setup did not create a linked worktree" >&2
  exit 1
}

xml_escape() {
  printf '%s' "$1" | sed \
    -e 's/&/\&amp;/g' \
    -e 's/</\&lt;/g' \
    -e 's/>/\&gt;/g' \
    -e 's/"/\&quot;/g' \
    -e "s/'/\&apos;/g"
}

install_watchdog() {
  repo=$1
  suffix=$2
  expected_root=$3
  plist="$fake_home/Library/LaunchAgents/com.indiekitai.codex-orchestrator.watchdog.$suffix.plist"

  if ! REPO="$repo" BIN="$true_bin" HOME="$fake_home" PATH="$test_path" \
    LABEL_SUFFIX="$suffix" "$INSTALL_SCRIPT" >/dev/null 2>"$test_root/install-$suffix.err"; then
    echo "install script rejected $suffix checkout" >&2
    cat "$test_root/install-$suffix.err" >&2
    exit 1
  fi
  [ -f "$plist" ] || {
    echo "install script did not create the expected plist for $suffix checkout" >&2
    exit 1
  }
  expected_xml=$(xml_escape "$expected_root")
  if ! awk -v expected="$expected_xml" '
    {
      line=$0
      sub(/^[[:space:]]*/, "", line)
      sub(/[[:space:]]*$/, "", line)
      if (previous == "<key>REPO</key>" && line == "<string>" expected "</string>") { found=1 }
      previous=line
    }
    END { exit(found ? 0 : 1) }
  ' "$plist"; then
    echo "install script did not normalize $suffix checkout to its worktree root" >&2
    exit 1
  fi
}

run_watchdog() {
  repo=$1
  state_dir=$2
  expected_state_dir=$3
  mkdir -p "$expected_state_dir"
  touch "$expected_state_dir/watchdog-heartbeat-report.json"

  if ! REPO="$repo" BIN="$true_bin" STATE_DIR="$state_dir" NOTIFY=0 SAY=0 \
    "$RUN_SCRIPT" >/dev/null 2>"$test_root/run-$(basename "$state_dir").err"; then
    echo "runner rejected $(basename "$state_dir") checkout" >&2
    cat "$test_root/run-$(basename "$state_dir").err" >&2
    exit 1
  fi
  [ -f "$expected_state_dir/watchdog-last-stdout.json" ] || {
    echo "runner did not resolve $state_dir under the worktree root" >&2
    exit 1
  }
}

install_watchdog "$main_repo" main "$main_root"
install_watchdog "$linked_repo" linked "$linked_root"
install_watchdog "$amp_repo" ampersand "$amp_root"
run_watchdog "$main_repo" "$main_state" "$main_state"
run_watchdog "$linked_repo" "$linked_state" "$linked_state"

nested_install_error="$test_root/install-nested.err"
if REPO="$main_repo/nested" BIN="$true_bin" HOME="$fake_home" PATH="$test_path" \
  LABEL_SUFFIX=nested "$INSTALL_SCRIPT" >/dev/null 2>"$nested_install_error"; then
  echo "install script accepted a nested worktree path" >&2
  exit 1
fi
grep -q "REPO must be the git worktree root: $main_repo/nested" "$nested_install_error"

nested_run_error="$test_root/run-nested.err"
if REPO="$linked_repo/nested" BIN="$true_bin" STATE_DIR="$linked_nested_state_name" NOTIFY=0 SAY=0 \
  "$RUN_SCRIPT" >/dev/null 2>"$nested_run_error"; then
  echo "runner accepted a nested worktree path" >&2
  exit 1
fi
grep -q "REPO must be the git worktree root: $linked_repo/nested" "$nested_run_error"

install_error="$test_root/install-non-git.err"
if REPO="$non_git" BIN="$true_bin" HOME="$fake_home" PATH="$test_path" \
  LABEL_SUFFIX=non-git "$INSTALL_SCRIPT" >/dev/null 2>"$install_error"; then
  echo "install script accepted a non-Git directory" >&2
  exit 1
fi
grep -q "REPO does not look like a git checkout: $non_git" "$install_error"

run_error="$test_root/run-non-git.err"
if REPO="$non_git" BIN="$true_bin" STATE_DIR="$test_root/non-git-state" NOTIFY=0 SAY=0 \
  "$RUN_SCRIPT" >/dev/null 2>"$run_error"; then
  echo "runner accepted a non-Git directory" >&2
  exit 1
fi
grep -q "REPO does not look like a git checkout: $non_git" "$run_error"

for invalid_repo in "$bare_repo" "$env_non_git"; do
  install_error="$test_root/install-$(basename "$invalid_repo").err"
  if GIT_DIR="$main_repo/.git" GIT_WORK_TREE="$main_repo" \
    REPO="$invalid_repo" BIN="$true_bin" HOME="$fake_home" PATH="$test_path" \
    LABEL_SUFFIX=invalid "$INSTALL_SCRIPT" >/dev/null 2>"$install_error"; then
    echo "install script accepted invalid repository path: $invalid_repo" >&2
    exit 1
  fi
  grep -q "REPO does not look like a git checkout: $invalid_repo" "$install_error"

  run_error="$test_root/run-$(basename "$invalid_repo").err"
  if GIT_DIR="$main_repo/.git" GIT_WORK_TREE="$main_repo" \
    REPO="$invalid_repo" BIN="$true_bin" STATE_DIR="$test_root/invalid-state" NOTIFY=0 SAY=0 \
    "$RUN_SCRIPT" >/dev/null 2>"$run_error"; then
    echo "runner accepted invalid repository path: $invalid_repo" >&2
    exit 1
  fi
  grep -q "REPO does not look like a git checkout: $invalid_repo" "$run_error"
done

echo "macOS watchdog repository detection: PASS"
