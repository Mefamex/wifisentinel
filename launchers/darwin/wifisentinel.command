#!/bin/sh
# WiFi Sentinel - macOS launcher. Double-click in Finder.
D=$(dirname "$0")
cd "$D" || exit 1
./wifisentinel run --replace
read -r -p "Press Enter to close" _
