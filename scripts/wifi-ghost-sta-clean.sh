#!/usr/bin/env bash
# Remove stuck WCN36xx AP station records without restarting the hotspot.
set -euo pipefail

iface="${1:-wlan0}"
state_dir="${WIFI_GHOST_STATE_DIR:-/run/wifi-ghost-sta-clean}"
partial_timeout_s="${WIFI_GHOST_PARTIAL_TIMEOUT_S:-45}"
state_ttl_s=120

command -v iw >/dev/null
ip link show "$iface" >/dev/null

if [[ "$(iw dev "$iface" info | awk '/type/{print $2}')" != "AP" ]]; then
  exit 0
fi

mkdir -p "$state_dir"
now="$(date +%s)"

station_dump="$(iw dev "$iface" station dump)"

while read -r mac inactive associated authenticated authorized; do
  [[ -n "$mac" ]] || continue

  state_file="$state_dir/$mac"

  if [[ "$authorized" == "yes" ]]; then
    rm -f "$state_file"
    continue
  fi

  if [[ "$associated" == "no" && "$authenticated" == "no" && "$authorized" == "no" ]]; then
    rm -f "$state_file"
    if (( inactive >= 15000 )); then
      logger -t wifi-ghost-sta "remove $mac reason=ghost inactive_ms=$inactive"
      # iw removes the stale kernel station. Do not issue a second deauthenticate
      # command; the driver may otherwise try to remove the same key twice.
      iw dev "$iface" station del "$mac" || true
    fi
    continue
  fi

  if [[ "$associated" == "yes" || "$authenticated" == "yes" ]]; then
    first_seen=""
    last_seen=""
    if [[ -f "$state_file" ]]; then
      read -r first_seen last_seen < "$state_file" || true
    fi
    if [[ ! "$first_seen" =~ ^[0-9]+$ ]]; then
      first_seen="$now"
    fi

    elapsed=$((now - first_seen))
    if (( elapsed >= partial_timeout_s )); then
      logger -t wifi-ghost-sta "remove $mac reason=incomplete_auth pending_s=$elapsed associated=$associated authenticated=$authenticated authorized=$authorized"
      iw dev "$iface" station del "$mac" || true
      rm -f "$state_file"
    else
      printf '%s %s\n' "$first_seen" "$now" > "$state_file"
    fi
    continue
  fi

  rm -f "$state_file"
done < <(printf '%s\n' "$station_dump" | awk '
function emit() {
  if (mac != "") {
    print mac, inactive, associated, authenticated, authorized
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
')

for state_file in "$state_dir"/*; do
  [[ -f "$state_file" ]] || continue
  first_seen=""
  last_seen=""
  read -r first_seen last_seen < "$state_file" || true
  if [[ ! "$last_seen" =~ ^[0-9]+$ ]] || (( now - last_seen > state_ttl_s )); then
    rm -f "$state_file"
  fi
done
