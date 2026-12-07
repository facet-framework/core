#!/usr/bin/env sh
# @facet-ignore-file
#
# A development build names the commit of its own checkout, also when that
# checkout lies inside another git repository.

set -u

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

fail() {
  printf 'FAIL %s\n' "$1"
  exit 1
}

git_in() {
  dir=$1
  shift
  git -C "$dir" -c user.email=t@example.invalid -c user.name=t "$@"
}

# The outer repository is the foreign one: its commit must never be stamped.
OUTER="$WORK/outer"
INNER="$OUTER/worktrees/inner"
mkdir -p "$INNER"
git init -q "$OUTER" || fail "git init"
printf 'outer\n' >"$OUTER/README"
git_in "$OUTER" add README
git_in "$OUTER" commit -q -m outer
OUTER_COMMIT=$(git -C "$OUTER" rev-parse HEAD)

# The checkout under test: this tree, as a linked worktree below the outer
# repository, so that .git is a file and not a directory.
SRC="$WORK/src"
mkdir -p "$SRC"
(cd "$ROOT" && git ls-files -z --cached --others --exclude-standard) |
  (cd "$ROOT" && xargs -0 tar -cf -) | (cd "$SRC" && tar -xf -)
git init -q "$SRC" || fail "git init src"
git_in "$SRC" add -A
git_in "$SRC" commit -q -m inner
rmdir "$INNER"
git_in "$SRC" worktree add -q --detach "$INNER" HEAD || fail "git worktree add"
[ -f "$INNER/.git" ] || fail "fixture: the checkout does not have a .git file"
INNER_COMMIT=$(git -C "$INNER" rev-parse HEAD)
[ "$INNER_COMMIT" != "$OUTER_COMMIT" ] || fail "fixture: both repositories have the same commit"

# A plain go build here is the failure this guards against; report whether
# this Go version still shows it.
(cd "$INNER" && go build -o "$WORK/plain" ./cmd/facet) || fail "plain go build"
plain=$("$WORK/plain" --version 2>&1)
case "$plain" in
*"+g$(printf '%s' "$INNER_COMMIT" | cut -c1-12)"*)
  echo "note: this Go stamps the inner commit by itself, so the fixture shows no failure to fix" ;;
*) echo "note: a plain go build stamps a foreign commit here, as the script is meant to prevent" ;;
esac

(cd "$INNER" && sh scripts/build-dev.sh "$WORK/stamped") && (cd "$WORK" && sh "$INNER/scripts/build-dev.sh" rel-out) && [ -x "$WORK/rel-out" ] || fail "build-dev.sh"
got=$("$WORK/stamped" --version 2>&1)
case "$got" in
*"+g$(printf '%s' "$INNER_COMMIT" | cut -c1-12)"*) ;;
*) fail "the stamp does not name the checkout's commit ${INNER_COMMIT}: $got" ;;
esac
case "$got" in
*"$(printf '%s' "$OUTER_COMMIT" | cut -c1-12)"*) fail "the stamp names the outer repository's commit: $got" ;;
esac
case "$got" in
*dirty*) fail "a clean checkout is stamped dirty: $got" ;;
esac

# An edit in the checkout is a dirty build.
printf '\n' >>"$INNER/README.md"
(cd "$INNER" && sh scripts/build-dev.sh "$WORK/dirty") || fail "build-dev.sh (dirty)"
case $("$WORK/dirty" --version 2>&1) in
*dirty*) ;;
*) fail "a modified checkout is not stamped dirty" ;;
esac

echo "ok   a development build stamps its own checkout, not the repository around it"
