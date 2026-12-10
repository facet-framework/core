#!/usr/bin/env sh
# @facet-ignore-file

set -u

ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
WORK=$(mktemp -d "${TMPDIR:-/tmp}/facet-curl-token-XXXXXX")
trap 'rm -rf "$WORK"' EXIT HUP INT TERM
FAILED=0
fail() {
  printf 'FAIL %s\n  %s\n' "$1" "$2"
  FAILED=1
}
pass() { printf 'ok   %s\n' "$1"; }

VERSION=9.9.9-curl.1
ARCHIVE="facet_${VERSION}_linux_amd64.tar.gz"
REPO=facet-framework/core

# The release: one archive with a facet that names itself, and its checksums.
mkdir -p "$WORK/release/pkg" "$WORK/bin" "$WORK/data"
printf '#!/bin/sh\necho "installed %s"\n' "$VERSION" >"$WORK/release/pkg/facet"
chmod +x "$WORK/release/pkg/facet"
tar -czf "$WORK/release/$ARCHIVE" -C "$WORK/release/pkg" facet
(cd "$WORK/release" && sha256sum "$ARCHIVE" >checksums.txt)

# A PATH with every tool of this system except curl, wget and gh, so the
# dispatcher takes the curl branch with the stub below and cannot ask gh.
for dir in /usr/local/bin /usr/bin /bin; do
  [ -d "$dir" ] || continue
  for tool in "$dir"/*; do
    name=${tool##*/}
    case "$name" in curl | wget | gh | facet) continue ;; esac
    [ -e "$WORK/bin/$name" ] || ln -s "$tool" "$WORK/bin/$name"
  done
done
rm -f "$WORK/bin/uname"
printf '#!/bin/sh\ncase "$1" in -m) echo x86_64 ;; *) echo Linux ;; esac\n' >"$WORK/bin/uname"
chmod +x "$WORK/bin/uname"

# Stub curl: anonymous release URLs are 404, the API needs a token, an asset is
# a 302 to the storage host. With -L the redirect is followed with every
# header, as curl releases before 7.58 do across hosts and before 7.83 across
# schemes and ports on one host. Headers count from -H and from a config read
# with -K -; every command line is logged.
cat >"$WORK/bin/curl" <<'SH'
#!/bin/sh
printf '%s\n' "$*" >> "$ARGV_LOG"
out= url= auth=no follow=no fail=no write=
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out=$2; shift ;;
    -w) write=$2; shift ;;
    -H) case "$2" in Authorization:*) auth=yes ;; esac; shift ;;
    -K) [ "$2" = - ] || { echo "stub curl: config only from stdin" >&2; exit 2; }
        grep -q '^header = "Authorization: Bearer ' && auth=yes; shift ;;
    -fsL | -fL) fail=yes follow=yes ;;
    -fs | -f) fail=yes ;;
    -s | -sS) ;;
    -*) echo "stub curl: unexpected option $1" >&2; exit 2 ;;
    *) url=$1 ;;
  esac
  shift
done
code=200 location=
respond() { # <url>
  printf '%s auth=%s\n' "$1" "$auth" >> "$CURL_LOG"
  case "$1" in
    https://github.com/*/releases/download/*) code=404 ;;
    https://api.github.com/repos/*/releases/tags/*)
      if [ "$auth" = yes ]; then
        printf '{"name": "release", "assets": [\n  {"url": "https://api.github.com/repos/%s/releases/assets/11", "name": "%s"},\n  {"url": "https://api.github.com/repos/%s/releases/assets/12", "name": "checksums.txt"}]}\n' \
          "$STUB_REPO" "$ARCHIVE" "$STUB_REPO" > "$out"
      else code=404; fi ;;
    https://api.github.com/repos/*/releases/assets/*)
      if [ "$auth" = yes ]; then code=302 location="https://objects.storage.invalid/blob/${1##*/}"; : > "$out"
      else code=404; fi ;;
    https://objects.storage.invalid/blob/11) cat "$RELEASE/$ARCHIVE" > "$out" ;;
    https://objects.storage.invalid/blob/12) cat "$RELEASE/checksums.txt" > "$out" ;;
    *) code=404 ;;
  esac
}
respond "$url"
if [ "$code" = 302 ] && [ "$follow" = yes ]; then
  code=200 location=
  respond "https://objects.storage.invalid/blob/${url##*/}"
fi
[ -z "$write" ] || printf '%s %s' "$code" "$location"
[ "$fail" = yes ] && [ "$code" -ge 400 ] && exit 22
exit 0
SH
chmod +x "$WORK/bin/curl"

if PATH="$WORK/bin" command -v wget >/dev/null 2>&1 || PATH="$WORK/bin" command -v gh >/dev/null 2>&1; then
  fail "fixture" "wget or gh is still reachable; the curl stub would not be the only download path"
  exit 1
fi

out=$(env -i HOME="$WORK/home" PATH="$WORK/bin" GH_TOKEN=secret-token \
  FACET_VERSION="$VERSION" CLAUDE_PLUGIN_DATA="$WORK/data" ARGV_LOG="$WORK/argv.log" \
  CURL_LOG="$WORK/curl.log" RELEASE="$WORK/release" ARCHIVE="$ARCHIVE" STUB_REPO="$REPO" \
  sh "$ROOT/bin/facet" --version 2>"$WORK/err")
status=$?

if [ "$status" -ne 0 ] || [ "$out" != "installed $VERSION" ]; then
  fail "the private release installs through curl and the API" "status $status, output '$out': $(cat "$WORK/err") log: $(cat "$WORK/curl.log" 2>/dev/null)"
elif ! grep -q '^https://objects.storage.invalid/blob/11 ' "$WORK/curl.log" ||
  ! grep -q '^https://objects.storage.invalid/blob/12 ' "$WORK/curl.log"; then
  fail "fixture" "no request reached the storage host, so the token check below proves nothing: $(cat "$WORK/curl.log")"
elif ! grep -q '^https://api.github.com/repos/facet-framework/core/releases/assets/11 auth=yes$' "$WORK/curl.log"; then
  fail "the token goes to the releases API" "$(cat "$WORK/curl.log")"
elif grep -q '^https://objects.storage.invalid/.* auth=yes$' "$WORK/curl.log"; then
  fail "the token never reaches the storage host" "$(cat "$WORK/curl.log")"
else
  pass "with curl, the token goes to the releases API and never to the storage host it redirects to"
fi

if ! grep -q 'api.github.com' "$WORK/argv.log"; then
  fail "fixture" "no API request was made, so the command line check proves nothing: $(cat "$WORK/argv.log")"
elif grep -q secret-token "$WORK/argv.log"; then
  fail "the token never appears on a curl command line" "$(cat "$WORK/argv.log")"
else
  pass "with curl, the token is passed on stdin, never on the command line"
fi

# The redirect rule on the helpers directly: same origin keeps the token, a
# change of scheme drops it.
cat >"$WORK/bin/curl" <<'SH'
#!/bin/sh
out= url= auth=no write=
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out=$2; shift ;;
    -w) write=yes; shift ;;
    -K) grep -q '^header = "Authorization: Bearer ' && auth=yes; shift ;;
    -*) ;;
    *) url=$1 ;;
  esac
  shift
done
printf '%s auth=%s\n' "$url" "$auth" >> "$CURL_LOG"
reply() { [ -z "$write" ] || printf '%s %s' "$1" "$2"; }
case "$url" in
  https://api.example.invalid/first) reply 301 https://api.example.invalid/second ;;
  https://api.example.invalid/second) reply 302 http://api.example.invalid/third ;;
  http://api.example.invalid/third) echo body > "$out"; reply 200 '' ;;
  *) exit 22 ;;
esac
SH
chmod +x "$WORK/bin/curl"
sed -n '/^facet_get() {/,/^}/p; /^facet_url_origin() {/,/^}/p; /^facet_curl_hop() {/,/^}/p; /^facet_with_token() {/,/^}/p' "$ROOT/bin/facet" >"$WORK/helpers.sh"
: >"$WORK/curl.log"
if ! grep -q '^facet_curl_hop() {' "$WORK/helpers.sh"; then
  fail "fixture" "bin/facet has no facet_curl_hop to source"
elif (PATH="$WORK/bin" CURL_LOG="$WORK/curl.log" sh -c '. "$1"; facet_get https://api.example.invalid/first "$2" tok application/json' sh "$WORK/helpers.sh" "$WORK/third") &&
  [ "$(cat "$WORK/third" 2>/dev/null)" = body ] &&
  [ "$(cat "$WORK/curl.log")" = "https://api.example.invalid/first auth=yes
https://api.example.invalid/second auth=yes
http://api.example.invalid/third auth=no" ]; then
  pass "with curl, a same-origin redirect keeps the token, a change of scheme or host drops it"
else
  fail "redirect origins decide the token" "$(cat "$WORK/curl.log")"
fi

exit "$FAILED"
