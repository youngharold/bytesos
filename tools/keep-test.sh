#!/bin/bash
# An installed virtual computer works for its home: a good program that answers
# through its socket, one that tries everything to get out, one that wants all of
# the memory, one that has thousands of children, one that never rests.
#   tools/keep-test.sh [old|new|secure]
set -eu
cd "$(dirname "$0")/.."
go=${GOROOT:+$GOROOT/bin/}go
export GOTOOLCHAIN=local GOPROXY=off
(cd tools/worker && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$go" build -trimpath -ldflags "-s -w" -o ../../build/plug/worker .)
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${1:-old}" <tools/keep-test.py
