#!/bin/bash
# A real kernel, a pretended box with a Thread radio, a lamp behind it, and somebody who shouts false ways:
# finds the start screen the way to the lamp, and nothing else?
set -eu
cd "$(dirname "$0")/.."
w=$(mktemp -d "${TMPDIR:-/tmp}/roads.XXXXXX"); trap 'rm -rf "${w:?}"' EXIT
arch=$(docker image inspect -f '{{.Architecture}}' "${PLUG_BUILDER:-bytesos-plug:1}")
(cd start && GOOS=linux GOARCH=$arch CGO_ENABLED=0 "${GO:-go}" test -c -o "$w/start.test" .)
docker run --rm --pull never --network none --cpus "${CPUS:-2}" --cap-add NET_ADMIN --cap-add NET_RAW --device /dev/net/tun \
    --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 --sysctl net.ipv6.conf.default.accept_ra=0 --sysctl net.ipv6.conf.all.accept_ra=0 \
    -e ROADS=alone -v "$w:/t:ro" "${PLUG_BUILDER:-bytesos-plug:1}" timeout 60 /t/start.test -test.v -test.run '^TestRoads$' </dev/null
