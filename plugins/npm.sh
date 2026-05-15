#!/bin/bash
set -euo pipefail

MANIFEST="${PACKRAT_MANIFEST_FILE:-}"

if [[ -z "$MANIFEST" || ! -f "$MANIFEST" ]]; then
    echo '{"dependencies": []}'
    exit 2
fi

if [[ "$(basename "$MANIFEST")" != "package.json" ]]; then
    echo '{"dependencies": []}'
    exit 2
fi

if ! command -v jq &> /dev/null; then
    echo '{"error": "jq not installed"}' >&2
    exit 1
fi

jq -r '
    (.dependencies // {}) + (.devDependencies // {})
    | to_entries
    | map({
        source: "npm",
        name: .key,
        version: .value,
        url: ("https://registry.npmjs.org/" + .key)
    })
    | {dependencies: .}
' "$MANIFEST"
