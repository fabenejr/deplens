#!/usr/bin/env bash
# Print the CHANGELOG.md section for a version.
#
# Usage: release-notes.sh <version> [changelog]
#
# A pre-release (0.1.0-rc.1) without its own section uses the one for the final
# version (0.1.0), then "Unreleased". A final version needs its own section.
set -euo pipefail

version=${1:?usage: release-notes.sh <version> [changelog]}
file=${2:-CHANGELOG.md}

# Headings look like "## 0.1.0", "## [0.1.0] - 2026-01-31" or "## Unreleased".
section() {
  awk -v want="$1" '
    /^## / { if (found) exit; name = $2; gsub(/[][]/, "", name); found = (name == want); next }
    found && !/^\[[^]]*\]:/ && (printing || NF) { print; printing = 1 }
  ' "$file"
}

candidates=("$version")
if [[ $version == *-* ]]; then
  candidates+=("${version%%-*}" Unreleased)
fi

for name in "${candidates[@]}"; do
  notes=$(section "$name")
  if [ -n "$notes" ]; then
    printf '%s\n' "$notes"
    exit 0
  fi
done

echo "release-notes: no section for $version in $file" >&2
exit 1
