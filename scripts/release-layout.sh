# shellcheck shell=sh
# Sourced by the Core release scripts; not run on its own.

# The variables are read by the scripts that source this file.
# shellcheck disable=SC2034
# The public Core tree is the Go module github.com/facet-framework/core with its
# command in cmd/facet.
release_layout_is_public() {
  [ -d "$1/cmd/facet" ] && [ -f "$1/go.mod" ] &&
    [ "$(sed -n 's/^module[[:space:]]\{1,\}//p' "$1/go.mod" | head -n 1)" = github.com/facet-framework/core ]
}

release_layout() {
  _layout=${FACET_RELEASE_LAYOUT:-}
  if [ -z "$_layout" ]; then
    if release_layout_is_public "$1"; then
      _layout=public
    elif [ -d "$1/cmd/facet-core" ] && [ -d "$1/facet-framework/core" ]; then
      _layout=development
    else
      echo "release-layout: cannot tell the layout of $1: no go.mod for module github.com/facet-framework/core with cmd/facet (public) and no cmd/facet-core with facet-framework/core (development); set FACET_RELEASE_LAYOUT" >&2
      return 2
    fi
  fi
  case "$_layout" in
  development)
    CORE_MAIN_PACKAGE=./cmd/facet-core
    CORE_LICENSE_DIR="$1/facet-framework/core"
    CORE_TAG_PREFIX=internal/core/
    ATLAS_TAG_PREFIX=internal/atlas/
    ;;
  public)
    if ! release_layout_is_public "$1"; then
      echo "release-layout: the public layout needs go.mod for module github.com/facet-framework/core and cmd/facet in $1" >&2
      return 2
    fi
    CORE_MAIN_PACKAGE=./cmd/facet
    CORE_LICENSE_DIR=$1
    CORE_TAG_PREFIX=v
    ATLAS_TAG_PREFIX=
    ;;
  *)
    echo "release-layout: FACET_RELEASE_LAYOUT '$_layout' is not development or public" >&2
    return 2
    ;;
  esac
  LAYOUT=$_layout
}
