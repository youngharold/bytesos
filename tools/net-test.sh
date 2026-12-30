#!/bin/bash
# A virtual computer starts over its network cable, without the phone and without a stick,
# in a pretended house with a router that knows nothing about it.
#   tools/net-test.sh [old|new|secure]     home starts it
#   tools/net-test.sh next-old|next-new    another computer with BytesOS does
#   tools/net-test.sh alone-old|alone-new  the same, and none of them has a home
#   tools/net-test.sh direct-old|direct-new  the same, and the cable goes straight from one to the
#                                          other: there is no router. direct-old: without a signal at first
#   tools/net-test.sh back-old|back-new    it stands still at its first start, new: also at the second one,
#                                          and goes another way when somebody switches it off and on
#   tools/net-test.sh ai-old|ai-new MODEL.gguf  home starts one from a stick with an AI, and
#                                          that one starts the next. The AI comes along
set -eu
cd "$(dirname "$0")/.."
[ -z "${SHOTS:-}" ] || mkdir -p "$SHOTS"
case "${1:-old}" in
ai-*) f=$(mktemp -d "$PWD/build/ai.XXXXXX"); trap 'rm -rf "${f:?}"' EXIT; tools/make-stick.sh - "$f/stick.img" "$2"; more=(-v "$f/stick.img:/m/stick.img:ro" -e IMAGE=/m/stick.img) ;;
esac
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --cap-add SYS_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    ${SHOTS:+-v "$SHOTS:/shots"} ${more[@]+"${more[@]}"} -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${1:-old}" <tools/net-test.py
