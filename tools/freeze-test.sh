#!/bin/bash
# A virtual computer whose BytesOS stands still must start again by itself, and
# one that works must be left alone. Takes about two and a half minutes.
set -eu
cd "$(dirname "$0")/.."
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - <tools/freeze-test.py
