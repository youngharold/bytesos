#!/bin/bash
# Build out/kernel.img for the Nexus 6P. Needs Docker.
# DTB=file is the device tree of this phone. Its start program wants to see one
# before it hands over; the kernel does not read it yet.
# FAULT=1, 2 or 3 builds one that does something forbidden after a second, for tests.
set -eu; cd "$(dirname "$0")"; mkdir -p out
[ -e "${DTB:?the device tree of the phone, see README.md}" ]; cp "$DTB" out/phone.dtb
docker run --rm --network none -e FAULT -v "$PWD:/k" "${BUILDER:-second-shift-builder:1}" bash -euc 'cd /k
    python3 picture.py logo.png out/logo.bin
    gcc -DFAULT="${FAULT:-0}" -nostdlib -static -Wl,-Ttext=0,--build-id=none,-z,max-page-size=4096 -o out/kernel.elf start.S
    objcopy -O binary -j .text out/kernel.elf out/kernel.bin
    [ $(stat -c %s out/kernel.bin) -le $((0x200000 - 0x80000 - 4 * 4096)) ] || { echo "it no longer fits into the first 2 MB"; exit 1; }
    gzip -9nc out/kernel.bin >out/kernel.gz; cat out/phone.dtb >>out/kernel.gz; gzip -nc </dev/null >out/empty
    mkbootimg --header_version 0 --pagesize 4096 --base 0 --kernel_offset 0x8000 --ramdisk_offset 0x02000000 \
        --tags_offset 0x01e00000 --kernel out/kernel.gz --ramdisk out/empty --cmdline bytesos --output out/kernel.img'
ls -l out/kernel.bin out/kernel.img
