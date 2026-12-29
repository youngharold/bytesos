#!/bin/bash
# Try BytesOS without an old computer: a virtual one, with its screen and its
# keyboard in your browser. Its disk is a file and stays until you delete it.
#   tools/try.sh [STICK.IMG]
# STICK.IMG is what it starts from, out/plug.img without one. With a small AI model on
# it (tools/make-stick.sh) it also answers questions.
# Then open http://localhost:4180. AT=0.0.0.0 lets other devices in your house see it
# too, PORT is another number, MEMORY how many MB it has, and DISK the file of its disk.
# ONLINE=1 lets it into your network and the internet, so it can ask a stronger AI. A key
# that you type on that page goes through your house without a lock: use one with a limit.
# WINDOWS=1 puts a pretended Windows with troubles on its disk, and a USB drive beside it:
# check that Windows, save its files, and let it mend its disk.
set -eu
cd "$(dirname "$0")/.."
[ "${1:-}" != --help ] && [ $# -le 1 ] || { sed -n '2,13s/^# *//p' "$0"; exit 2; }
stick=${1:-out/plug.img}; disk=${DISK:-build/try/disk.img}; mkdir -p "$(dirname "$disk")"
[ -f "$stick" ] || { echo "there is no $stick, tools/build-plug.sh makes one"; exit 1; }
[ -f "$disk" ] || { : >"$disk"; python3 -c 'import os, sys; os.truncate(sys.argv[1], 8 << 30)' "$disk"; }
usb=()
if [ -n "${WINDOWS:-}" ]; then
    disk=build/try/windows.img; stock=build/try/usb.img
    [ -s build/windows/awake.img ] || tools/windows-test.sh awake
    [ -f "$disk" ] || python3 - build/windows/awake.img "$disk" <<'END'
import os, struct, sys
b = open(sys.argv[1], "rb").read()
with open(sys.argv[2], "wb") as f: # one part, from the first megabyte on
    f.truncate(2 << 30); f.seek(446); f.write(struct.pack("<B3xB3xII", 0, 7, 2048, len(b) // 512) + bytes(48) + b"\x55\xaa"); f.seek(1 << 20); f.write(b)
END
    [ -f "$stock" ] || { python3 -c 'import os, sys; open(sys.argv[1], "wb").truncate(1 << 30)' "$stock"
        docker run --rm --network none -v "$PWD/$stock:/usb.img" "${PLUG_BUILDER:-bytesos-plug:1}" mkfs.vfat -F 32 -n MY-DRIVE /usb.img >/dev/null; }
    usb=(-v "$PWD/$stock:/usb.img")
fi
full() { echo "$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"; }
fast=(); [ ! -w /dev/kvm ] || [ "$(uname -m)" != x86_64 ] || fast=(--device /dev/kvm)
echo "The computer is at http://localhost:${PORT:-4180}. Ctrl+C takes it away, its disk stays in $disk"
exec docker run --rm -i --init --cpus "${CPUS:-4}" --memory "$((${MEMORY:-2048} + 1024))m" -p "${AT:-127.0.0.1}:${PORT:-4180}:4180" ${fast[@]+"${fast[@]}"} ${usb[@]+"${usb[@]}"} -e EAST="$(python3 -c 'import time; print(time.localtime().tm_gmtoff)')" -e MEMORY="${MEMORY:-2048}" -e ONLINE="${ONLINE:-}" \
    -v "$PWD/tools:/tools:ro" -v "$(full "$stick"):/stick.img:ro" -v "$(full "$disk"):/disk.img" "${PLUG_BUILDER:-bytesos-plug:1}" python3 -u /tools/try.py
