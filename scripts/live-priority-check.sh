#!/usr/bin/env bash
# Release check (Linux, NetworkManager): priority system and priority
# autoconnect really change a saved network. Works on a temporary profile with
# a network name that does not exist, and removes it; real profiles are not
# touched. Usage: scripts/live-priority-check.sh [path-to-wifisentinel]
set -euo pipefail

bin=${1:-wifisentinel}
net="wifisentinel-check-$$"

nmcli connection add save no type wifi con-name "$net" ifname '*' ssid "$net" autoconnect no >/dev/null
trap 'nmcli connection delete id "$net" >/dev/null' EXIT

expect() { # expect <field> <value>
	got=$(nmcli -g "$1" connection show id "$net")
	[ "$got" = "$2" ] || { echo "FAIL: $1 is '$got', want '$2'" >&2; exit 1; }
}

"$bin" priority system "$net" 7 >/dev/null
expect connection.autoconnect-priority 7
"$bin" priority autoconnect "$net" on >/dev/null
expect connection.autoconnect yes
"$bin" priority list --json | tr -d ' \n' | grep -q "\"ssid\":\"$net\",\"priority\":7,\"active\":false,\"autoconnect\":true" ||
	{ echo "FAIL: priority list does not show the new values" >&2; exit 1; }
"$bin" priority autoconnect "$net" off >/dev/null
expect connection.autoconnect no

echo "OK: priority system and priority autoconnect work; the temporary profile is removed"
