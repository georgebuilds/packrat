#!/bin/bash
set -euo pipefail

MANIFEST="${PACKRAT_MANIFEST_FILE:-}"

if [[ -z "$MANIFEST" || ! -f "$MANIFEST" ]]; then
    echo '{"dependencies": []}'
    exit 2
fi

if [[ "$(basename "$MANIFEST")" != "go.mod" ]]; then
    echo '{"dependencies": []}'
    exit 2
fi

if ! command -v jq &> /dev/null; then
    echo '{"error": "jq not installed"}' >&2
    exit 1
fi

# Parse go.mod: handle both single-line `require x v1` and block `require ( ... )` form.
deps_json=$(awk '
    /^require[[:space:]]*\(/ { in_block = 1; next }
    in_block && /^\)/ { in_block = 0; next }
    in_block {
        # Strip leading whitespace and inline comments
        sub(/\/\/.*$/, "")
        gsub(/^[[:space:]]+|[[:space:]]+$/, "")
        if (NF >= 2 && $1 != "//") printf "%s %s\n", $1, $2
        next
    }
    /^require[[:space:]]+[^(]/ {
        sub(/\/\/.*$/, "")
        # $1 == "require", $2 == module path, $3 == version
        if (NF >= 3) printf "%s %s\n", $2, $3
    }
' "$MANIFEST" \
    | while read -r name version; do
        [[ -z "$name" ]] && continue
        printf '{"source":"go","name":"%s","version":"%s","url":"https://%s"}\n' "$name" "$version" "$name"
    done \
    | jq -s '{dependencies: .}')

echo "$deps_json"
