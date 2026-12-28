#!/bin/bash
# The finished helper.exe in Wine and the finished phone program, each in a
# container of its own, on a network that looks like the cable: the helper has to
# find the phone's card by its address, call, compare digits and work.
# Needs Docker and an image with Wine (WINE_IMAGE), after build.sh. For the amd64
# program: WINE_PC=image HELPER=helper-amd64.exe, and GODEBUG=asyncpreemptoff=1 if
# that image runs in the emulator of an ARM Mac, which otherwise stops the program.
set -eu
cd "$(dirname "$0")/../out/helper"
img=${WINE_IMAGE:-bytesos-wine:1}; pc=${WINE_PC:-$img}; exe=${HELPER:-helper-arm64.exe}; n=bytesos-cable-$$; out=$(mktemp -d)
trap 'docker rm -f $n-phone $n-pc >/dev/null 2>&1; docker network rm $n >/dev/null 2>&1; rm -rf "$out"' EXIT
docker network create --internal --ipv6 $n >/dev/null
say() { for s in "$@"; do sleep 1; echo "$s"; done; }
(sleep 2; say y "look system" "look space" "look load" "look nonsense" "fix autostart x off" "fix network" n report "everything It is slow." n \
    scripts y 'answer {"cause":"a try","steps":[{"do":"look","name":"space"},{"do":"script","script":{"for":"nothing","text":"Get-Date","minutes":1}}]}' y y; sleep 12; echo end) |
    docker run --rm -i --name $n-phone --network $n --mac-address 02:62:79:74:65:02 -v "$PWD:/h:ro" "$img" sh -c 'timeout 55 /h/phone -card eth0 -records /tmp/r; ls /tmp/r; zcat /tmp/r/*' >"$out/phone" 2>&1 &
sleep 1
(sleep 4; echo y; sleep 8; for i in $(seq 12); do echo SCRIPTS; sleep 2; done) | docker run --rm -i --name $n-pc --network $n --mac-address 02:62:79:74:65:01 -v "$PWD:/h:ro" ${GODEBUG:+-e GODEBUG="$GODEBUG"} "$pc" \
    sh -c "timeout 55 wine /h/$exe; ls -d /w/drive_c/windows/*emp/bytesos-* 2>/dev/null && echo SOMETHING STAYS" >"$out/pc" 2>&1 &
wait
echo "=== phone"; tr -d '\r' <"$out/phone"; echo "=== computer"; tr -d '\r' <"$out/pc"
a=$(tr -d '\r' <"$out/phone" | grep -oE '^ +[0-9]{3} [0-9]{3}$' | tr -d ' '); b=$(tr -d '\r' <"$out/pc" | grep -oE '^ +[0-9]{3} [0-9]{3}$' | tr -d ' ')
[ -n "$a" ] && [ "$a" = "$b" ] && grep -q 'free of' "$out/phone" && grep -q '== How to answer' "$out/phone" && grep -q 'THIS IS A SCRIPT' "$out/phone" &&
    grep -q '| Get-Date' "$out/pc" && grep -q Finished "$out/pc" && ! grep -q "SOMETHING STAYS" "$out/pc" && echo "GOOD: the same digits, answers and a goodbye" || { echo "NOT GOOD"; exit 1; }
