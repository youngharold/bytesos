#!/bin/bash
# Write an image onto a USB stick, on a Mac. Everything on the stick is lost.
# Without --write it only looks and says what would happen.
#   tools/write-stick.sh STICK.IMG disk7 [--write]     the name comes from: diskutil list external physical
set -eu
[ $# -ge 2 ] && [ -s "$1" ] && [[ "$2" =~ ^disk[0-9]+$ ]] || { sed -n "2,4s/^# *//p" "$0"; exit 2; }
img=$1; d=$2; info=$(mktemp); trap 'rm -f "${info:?}"' EXIT
need=$(stat -f %z "$img"); sum=$(shasum -a 256 <"$img" | cut -c1-64)
[ $((need % 1048576 % 512)) = 0 ] || { echo "$img is no image of a stick"; exit 1; }
ask() { plutil -extract "$1" raw -o - "$info" 2>/dev/null || echo "?"; }
# Only a whole disk that is outside, on USB, can be taken out, and is no large backup disk
look() {
    diskutil info -plist "$d" >"$info" || { echo "there is no $d"; exit 1; }
    size=$(ask TotalSize)
    [ "$(ask WholeDisk)" = true ] && [ "$(ask Internal)" = false ] && [ "$(ask BusProtocol)" = USB ] && [ "$(ask VirtualOrPhysical)" = Physical ] &&
        [ "$(ask RemovableMedia)" = true ] || { echo "$d is no USB stick, I do not touch it"; exit 1; }
    [ "$size" -ge "$need" ] && [ "$size" -le 137438953472 ] || { echo "$d has $((size / 1000000000)) GB, I write only on sticks up to 128 GB"; exit 1; }
    what="$(ask MediaName), $size bytes, $(ask DeviceTreePath)"
}
look; first=$what
echo "$d: $(ask MediaName), $((size / 1000000000)) GB. On it now:"; diskutil list "$d" | tail -n +2
[ "${3:-}" = --write ] || { echo "Nothing was changed. With --write everything on it is lost."; exit 0; }
sudo -v    # the question for the password can take minutes, and somebody may change the stick meanwhile
look; [ "$what" = "$first" ] || { echo "that is another stick now, I do not touch it"; exit 1; }
diskutil unmountDisk "$d" >/dev/null
# As long as it is open for writing, the Mac does not mount it and puts nothing of its own on it.
# It is read back meanwhile: a worn or a false stick says yes to everything
got=$(sudo bash -c 'exec 3<>"$1" && dd if="$2" bs=1m >&3 && sync && dd if="$1" bs=1m count=$((($3 + 1048575) / 1048576)) | head -c "$3" | shasum -a 256 | cut -c1-64' - "/dev/r$d" "$img" "$need") ||
    { echo "Writing did not work. This stick is of no use now, try once more or take another one"; exit 1; }
[ "$got" = "$sum" ] || { echo "The stick gives back something else, take another one"; exit 1; }
diskutil eject "$d" >/dev/null; echo "The stick is ready."
