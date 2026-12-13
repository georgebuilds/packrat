#!/usr/bin/env bash
# Exit successfully only for an ordinary modification of the existing README.
set -euo pipefail

readme_only() {
    local before=$1 after=$2 change
    # With rename detection off, moves expose both their deleted and added paths.
    git diff --quiet --no-ext-diff --no-renames --ignore-submodules=none "$before" "$after" -- . ':(top,exclude,literal)README.md' || return 1
    change=$(git diff --raw --no-ext-diff --no-renames "$before" "$after" -- README.md) || return 1
    [[ $change =~ ^:100644\ 100644\ [0-9a-f]+\ [0-9a-f]+\ M$'\t'README\.md$ ]] || return 1
    # A binary replacement or empty file is outside the prose pilot.
    git cat-file blob "$after:README.md" | python3 -c '
import sys
text = sys.stdin.buffer.read().decode("utf-8")
sys.exit(0 if text.strip() and "\x00" not in text else 1)
'
}

case "$GITHUB_EVENT_NAME" in
    pull_request)
        # Check both the complete PR and the merge tree that Actions tests.
        base=$(git merge-base --all "$PR_BASE" "$PR_HEAD")
        readme_only "$base" "$PR_HEAD" && readme_only "$PR_BASE" "$GITHUB_SHA"
        ;;
    push)
        # A rewritten branch or unavailable before-SHA needs full CI.
        git merge-base --is-ancestor "$PUSH_BEFORE" "$GITHUB_SHA" || exit 1
        readme_only "$PUSH_BEFORE" "$GITHUB_SHA"
        ;;
    *) exit 1 ;;
esac
