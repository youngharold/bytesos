#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# run.sh SERIAL   start out/kernel.img on the phone, from memory. Nothing is written to
# it. After 20 seconds the watchdog ends it, and the phone is in its start menu again.
f=${ANDROID_HOME:-$HOME/Library/Android/sdk}/platform-tools/fastboot; [ -x "$f" ] || f=fastboot
"$f" -s "$1" getvar product 2>&1 | grep -q "^product: *angler" || { echo "no Nexus 6P in its start menu"; exit 1; }
"$f" -s "$1" boot "$(dirname "$0")/out/kernel.img"
