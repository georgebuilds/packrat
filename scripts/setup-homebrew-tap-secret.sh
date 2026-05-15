#!/bin/bash
#
# Set HOMEBREW_TAP_GITHUB_TOKEN on georgebuilds/packrat without exposing
# the token to the terminal scrollback, shell history, or the Claude session.
#
# What this does:
#   1. Opens a pre-filled GitHub PAT creation page (repo scope only).
#   2. Prompts you to paste the generated PAT (input is hidden).
#   3. Pipes the value directly into `gh secret set` via stdin.
#
# The token is held only in a local shell variable for the duration of the
# `gh` call, then goes out of scope. It is never echoed, logged, or written
# to disk.

set -euo pipefail

REPO="georgebuilds/packrat"
SECRET_NAME="HOMEBREW_TAP_GITHUB_TOKEN"
TOKEN_URL="https://github.com/settings/tokens/new?scopes=repo&description=homebrew-tap-publisher"

if ! command -v gh >/dev/null 2>&1; then
    echo "error: gh CLI not found. Install from https://cli.github.com/" >&2
    exit 1
fi

if ! gh auth status >/dev/null 2>&1; then
    echo "error: gh is not authenticated. Run 'gh auth login' first." >&2
    exit 1
fi

cat <<EOF
This script will set the '${SECRET_NAME}' secret on ${REPO}.

Step 1: Create a Personal Access Token
  Open this URL in your browser (it pre-fills scope=repo):

    ${TOKEN_URL}

  - Set an expiration you're comfortable with.
  - Click "Generate token" at the bottom.
  - Copy the token (it starts with 'ghp_' or 'github_pat_').

EOF

# Try to open the URL automatically (best-effort, ignore failures).
if command -v open >/dev/null 2>&1; then
    open "${TOKEN_URL}" >/dev/null 2>&1 || true
elif command -v xdg-open >/dev/null 2>&1; then
    xdg-open "${TOKEN_URL}" >/dev/null 2>&1 || true
fi

printf "Step 2: Paste the token here (input is hidden, nothing will appear): "
# -r: don't interpret backslashes
# -s: silent (no echo)
read -rs PAT
echo  # newline after the silent prompt

if [ -z "${PAT}" ]; then
    echo "error: empty input, aborting." >&2
    exit 1
fi

# Quick sanity check on the format.
case "${PAT}" in
    ghp_*|github_pat_*) ;;
    *)
        echo "warning: token doesn't look like a GitHub PAT (expected 'ghp_' or 'github_pat_' prefix)." >&2
        printf "Continue anyway? [y/N] "
        read -r confirm
        case "${confirm}" in
            y|Y|yes|YES) ;;
            *) echo "Aborted."; exit 1 ;;
        esac
        ;;
esac

echo "Step 3: Setting secret on ${REPO}..."
printf '%s' "${PAT}" | gh secret set "${SECRET_NAME}" --repo "${REPO}" --body -

# Scrub from memory (best-effort; shell variables aren't truly secure but
# overwriting reduces the window).
PAT="$(printf '%*s' ${#PAT} '' | tr ' ' x)"
unset PAT

echo ""
echo "✓ Secret '${SECRET_NAME}' set on ${REPO}."
echo ""
echo "Verifying..."
gh secret list --repo "${REPO}" | grep -F "${SECRET_NAME}" || {
    echo "warning: secret didn't show up in list" >&2
    exit 1
}
echo ""
echo "Done. GoReleaser will now be able to push to georgebuilds/homebrew-tap on release."
