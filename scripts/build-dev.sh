#!/usr/bin/env sh
# @facet: delivery/distribution/release-version-resolution
# @facet-role: related
#
# Builds a development binary whose version stamp names this checkout's own
# commit. A plain `go build` stamps the commit of the first git repository it
# finds above the module, and in a linked worktree that lives inside another
# repository that is the foreign one. This script turns Go's own stamping off
# and writes the commit, dirty state and commit time measured in this checkout.
#
# Usage: sh scripts/build-dev.sh [OUTPUT]   (default: dist/facet)

set -eu

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
OUT="${1:-$ROOT/dist/facet}"
# The build runs from the module root, so a relative output is made absolute
# against the caller's directory first.
case "$OUT" in
/*) ;;
*) OUT="$(pwd -P)/$OUT" ;;
esac

MODULE=$(sed -n 's/^module[[:space:]]*//p' "$ROOT/go.mod" | head -n 1)
[ -n "$MODULE" ] || {
  echo "build-dev: cannot read the module path from $ROOT/go.mod" >&2
  exit 2
}

LDFLAGS="-X $MODULE/release.Distribution=source"
# Only a repository whose top level is this directory describes this source.
# One found further up belongs to somebody else, so the build stays unstamped
# rather than naming that commit.
top=$(git -C "$ROOT" rev-parse --show-toplevel 2>/dev/null || true)
[ -z "$top" ] || top=$(CDPATH= cd -- "$top" && pwd -P)
if [ "$top" = "$ROOT" ] && commit=$(git -C "$ROOT" rev-parse --verify HEAD 2>/dev/null); then
  if [ -n "$(git -C "$ROOT" status --porcelain --untracked-files=all 2>/dev/null)" ]; then
    dirty=true
  else
    dirty=false
  fi
  stamp=$(TZ=UTC git -C "$ROOT" log -1 --date=format-local:%Y-%m-%dT%H:%M:%SZ --format=%cd HEAD)
  LDFLAGS="$LDFLAGS -X $MODULE/release.SourceCommit=$commit -X $MODULE/release.Dirty=$dirty -X $MODULE/release.BuildTime=$stamp"
fi

cd "$ROOT"
# Word splitting of $LDFLAGS is deliberate: it holds space-separated -X flags
# without spaces inside any of them.
# shellcheck disable=SC2086
exec go build -buildvcs=false -ldflags "$LDFLAGS" -o "$OUT" ./cmd/facet
