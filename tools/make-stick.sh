#!/bin/bash
# An image for a USB stick, for old computers without the phone. It is the same
# drive that the phone shows, and one more line in it says whose it is. The
# computer that starts from it opens its door on its own network cable to this
# one home and stays silent to everybody else.
#   tools/make-stick.sh NAME STICK.IMG [WIFI]
# NAME is what out/reach name says. WIFI is a file from out/reach wifi-file, for a
# computer without a network cable. Whoever has such a stick can use that Wi-Fi.
set -eu
cd "$(dirname "$0")/.."
[ $# = 2 ] || [ $# = 3 ] && [[ "$1" =~ ^[A-Za-z0-9_-]{43}$ ]] || { sed -n '2,9s/^# *//p' "$0"; exit 2; }
f=$(mktemp -d); trap 'rm -rf "${f:?}"' EXIT
cp out/plug.img "$f/stick.img"; echo "set whose=plug.home=$1" >"$f/home.cfg"
[ $# = 2 ] || cp "$3" "$f/wifi.cpio"
docker run --rm --network none -v "$f:/f" "${PLUG_BUILDER:-bytesos-plug:1}" sh -c 'cd /f && mcopy -i stick.img@@1M home.cfg $(ls wifi.cpio 2>/dev/null) ::/'
mv "$f/stick.img" "$2"; ls -l "$2"
