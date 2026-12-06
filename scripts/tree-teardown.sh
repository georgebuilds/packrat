#!/bin/sh
#
# Tear down worktree-local build and test artifacts for packrat while preserving
# shared Go caches (GOMODCACHE / GOCACHE) for sibling worktrees.

set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

# Remove worktree-local compiled binaries at the repository root.
rm -f -- "$ROOT/packrat" "$ROOT/packrat.exe"
for artifact in "$ROOT"/packrat-*; do
	if [ -f "$artifact" ] || [ -L "$artifact" ]; then
		rm -f -- "$artifact"
	fi
done

# Remove worktree-local test coverage profiles and HTML reports.
rm -f -- "$ROOT/coverage.txt" "$ROOT/coverage.html"
find "$ROOT" -path "$ROOT/.git" -prune -o \( -type f -o -type l \) -name '*.out' -exec rm -f -- {} +

# Remove worktree-local release / snapshot build output.
rm -rf -- "$ROOT/dist"

printf 'packrat worktree teardown complete (shared Go caches preserved).\n'
