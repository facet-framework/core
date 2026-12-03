#!/usr/bin/env sh
# Exercise `release-version.sh current`: the version a tree releases is the
# first versioned CHANGELOG heading, and every other place that names the
# release has to agree with it.
# @facet-ignore-file
set -u

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT HUP INT TERM
FAILED=0
fail() {
  printf 'FAIL %s\n  %s\n' "$1" "$2"
  FAILED=1
}
pass() { printf 'ok   %s\n' "$1"; }

# tree <dir> <changelog-version> <claude> <codex> <bin> <readme>
tree() {
  mkdir -p "$1/.claude-plugin" "$1/.codex-plugin" "$1/bin"
  printf '# Changelog\n\n## Unreleased\n\n## %s\n\n- Notes.\n\n## 0.1.0-rc.1\n' "$2" >"$1/CHANGELOG.md"
  printf '{"name": "facet", "version": "%s"}\n' "$3" >"$1/.claude-plugin/plugin.json"
  printf '{"name": "facet", "version": "%s"}\n' "$4" >"$1/.codex-plugin/plugin.json"
  printf '#!/bin/sh\nFACET_VERSION="${FACET_VERSION:-%s}"\n' "$5" >"$1/bin/facet"
  printf '# FACET\n\nVersion **%s**, specification edition **0.1.0**.\n' "$6" >"$1/README.md"
}

# current <dir>: "<status> <stdout>" plus stderr in $WORK/err.
current() {
  out=$(sh "$ROOT/scripts/release-version.sh" current "$1" 2>"$WORK/err")
  printf '%s %s\n' "$?" "$out"
}

tree "$WORK/agree" 0.1.0-rc.6 0.1.0-rc.6 0.1.0-rc.6 0.1.0-rc.6 0.1.0-rc.6
got=$(current "$WORK/agree")
[ "$got" = "0 0.1.0-rc.6" ] && pass "the first versioned heading is the release when every place agrees" ||
  fail "agreeing tree" "$got $(cat "$WORK/err")"

tree "$WORK/codex" 0.1.0-rc.6 0.1.0-rc.6 0.1.0-rc.5 0.1.0-rc.6 0.1.0-rc.6
got=$(current "$WORK/codex")
[ "${got%% *}" = 2 ] && grep -q '.codex-plugin/plugin.json names 0.1.0-rc.5' "$WORK/err" &&
  pass "a plugin manifest naming another version is refused with its path" ||
  fail "differing plugin manifest" "$got $(cat "$WORK/err")"

tree "$WORK/bin" 0.1.0-rc.6 0.1.0-rc.6 0.1.0-rc.6 0.1.0-rc.5 0.1.0-rc.6
got=$(current "$WORK/bin")
[ "${got%% *}" = 2 ] && grep -q 'bin/facet names 0.1.0-rc.5' "$WORK/err" &&
  pass "bin/facet naming another version is refused" ||
  fail "differing bin/facet" "$got $(cat "$WORK/err")"

tree "$WORK/readme" 0.1.0-rc.6 0.1.0-rc.6 0.1.0-rc.6 0.1.0-rc.6 0.1.0-rc.5
got=$(current "$WORK/readme")
[ "${got%% *}" = 2 ] && grep -q 'README.md names 0.1.0-rc.5' "$WORK/err" &&
  pass "the README naming another version is refused" ||
  fail "differing README" "$got $(cat "$WORK/err")"

tree "$WORK/shape" 0.1.0-beta 0.1.0-beta 0.1.0-beta 0.1.0-beta 0.1.0-beta
got=$(current "$WORK/shape")
[ "${got%% *}" = 2 ] && pass "a heading that is no release version shape is refused" ||
  fail "malformed version" "$got $(cat "$WORK/err")"

mkdir -p "$WORK/empty"
printf '# Changelog\n\n## Unreleased\n' >"$WORK/empty/CHANGELOG.md"
got=$(current "$WORK/empty")
[ "${got%% *}" = 2 ] && grep -q "has no '## <version>' heading" "$WORK/err" &&
  pass "a changelog without a versioned heading is refused" ||
  fail "no versioned heading" "$got $(cat "$WORK/err")"

got=$(current "$ROOT")
[ "${got%% *}" = 0 ] && pass "this checkout names one version (${got#0 })" ||
  fail "this checkout" "$got $(cat "$WORK/err")"

exit "$FAILED"
