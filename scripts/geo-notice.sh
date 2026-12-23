#!/usr/bin/env bash
# Prints the origin and attribution of the geo databases in resources/geo,
# with the SHA-256 of the files packed: licenses/geodata/NOTICE.txt of the
# packages (scripts/collect-licenses.sh, scripts/prepare-geo.sh).
set -euo pipefail
cd "$(dirname "$0")/.."

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1
  else shasum -a 256 "$1" | cut -d' ' -f1; fi
}

cat <<'EOF'
Geo databases shipped with Lanflow (the folder geo/)

  geoip.metadb        IP to country and category
  geosite.dat         domain categories
  GeoLite2-ASN.mmdb   IP to autonomous system

All three are downloaded, unmodified, from the "latest" release of
https://github.com/MetaCubeX/meta-rules-dat (GPL-3.0). That repository
compiles them from the projects named in its README, among them
Loyalsoldier/geoip, v2fly/domain-list-community and
Loyalsoldier/domain-list-custom; see there for the full list and the
license of each source.

GeoLite2-ASN.mmdb, and the MaxMind data that the IP databases build on:
  This product includes GeoLite2 Data created by MaxMind, available from
  https://www.maxmind.com.

The map's land outline is made with Natural Earth (public domain),
https://www.naturalearthdata.com.

SHA-256 of the files packed with this build:
EOF
for f in geoip.metadb geosite.dat GeoLite2-ASN.mmdb; do
  if [ -f "resources/geo/$f" ]; then
    printf '  %s  %s\n' "$(sha256 "resources/geo/$f")" "$f"
  else
    printf '  (not packed)  %s\n' "$f"
  fi
done
