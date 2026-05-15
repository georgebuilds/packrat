#!/bin/bash
set -euo pipefail

MANIFEST="${PACKRAT_MANIFEST_FILE:-}"

if [[ -z "$MANIFEST" || ! -f "$MANIFEST" ]]; then
    echo '{"dependencies": []}'
    exit 2
fi

if [[ "$(basename "$MANIFEST")" != "Cargo.toml" ]]; then
    echo '{"dependencies": []}'
    exit 2
fi

if ! command -v jq &> /dev/null; then
    echo '{"error": "jq not installed"}' >&2
    exit 1
fi

# Extract dependency names from [dependencies] section.
# Naive parser: stops at next section header, splits "name = ..." on '='.
deps_json=$(awk '
    /^\[dependencies\]/ { in_deps = 1; next }
    /^\[/ { in_deps = 0 }
    in_deps && /=/ {
        name = $1
        gsub(/[ \t"]/, "", name)
        if (length(name) > 0) print name
    }
' "$MANIFEST" \
    | while read -r dep; do
        [[ -z "$dep" ]] && continue
        printf '{"source":"crates.io","name":"%s","version":"*","url":"https://crates.io/crates/%s"}\n' "$dep" "$dep"
    done \
    | jq -s '{dependencies: .}')

echo "$deps_json"
