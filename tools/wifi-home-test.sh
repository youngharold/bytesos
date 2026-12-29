#!/bin/bash
# An installed virtual computer without any cable: it joins the Wi-Fi that home gave
# it, home works on it through the air, and a wrong password does not lose it.
# With "stick": no phone either, a USB stick brings the Wi-Fi along.
#   tools/wifi-home-test.sh [phone|stick]
set -eu
cd "$(dirname "$0")/.."
go=${GOROOT:+$GOROOT/bin/}go
export GOTOOLCHAIN=local GOPROXY=off
mkdir -p build/wifi
(cd wifi && GOOS=linux GOARCH=amd64 "$go" vet -tags router ./... && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$go" build -tags router -trimpath -ldflags "-s -w" -o ../build/wifi/try ./try)
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${1:-phone}" <tools/wifi-home-test.py
