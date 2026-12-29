#!/bin/bash
# A virtual computer gets a new owner: the home before cannot come in while the
# phone of the new one is there, and nothing of it stays or runs afterwards.
#   tools/owner-test.sh [old|new|secure]
set -eu
cd "$(dirname "$0")/.."
go=${GOROOT:+$GOROOT/bin/}go
export GOTOOLCHAIN=local GOPROXY=off
(cd tools/worker && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$go" build -trimpath -ldflags "-s -w" -o ../../build/plug/worker .)
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${1:-old}" <tools/owner-test.py
