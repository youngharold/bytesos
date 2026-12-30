#!/bin/bash
# Three virtual computers in one pretended house calculate one model together that none of them
# could have alone: a hub and two members. The same question as to a large computer, and the same
# words. Then one member is switched off in the middle of an answer, and comes back. Every instruction of theirs is played by another
# one, so all of it is slow, and says nothing about how fast real computers are.
#   tools/pool-test.sh MODEL.gguf
#   TIMES=5 MEMORY=1640 tools/pool-test.sh MODEL.gguf    with a pretended larger model, whose file
#   is longer than the memory of each of the three, see tools/larger-model.py
# The programs come from tools/build-llama-pc.sh, the drive and reach from tools/build-plug.sh
set -eu
cd "$(dirname "$0")/.."
programs=$(cd "${PROGRAMS:-out}" && pwd); model=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
docker run --rm -i --pull never --network none --cpus "${CPUS:-6}" -e "TIMES=${TIMES:-1}" -e "MEMORY=${MEMORY:-960}" -e "PLENTY=${PLENTY:-$((1024 * (${TIMES:-1} + 1)))}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -v "$PWD:/w:ro" -v "$programs:/m/programs:ro" -v "$model:/m/model.gguf:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - <tools/pool-test.py
