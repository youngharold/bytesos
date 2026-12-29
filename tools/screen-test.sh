#!/bin/bash
# A virtual computer shows the start screen. This test uses its keyboard and its
# mouse, asks a small model that runs on it, and keeps pictures of its screen.
#   tools/screen-test.sh old|new|secure [MODEL.gguf]
# The pictures go to $SHOTS
set -eu
cd "$(dirname "$0")/.."
shots=${SHOTS:-build/shots}; mkdir -p "$shots"; shots=$(cd "$shots" && pwd)
more=()
if [ -n "${2:-}" ]; then more=(-v "$(cd "${PROGRAMS:-out}" && pwd):/m/programs:ro" -v "$(cd "$(dirname "$2")" && pwd)/$(basename "$2"):/m/model.gguf:ro"); fi
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" -v "$shots:/shots" ${more[@]+"${more[@]}"} "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${1:-old}" ${2:+model} <tools/screen-test.py
