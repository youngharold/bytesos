#!/bin/bash
# Very different old computers start from the same drive, all of them virtual: disks on old
# cables, USB 1.1, network cards and graphics that nobody makes any more.
#   tools/zoo-test.sh [NAME,NAME...]        the names are in zoo-test.py
# Pictures of their screens go to $SHOTS
set -eu
cd "$(dirname "$0")/.."
shots=${SHOTS:-build/shots}; mkdir -p "$shots"; shots=$(cd "$shots" && pwd)
docker run --rm -i --network none --cpus "${CPUS:-4}" --cap-add NET_ADMIN --device /dev/net/tun -e "AT_ONCE=${AT_ONCE:-3}" \
    -v "$PWD:/w:ro" -v "$shots:/shots" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${1:-}" <tools/zoo-test.py
