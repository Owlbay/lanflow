#!/bin/sh
# Prints the CHANGELOG.md section of a version and fails when there is none.
# Same rules as mygo's update.ReleaseNotes: "## 1.2.0", "## [1.2.0]" and
# "## 1.2.0 - 2026-01-02" all match, a leading "v" on either side is ignored,
# and the section runs to the next "## " heading, trimmed of blank edges.
# Usage: scripts/check-changelog.sh <version> [changelog-path]
set -eu
if [ $# -lt 1 ]; then
  echo "usage: $0 <version> [changelog-path]" >&2
  exit 2
fi
ver="${1#v}"
file="${2:-$(dirname "$0")/../CHANGELOG.md}"
notes="$(awk -v ver="$ver" '
  { sub(/\r$/, "") }
  substr($0, 1, 3) == "## " {
    if (inside) exit
    n = split(substr($0, 4), f, /[ \t]+/)
    h = ""
    for (i = 1; i <= n; i++) if (f[i] != "") { h = f[i]; break }
    if (substr(h, 1, 1) == "[") { h = substr(h, 2); p = index(h, "]"); if (p) h = substr(h, 1, p - 1) }
    sub(/^v/, "", h)
    inside = (h != "" && h == ver)
    next
  }
  inside { lines[++cnt] = $0 }
  END {
    s = 1; e = cnt
    while (s <= e && lines[s] ~ /^[ \t]*$/) s++
    while (e >= s && lines[e] ~ /^[ \t]*$/) e--
    for (i = s; i <= e; i++) print lines[i]
  }
' "$file")"
if [ -z "$notes" ]; then
  echo "在 CHANGELOG.md 加 \`## ${ver}\` 一节（$file 里没有这个版本的更新说明）" >&2
  exit 1
fi
printf '%s\n' "$notes"
