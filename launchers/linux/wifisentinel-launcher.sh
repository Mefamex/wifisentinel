#!/bin/sh
# WiFi Sentinel - Linux launcher. Double-click or run from a terminal.
D=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
cd "$D" || exit 1
exec "$D/wifisentinel" run --replace
