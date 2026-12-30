#!/bin/bash
# Some computers start only a file with the name that the one of Windows has. Here virtual ones do so:
# BytesOS is installed, then its usual start file is taken away and the only line in the start list leads
# to that name. It has to start from its disk, twice. Without the second name it must not, or this test
# proves nothing.
#   tools/stubborn-test.sh [new secure]
set -eu
cd "$(dirname "$0")/.."
[ $# -gt 0 ] || set -- new secure
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "$@" <tools/stubborn-test.py
