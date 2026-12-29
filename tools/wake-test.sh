#!/bin/bash
# Home switches an installed virtual computer off, and calls it over the network cable
# until it is there again. Its card is a pretended one while it is off.
#   tools/wake-test.sh [old|new]
set -eu
cd "$(dirname "$0")/.."
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${1:-old}" <tools/wake-test.py
