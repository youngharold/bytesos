#!/bin/bash
# A virtual computer starts over its network cable, without the phone and without a stick,
# in a pretended house with a router that knows nothing about it.
#   tools/net-test.sh [old|new|secure]     home starts it
#   tools/net-test.sh next-old|next-new    another computer with BytesOS does
#   tools/net-test.sh alone-old|alone-new  the same, and none of them has a home
set -eu
cd "$(dirname "$0")/.."
[ -z "${SHOTS:-}" ] || mkdir -p "$SHOTS"
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --cap-add SYS_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    ${SHOTS:+-v "$SHOTS:/shots"} -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${1:-old}" <tools/net-test.py
