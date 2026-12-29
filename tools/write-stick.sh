#!/bin/bash
# Write an image onto a USB stick, on a Mac. Everything on the stick is lost.
# Without --write it only looks and says what would happen.
#   tools/write-stick.sh STICK.IMG disk7 [--write]     the name comes from: diskutil list external physical
set -eu
[ $# -ge 2 ] && [ -s "$1" ] && [[ "$2" =~ ^disk[0-9]+$ ]] || { sed -n "2,4s/^# *//p" "$0"; exit 2; }
img=$1; d=$2; info=$(mktemp); trap "rm -f \"${info:?}\"" EXIT
diskutil info -plist "$d" >"$info"
ask() { plutil -extract "$1" raw -o - "$info" 2>/dev/null || echo "?"; }
size=$(ask TotalSize); need=$(stat -f %z "$img")
# Only a whole disk that is outside, on USB, can be taken out, and is no large backup disk
[ "$(ask WholeDisk)" = true ] && [ "$(ask Internal)" = false ] && [ "$(ask BusProtocol)" = USB ] && [ "$(ask VirtualOrPhysical)" = Physical ] &&
    [ "$(ask RemovableMedia)" = true ] || { echo "$d is no USB stick, I do not touch it"; exit 1; }
[ "$size" -ge "$need" ] && [ "$size" -le 137438953472 ] || { echo "$d has $((size / 1000000000)) GB, I write only on sticks up to 128 GB"; exit 1; }
echo "$d: $(ask MediaName), $((size / 1000000000)) GB. On it now:"; diskutil list "$d" | tail -n +2
[ "${3:-}" = --write ] || { echo "Nothing was changed. With --write everything on it is lost."; exit 0; }
diskutil unmountDisk "$d"
sudo dd if="$img" of="/dev/r$d" bs=1m 2>/dev/null; sync
# Read it back: a worn or false stick says yes to everything
[ "$(sudo head -c "$need" "/dev/r$d" | shasum -a 256 | cut -c1-64)" = "$(shasum -a 256 <"$img" | cut -c1-64)" ] || { echo "the stick gives back something else, take another one"; exit 1; }
diskutil eject "$d"; echo "The stick is ready."
