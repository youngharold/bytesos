#!/bin/bash
# Install BytesOS on the disk of virtual computers, through the cable: with an
# old BIOS, a new one, and Secure Boot. In the middle of the work the power is
# cut, the plug starts the computer again and finishes the job. Then the
# computer has to start from its own disk, without the plug, and its other disk
# must be as it was.
#   tools/install-test.sh [old new secure]
#   WAY="2 psmouse" tools/install-test.sh old    the phone starts it the second way and
#                                                without that driver. So does its disk, then
set -eu
cd "$(dirname "$0")/.."
[ $# -gt 0 ] || set -- old new secure
docker run --rm -i -e WAY --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "$@" <tools/install-test.py
