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
non_git="$test_root/not-a-repo"
fake_bin_dir="$test_root/fake-bin"
fake_home="$test_root/home"
main_state="$test_root/main-state"
linked_state="$test_root/linked-state"
true_bin=/usr/bin/true
if [ ! -x "$true_bin" ]; then
  true_bin=/bin/true
fi
[ -x "$true_bin" ] || {
  echo "test requires an executable true(1) binary" >&2
  exit 1
}
test_path="$fake_bin_dir:$PATH"

mkdir -p "$main_repo" "$non_git" "$fake_bin_dir" "$fake_home"
git init -q "$main_repo"
git -C "$main_repo" config user.email watchdog-test@example.invalid
git -C "$main_repo" config user.name watchdog-test
touch "$main_repo/README.md"
git -C "$main_repo" add README.md
git -C "$main_repo" commit -qm initial
git -C "$main_repo" worktree add -q "$linked_repo" HEAD
ln -s "$true_bin" "$fake_bin_dir/launchctl"

[ -d "$main_repo/.git" ] || {
  echo "test setup did not create a normal checkout" >&2
  exit 1
}
[ -f "$linked_repo/.git" ] || {
  echo "test setup did not create a linked worktree" >&2
  exit 1
}

install_watchdog() {
  repo=$1
  suffix=$2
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
}

run_watchdog() {
  repo=$1
  state_dir=$2
  mkdir -p "$state_dir"
  touch "$state_dir/watchdog-heartbeat-report.json"

  if ! REPO="$repo" BIN="$true_bin" STATE_DIR="$state_dir" NOTIFY=0 SAY=0 \
    "$RUN_SCRIPT" >/dev/null 2>"$test_root/run-$(basename "$state_dir").err"; then
    echo "runner rejected $(basename "$state_dir") checkout" >&2
    cat "$test_root/run-$(basename "$state_dir").err" >&2
    exit 1
  fi
}

install_watchdog "$main_repo" main
install_watchdog "$linked_repo" linked
run_watchdog "$main_repo" "$main_state"
run_watchdog "$linked_repo" "$linked_state"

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

echo "macOS watchdog repository detection: PASS"
