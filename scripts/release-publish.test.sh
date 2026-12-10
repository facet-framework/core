#!/usr/bin/env sh
# release-publish.sh release against a local origin and a stub gh that moves
# the release tag at a chosen moment, as a bypass actor of the tag rules could.
# @facet-ignore-file
set -u

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/facet-release-publish-XXXXXX")
trap 'rm -rf "$WORK"' EXIT HUP INT TERM
FAILED=0
fail() {
  printf 'FAIL %s\n  %s\n' "$1" "$2"
  FAILED=1
}
pass() { printf 'ok   %s\n' "$1"; }

TAG=internal/core/9.9.9
VERSION=9.9.9

# A tree with the release scripts, two commits, an origin, and the tag on the
# second commit, which is the checked-out HEAD.
git init -q --bare "$WORK/origin.git"
git init -q "$WORK/tree"
mkdir -p "$WORK/tree/scripts" "$WORK/dist"
cp "$ROOT/scripts/release-publish.sh" "$ROOT/scripts/release-layout.sh" "$WORK/tree/scripts/"
g() { git -C "$WORK/tree" -c user.name=t -c user.email=t@example.invalid "$@"; }
g add scripts
g commit -qm first
OLD=$(g rev-parse HEAD)
g commit -q --allow-empty -m second
HEAD=$(g rev-parse HEAD)
g remote add origin "$WORK/origin.git"
g push -q origin HEAD:refs/heads/main
printf 'archive\n' >"$WORK/dist/facet_${VERSION}_linux_amd64.tar.gz"
printf 'sums\n' >"$WORK/dist/checksums.txt"
printf '{}\n' >"$WORK/dist/release-manifest.json"

# The stub gh logs each call and, when MOVE_AT names a subcommand, moves the
# tag on origin to the first commit as it answers it.
mkdir "$WORK/bin"
cat >"$WORK/bin/gh" <<'SH'
#!/bin/sh
printf '%s\n' "$*" >>"$GH_LOG"
case "$*" in
"$MOVE_AT"*) git -C "$ORIGIN" update-ref "refs/tags/$STUB_TAG" "$OLD" ;;
esac
case "$1 $2" in
"release view")
  [ -f "$STATE/published" ] && { echo false; exit 0; }
  echo "release not found" >&2; exit 1 ;;
"release create" | "release upload") ;;
"release edit")
  case "$*" in *--draft=false*) : >"$STATE/published" ;; esac ;;
*) echo "stub gh: unexpected $*" >&2; exit 2 ;;
esac
SH
chmod +x "$WORK/bin/gh"

# run <MOVE_AT>: a fresh tag at HEAD and no release, then one release run.
run() {
  rm -f "$WORK/state/published"
  mkdir -p "$WORK/state"
  : >"$WORK/gh.log"
  git -C "$WORK/origin.git" update-ref "refs/tags/$TAG" "$HEAD"
  (cd "$WORK/tree" && TMPDIR="$WORK" PATH="$WORK/bin:$PATH" FACET_RELEASE_LAYOUT=development \
    GH_LOG="$WORK/gh.log" STATE="$WORK/state" ORIGIN="$WORK/origin.git" OLD="$OLD" STUB_TAG="$TAG" MOVE_AT="$1" \
    sh scripts/release-publish.sh release core dev "$VERSION" "$TAG" "$WORK/dist" example/core) >"$WORK/out" 2>&1
}

if run "never" && grep -q -- '--draft=false' "$WORK/gh.log"; then
  pass "a tag that stays on the built commit is released"
else
  fail "an untouched tag is released" "$(cat "$WORK/out") $(cat "$WORK/gh.log")"
fi

if ! run "release view" && ! grep -q '^release create' "$WORK/gh.log" &&
  grep -q "names $OLD, not the built commit $HEAD, before the release is created" "$WORK/out"; then
  pass "a tag moved after the checks stops the run before the release is created"
else
  fail "a tag moved before creation stops the run" "$(cat "$WORK/out") $(cat "$WORK/gh.log")"
fi

if ! run "release upload" && grep -q '^release create' "$WORK/gh.log" && ! grep -q -- '--draft=false' "$WORK/gh.log" &&
  grep -q "before the release is published" "$WORK/out"; then
  pass "a tag moved while assets upload leaves the release a draft"
else
  fail "a tag moved before publication keeps the release unpublished" "$(cat "$WORK/out") $(cat "$WORK/gh.log")"
fi

if ! run "release edit $TAG --repo example/core --draft=false" && grep -q "after the release was published" "$WORK/out"; then
  pass "a tag moved during publication fails the run"
else
  fail "a tag moved during publication fails the run" "$(cat "$WORK/out") $(cat "$WORK/gh.log")"
fi

exit "$FAILED"
