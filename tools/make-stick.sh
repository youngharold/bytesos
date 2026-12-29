#!/bin/bash
# An image for a USB stick, for old computers without the phone. It is the same
# drive that the phone shows, and one more line in it says whose it is. The
# computer that starts from it opens its door on its own network cable to this
# one home and stays silent to everybody else.
#   tools/make-stick.sh NAME STICK.IMG     NAME is what out/reach name says
set -eu
cd "$(dirname "$0")/.."
[ $# = 2 ] && [[ "$1" =~ ^[A-Za-z0-9_-]{43}$ ]] || { sed -n '2,7s/^# *//p' "$0"; exit 2; }
f=$(mktemp -d); trap 'rm -rf "${f:?}"' EXIT
cp out/plug.img "$f/stick.img"; echo "set whose=plug.home=$1" >"$f/home.cfg"
docker run --rm --network none -v "$f:/f" "${PLUG_BUILDER:-bytesos-plug:1}" mcopy -i /f/stick.img@@1M /f/home.cfg ::/
mv "$f/stick.img" "$2"; ls -l "$2"
