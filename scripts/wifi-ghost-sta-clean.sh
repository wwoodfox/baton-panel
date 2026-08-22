#!/usr/bin/env bash
# Remove only WCN36xx AP station records that never completed authentication.
set -euo pipefail

iface="${1:-wlan0}"

command -v iw >/dev/null
ip link show "$iface" >/dev/null

if [[ "$(iw dev "$iface" info | awk '/type/{print $2}')" != "AP" ]]; then
  exit 0
fi

iw dev "$iface" station dump | awk '
function emit() {
  if (mac != "" && associated != "yes" && authenticated != "yes" && authorized != "yes" && inactive >= 15000) {
    print mac, inactive
  }
}

/^Station / {
  emit()
  mac = $2
  inactive = -1
  associated = "no"
  authenticated = "no"
  authorized = "no"
  next
}

$1 == "inactive" && $2 == "time:" { inactive = $3 }
$1 == "associated:" { associated = $2 }
$1 == "authenticated:" { authenticated = $2 }
$1 == "authorized:" { authorized = $2 }

END { emit() }
' | while read -r mac inactive; do
  logger -t wifi-ghost-sta "remove $mac inactive_ms=$inactive"
  # iw removes the stale kernel station. Do not issue a second deauthenticate
  # command; the driver may otherwise try to remove the same key twice.
  iw dev "$iface" station del "$mac" || true
done
