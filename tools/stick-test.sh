#!/bin/bash
# A virtual computer starts from a stick instead of the phone: only its own home
# finds it over the network cable, installs BytesOS, and the stick can go.
#   tools/stick-test.sh [old|new|secure]
set -eu
cd "$(dirname "$0")/.."
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${1:-old}" <tools/stick-test.py
