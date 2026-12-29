#!/bin/bash
# The reader of Windows disks against two others that we have not written. The driver of
# the kernel fills a disk in a virtual computer and says what is on it, and the reader of
# GRUB must understand it too. Then ours has to find the same.
set -eu
cd "$(dirname "$0")/.."
go=${GOROOT:+$GOROOT/bin/}go; w=$PWD/build/windows; mkdir -p "$w"; export GOTOOLCHAIN=local GOPROXY=off
cd windows; EMPTY=$w/disk.img "$go" test -count=1 -run Empty . ; GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$go" build -trimpath -o "$w/init" ./fill
docker run --rm -i --pull never --network none --cpus "${CPUS:-2}" -v "$w:/w" "${PLUG_BUILDER:-bytesos-plug:1}" bash -s <<'IN'
set -eu
mkdir -p /i/m; cp /w/init /i/init; chmod 755 /i/init; k=$(ls /pc/usr/lib/modules); i=1
for m in drivers/block/virtio_blk fs/ntfs3/ntfs3; do xz -dc "/pc/usr/lib/modules/$k/kernel/$m.ko.xz" >"/i/m/$i.ko"; i=$((i+1)); done
(cd /i; find . | cpio -o -H newc --quiet) >/tmp/initrd
timeout 100 qemu-system-x86_64 -cpu Nehalem -m 1024 -display none -no-reboot -nic none -serial file:/w/said -kernel /pc/boot/vmlinuz-* -initrd /tmp/initrd -append "console=ttyS0 quiet panic=-1 printk.time=1" -drive file=/w/disk.img,format=raw,if=virtio
grep -v "^F " /w/said | tr -d '\r' | tail -12; grep -q "^DONE" /w/said
grub-fstest /w/disk.img ls / | tr '\n' ' '; echo
# Files with holes are left out: there GRUB finds something else than the kernel
for f in packed-words packed-mixed pieces-a pieces-b; do grub-fstest /w/disk.img cat "/$f" | sha256sum | cut -d' ' -f1 | xargs -I{} grep "^F {} .*\"/$f\"" /w/said >/dev/null && echo "ok   GRUB reads $f like the kernel"; done
IN
FILLED=$w/disk.img SAID=$w/said "$go" test -count=1 -v -run Filled .
