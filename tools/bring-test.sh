#!/bin/bash
# A virtual computer has a network card for which its drive has no driver. Home brings it: first through the
# cable of the phone into its memory, then, when BytesOS is installed there, over the network and for good.
# It has to work each time, also after the power was off, and the next start must have forgotten the first one.
#   tools/bring-test.sh [new secure old]
set -eu
cd "$(dirname "$0")/.."
[ $# -gt 0 ] || set -- new secure
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "$@" <tools/bring-test.py
