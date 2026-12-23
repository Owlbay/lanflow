#!/usr/bin/env bash
# Puts the geo databases a phone build ships into resources/, which mygo
# packs into the app: without them the core downloads them from GitHub at
# its first start, before any proxy runs, and does not start when it cannot.
#   resources/geo/                                  the databases, verified
#   resources/<goos>-<goarch>/licenses/geodata/     their origin and attribution
# GeoLite2-ASN.mmdb is for the app's own lookups: the core looks for ASN.mmdb
# and still downloads it for IP-ASN rules.
# The core of a phone comes with its tunnel, not from resources/
# (prepare-resources.sh does the desktop's).
# Usage: scripts/prepare-geo.sh <ios|android> [goarch]   (default arm64)
# Environment: that of fetch-core.sh; with SKIP_GEO=1 it downloads nothing
# and takes the files bin/geo/ has.
set -euo pipefail
cd "$(dirname "$0")/.."

case "${1:-}" in
ios) OTHER=android ;;
android) OTHER=ios ;;
*) echo "usage: scripts/prepare-geo.sh <ios|android> [goarch]" >&2; exit 2 ;;
esac
LICENSES="resources/$1-${2:-arm64}/licenses"

[ "${SKIP_GEO:-0}" = 1 ] || GEO_ONLY=1 scripts/fetch-core.sh
# mygo packs the folders of both phones: only this one's may be there.
rm -rf resources/"$OTHER"-*
mkdir -p resources/geo "$LICENSES/geodata"
for f in geoip.metadb geosite.dat GeoLite2-ASN.mmdb; do
  [ -s "bin/geo/$f" ] || { echo "error: bin/geo/$f missing; run scripts/prepare-geo.sh without SKIP_GEO=1" >&2; exit 1; }
  cp "bin/geo/$f" resources/geo/
done
scripts/geo-notice.sh > "$LICENSES/geodata/NOTICE.txt"
