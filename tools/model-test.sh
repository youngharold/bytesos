#!/bin/bash
# An old virtual computer runs a small AI model for its home, and answers a
# question. It is slow here, because every instruction is played by another one.
#   tools/model-test.sh MODEL.gguf [PROCESSOR]
# PROCESSOR is one that QEMU can play: Nehalem (2008), Haswell (2013)
set -eu
cd "$(dirname "$0")/.."
programs=$(cd "${PROGRAMS:-out}" && pwd); model=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" -v "$programs:/m/programs:ro" -v "$model:/m/model.gguf:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${2:-Nehalem}" <tools/model-test.py
