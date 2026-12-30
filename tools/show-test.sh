#!/bin/bash
# The screen of a virtual computer on a pretended phone, over the cable: what the phone shows must be
# what stands on the screen, to the last point, and keys and a finger there must do something here.
# "none" is a computer without any graphics chip.
#   tools/show-test.sh [old|new|secure|none|oldnone] [ready]
set -eu
cd "$(dirname "$0")/.."
go=${GO:-go}
(cd start && GOOS=linux GOARCH="${ARCH:-$("$go" env GOARCH)}" CGO_ENABLED=0 "$go" test -c -o ../build/plug/cable.test .)
docker run --rm -i --network none --pull never --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" -v "${SHOTS:-$(mktemp -d)}:/shots" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${@:-old}" <tools/show-test.py
