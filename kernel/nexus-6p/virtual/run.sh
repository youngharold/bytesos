#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# run.sh SECONDS [X Y]   start out/kernel.bin without a phone, on a Mac with an Apple processor
# X Y: a finger touches the screen there, LIFT=1: and goes again. OUT=where the log and the picture go
set -eu; cd "$(dirname "$0")/.."
if [ virtual/virtual.c -nt out/virtual ]; then
    clang -O2 -Wall -framework Hypervisor -o out/virtual virtual/virtual.c
    printf '<plist version="1.0"><dict><key>com.apple.security.hypervisor</key><true/></dict></plist>' >out/virtual.plist
    codesign -s - --entitlements out/virtual.plist out/virtual 2>/dev/null
fi
o=${OUT:-out/run}; out/virtual "${KERNEL:-out/kernel.bin}" "${1:-5}" "$o.txt" "$o.ppm" "${@:2}"; cat "$o.txt"
