#!/bin/bash
# Build out/kernel.img for the Nexus 6P. Needs Docker.
# DTB=file is the device tree of this phone. Its start program wants to see one
# before it hands over; the kernel does not read it yet.
set -eu; cd "$(dirname "$0")"; mkdir -p out
[ -e "${DTB:?the device tree of the phone, see README.md}" ]; cp "$DTB" out/phone.dtb
docker run --rm --network none -v "$PWD:/k" "${BUILDER:-second-shift-builder:1}" bash -euc 'cd /k
    python3 picture.py logo.png out/logo.bin
    gcc -nostdlib -static -Wl,-Ttext=0,--build-id=none,-z,max-page-size=4096 -o out/kernel.elf start.S
    objcopy -O binary -j .text out/kernel.elf out/kernel.bin
    gzip -9nc out/kernel.bin >out/kernel.gz; cat out/phone.dtb >>out/kernel.gz; gzip -nc </dev/null >out/empty
    mkbootimg --header_version 0 --pagesize 4096 --base 0 --kernel_offset 0x8000 --ramdisk_offset 0x02000000 \
        --tags_offset 0x01e00000 --kernel out/kernel.gz --ramdisk out/empty --cmdline bytesos --output out/kernel.img'
ls -l out/kernel.bin out/kernel.img
