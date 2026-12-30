#!/bin/bash
# Somebody at the keyboard of a virtual computer sets it up, without another
# computer that does it for them.
#   tools/setup-test.sh old|new|secure|small    BytesOS goes onto its disk, from the stick of a home
#   tools/setup-test.sh old|new|secure bare     a stick without a name: a home is let in at the keyboard
#   tools/setup-test.sh old wifi                no cable either: a Wi-Fi is chosen at the keyboard
#   tools/setup-test.sh old|new ai MODEL.gguf   the stick carries a small AI model as well
#   tools/setup-test.sh old|new strong          it asks a stronger AI in a pretended internet
#   tools/setup-test.sh old|new make            a stronger AI writes small programs for somebody
#   tools/setup-test.sh old|new given           small programs come from the phone and from home
#   tools/setup-test.sh old|new windows         it looks at a Windows that has troubles
#   tools/setup-test.sh old|new files           home gets a copy of the files on its disk
#   tools/setup-test.sh old|new|dying usb       they go onto a USB drive, $SHOTS/usb.img if there is one.
#                                               "dying" has a disk that cannot read some places
#   tools/setup-test.sh old|new|dying repair    the Windows there has lost its first sector and gets it back
#   tools/setup-test.sh old|new mark            the file system there had errors, and Windows shall check it
#   tools/setup-test.sh old|new touch           nobody uses anything but a finger on its screen
#   tools/setup-test.sh left|right|tall touch   the same on tablets whose screen is built in on its side.
#                                               The kernel does not know that about the last one
#   tools/setup-test.sh new list [fixed]        the computer has forgotten its Windows. "fixed": it finds
#                                               something to start on that disk all the same
#   tools/setup-test.sh old|new|secure copy [alone|air|wrong|mind MODEL.gguf]   the phone puts BytesOS on it with nobody's
#                                               help, goes, and sees it again in the house. "alone": it obeys
#                                               that phone. "air": it has no cable and gets the phone's Wi-Fi.
#                                               "wrong": with a wrong key. "mind": its small AI goes along,
#                                               also to a computer that has BytesOS already. MEMORY=1500: a small one
# "small" has so little memory that there is only the page of text. Pictures of its
# screen go to $SHOTS
set -eu
cd "$(dirname "$0")/.."
more=(); shots=${SHOTS:-build/shots}; mkdir -p "$shots"; shots=$(cd "$shots" && pwd)
case "${2:-}" in
bare) test=invite ;;
strong) test=strong ;;
make) test=make ;;
given) test=given ;;
copy) test=copy; case "${3:-}" in
    alone) more=(-e ALONE=yes) ;; # it obeys the phone, which hands it over to home at the end
    mind) f=$(mktemp -d "$PWD/build/mind.XXXXXX"); trap 'rm -rf "${f:?}"' EXIT; more=(-v "$f:/mind:ro")
        for p in "${PROGRAMS:-out}"/llama-pc-v[23] "$4"; do cp -c "$p" "$f/" 2>/dev/null || cp "$p" "$f/"; done; (cd "$f" && shasum -a 256 -- * >sums) ;;
    air | wrong) more=(-e "AIR=$([ $3 = air ] && echo right || echo wrong)"); mkdir -p build/wifi
        (cd wifi && GOTOOLCHAIN=local GOPROXY=off GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "${GOROOT:+$GOROOT/bin/}go" build -tags router -trimpath -ldflags "-s -w" -o ../build/wifi/try ./try) ;;
    esac
    (cd start && GOTOOLCHAIN=local GOPROXY=off GOOS=linux GOARCH="${ARCH:-arm64}" CGO_ENABLED=0 "${GOROOT:+$GOROOT/bin/}go" test -c -o ../build/plug/cable.test .) ;;
touch) test=touch ;;
windows) test=check; [ -s build/windows/ill.img ] || tools/windows-test.sh ill ;;
list) test=list; more=(-e "FIXED=${3:-}"); [ -s build/windows/ill.img ] || tools/windows-test.sh ill ;;
repair) test=mend; [ -s build/windows/ill.img ] || tools/windows-test.sh ill ;;
mark) test=mark; [ -s build/windows/awake.img ] || tools/windows-test.sh awake ;;
files | usb) test=save; [ $2 = files ] || test=usb; [ -s build/windows/said ] || tools/windows-test.sh ;;
wifi) test=air; mkdir -p build/wifi; go=${GOROOT:+$GOROOT/bin/}go
    (cd wifi && GOTOOLCHAIN=local GOPROXY=off GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$go" build -tags router -trimpath -ldflags "-s -w" -o ../build/wifi/try ./try) ;;
ai) test=brain; f=$(mktemp -d "$PWD/build/ai.XXXXXX"); trap 'rm -rf "${f:?}"' EXIT; tools/make-stick.sh - "$f/stick.img" "$3"; more=(-v "$f/stick.img:/m/stick.img:ro" -e IMAGE=/m/stick.img) ;;
*) test=setup ;;
esac
docker run --rm -i --network none --cpus "${CPUS:-3}" --cap-add NET_ADMIN --device /dev/net/tun --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 \
    -e MEMORY -v "$PWD:/w:ro" -v "$shots:/shots" ${more[@]+"${more[@]}"} "${PLUG_BUILDER:-bytesos-plug:1}" python3 - "${1:-old}" <"tools/$test-test.py"
