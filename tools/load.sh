#!/bin/sh
# Fills a portal with a made-up fleet and times its pages, to see how they
# hold up at a size of your choosing.
#
#   sh tools/load.sh <portal url> <portal data directory> <devices> <state directory>
#
# The portal must be a throwaway one that is already running: its
# administrator token is read from its data directory, and the devices this
# makes cannot be told from real ones. Each reports 300 pending updates and
# 1500 installed packages. With FLEET_SAME_VERSIONS=1 in front, every device
# needs the same version of each update; without it each needs its own,
# which is the heavier case for the Patches page.
#
# It then prints how long every page, filter, spreadsheet and API answer
# takes, and how long a device's own calls take while pages are being read.
# What it needs to do either again is left in the state directory:
#
#   python3 -I tests/fleet.py pages <portal url> <state directory>
#   python3 -I tests/fleet.py agent <portal url> <state directory>
#
# A portal started with PATCHBREECH_PROFILE=127.0.0.1:6060 also serves Go's
# profiler there, which says where a slow page spends its time.
# tests/speed.sh is the test that keeps the pages fast.
set -eu
[ $# -eq 4 ] || { sed -n '2,22p' "$0"; exit 1; }
FLEET="$(dirname "$0")/../tests/fleet.py"
python3 -I "$FLEET" load "$1" "$2" "$3" "$4"
python3 -I "$FLEET" pages "$1" "$4"
python3 -I "$FLEET" agent "$1" "$4"
