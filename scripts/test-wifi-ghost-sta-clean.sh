#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cleaner="$script_dir/wifi-ghost-sta-clean.sh"
tmpdir="$(mktemp -d)"
state_dir="$tmpdir/state"
actions="$tmpdir/actions"

cleanup() {
  rm -rf "$tmpdir"
}
trap cleanup EXIT

run_cleaner() {
  local now="$1"
  local station_dump="$2"

  (
    ip() {
      return 0
    }

    iw() {
      case "$*" in
        "dev wlan0 info")
          printf '%s\n' 'type AP'
          ;;
        "dev wlan0 station dump")
          printf '%s\n' "$TEST_STATION_DUMP"
          ;;
        "dev wlan0 station del "*)
          printf 'station-del %s\n' "$5" >> "$TEST_ACTIONS"
          ;;
        *)
          return 1
          ;;
      esac
    }

    logger() {
      printf '%s\n' "$3" >> "$TEST_ACTIONS"
    }

    date() {
      printf '%s\n' "$TEST_NOW"
    }

    export TEST_ACTIONS="$actions"
    export TEST_NOW="$now"
    export TEST_STATION_DUMP="$station_dump"
    export WIFI_GHOST_PARTIAL_TIMEOUT_S=45
    export WIFI_GHOST_STATE_DIR="$state_dir"
    source "$cleaner" wlan0
  )
}

partial_station=$'Station aa:bb:cc:dd:ee:ff (on wlan0)\n\tinactive time:\t0 ms\n\tassociated:\tyes\n\tauthenticated:\tno\n\tauthorized:\tno'
run_cleaner 100 "$partial_station"
[[ "$(<"$state_dir/aa:bb:cc:dd:ee:ff")" == "100 100" ]]

run_cleaner 144 "$partial_station"
[[ "$(<"$state_dir/aa:bb:cc:dd:ee:ff")" == "100 144" ]]

run_cleaner 145 "$partial_station"
grep -Fqx 'remove aa:bb:cc:dd:ee:ff reason=incomplete_auth pending_s=45 associated=yes authenticated=no authorized=no' "$actions"
grep -Fqx 'station-del aa:bb:cc:dd:ee:ff' "$actions"
[[ ! -e "$state_dir/aa:bb:cc:dd:ee:ff" ]]

ghost_station=$'Station 11:22:33:44:55:66 (on wlan0)\n\tinactive time:\t15000 ms\n\tassociated:\tno\n\tauthenticated:\tno\n\tauthorized:\tno'
run_cleaner 200 "$ghost_station"
grep -Fqx 'remove 11:22:33:44:55:66 reason=ghost inactive_ms=15000' "$actions"
grep -Fqx 'station-del 11:22:33:44:55:66' "$actions"

printf '%s\n' '1 1' > "$state_dir/aa:bb:cc:dd:ee:ff"
authorized_station=$'Station aa:bb:cc:dd:ee:ff (on wlan0)\n\tinactive time:\t0 ms\n\tassociated:\tyes\n\tauthenticated:\tyes\n\tauthorized:\tyes'
run_cleaner 300 "$authorized_station"
[[ ! -e "$state_dir/aa:bb:cc:dd:ee:ff" ]]

printf '%s\n' 'wifi ghost station cleanup tests passed'
