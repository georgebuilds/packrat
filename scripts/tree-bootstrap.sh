#!/bin/sh
#
# Bootstrap a git worktree for packrat.
#
# - Checks for the Go toolchain on PATH (plus /usr/local/go/bin and $HOME/.local/bin).
# - Ensures shared Go cache directories (GOMODCACHE / GOCACHE) exist so sibling
#   worktrees reuse downloaded modules and compiled build artifacts.
# - Warms the shared module cache via `go mod download` when `go` is available.
# - Exits 0 with a warning when `go` is absent so automated worktree creation is
#   never blocked on hosts without Go installed.

set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

for candidate_dir in /usr/local/go/bin "${HOME:-}/.local/bin"; do
	if [ -n "$candidate_dir" ] && [ -d "$candidate_dir" ]; then
		case ":$PATH:" in
			*":$candidate_dir:"*) ;;
			*) PATH="$PATH:$candidate_dir" ;;
		esac
	fi
done
export PATH

if ! command -v go >/dev/null 2>&1; then
	cache_root="${XDG_CACHE_HOME:-${HOME:-/tmp}/.cache}"
	gocache_dir="${GOCACHE:-$cache_root/go-build}"
	gopath_dir="${GOPATH:-${HOME:-/tmp}/go}"
	gomodcache_dir="${GOMODCACHE:-$gopath_dir/pkg/mod}"

	if [ -n "$gocache_dir" ] && [ "$gocache_dir" != "off" ]; then
		mkdir -p "$gocache_dir"
	fi
	if [ -n "$gomodcache_dir" ] && [ "$gomodcache_dir" != "off" ]; then
		mkdir -p "$gomodcache_dir"
	fi

	printf 'warning: go toolchain not found (checked PATH, /usr/local/go/bin, %s/.local/bin); shared cache dirs prepared, skipping go mod download.\n' "${HOME:-~}" >&2
	exit 0
fi

gomodcache_dir="${GOMODCACHE:-$(go env GOMODCACHE)}"
gocache_dir="${GOCACHE:-$(go env GOCACHE)}"

if [ -n "$gomodcache_dir" ] && [ "$gomodcache_dir" != "off" ]; then
	mkdir -p "$gomodcache_dir"
	export GOMODCACHE="$gomodcache_dir"
fi

if [ -n "$gocache_dir" ] && [ "$gocache_dir" != "off" ]; then
	mkdir -p "$gocache_dir"
	export GOCACHE="$gocache_dir"
fi

printf 'packrat worktree bootstrap: %s\n' "$(go version)"
printf '  GOMODCACHE=%s\n' "${gomodcache_dir:-<default>}"
printf '  GOCACHE=%s\n' "${gocache_dir:-<default>}"

if [ -f "$ROOT/go.mod" ]; then
	go mod download
fi

printf 'packrat worktree bootstrap complete.\n'
