#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# Build out/kernel.img for the Nexus 6P. Needs Docker.
# DTB=file is the device tree of this phone. Its start program wants to see one
# before it hands over; the kernel does not read it yet.
# For tests: FAULT=1 to 5 does something forbidden, 6 asks a part of the chip that
# is off (NOTE=1 only writes such an error down and goes on), 7 does not feed the second watchdog (with SECONDS_=200), MEASURE=1 measures the
# power of the ways to rest when the cable is pulled, RACE=1 lets an alarm come while a core
# goes off, HARM=1 lets harmful programs try, STRESS=1 gives each program only 50
# microseconds at a time, ORDER=1 switches the supply of the touch chip on,
# SECONDS_=n runs n seconds instead of 20.
set -eu; cd "$(dirname "$0")"; mkdir -p out
[ -e "${DTB:?the device tree of the phone, see README.md}" ]; cp "$DTB" out/phone.dtb
docker run --rm --network none -e FAULT -e MEASURE -e HARM -e STRESS -e RACE -e ORDER -e NOTE -e SECONDS_ -v "$PWD/..:/kernel" "${BUILDER:-second-shift-builder:1}" bash -euc 'cd /kernel/nexus-6p
    [ out/logo.bin -nt logo.png ] || python3 picture.py logo.png out/logo.bin
    how="-DFAULT=${FAULT:-0} -DSECONDS=${SECONDS_:-20} ${MEASURE:+-DMEASURE} ${HARM:+-DHARM} ${STRESS:+-DPIECE=50} ${RACE:+-DRACE} ${ORDER:+-DORDER} ${NOTE:+-DNOTE} -std=gnu11 -O2 -Wall -Wextra -Werror
        -ffreestanding -fno-pic -fno-stack-protector -fno-asynchronous-unwind-tables -fno-tree-loop-distribute-patterns
        -mfix-cortex-a53-835769 -mgeneral-regs-only -mstrict-align -ffixed-x18"
    for p in button counter sums; do python3 ../core/make.py ../programs/$p.txt out/$p.bin; done
    python3 ../programs/all-bad.py ../programs/bad-*.txt >out/bad.bin
    rm -f out/*.o
    for f in *.S *.c ../core/check.c ../core/translate-arm64.c ../core/run.c ../core/card.c ../core/first.c ../core/words.c ../core/files.S; do
        n=${f##*/}; gcc -c $how -I. -Wa,-Iout -o out/${n%.*}.o $f
    done
    ld -T kernel.ld --fix-cortex-a53-843419 --build-id=none -z max-page-size=4096 --no-warn-rwx-segments -Map out/kernel.map -o out/kernel.elf out/*.o
    objcopy -O binary out/kernel.elf out/kernel.bin
    gzip -9nc out/kernel.bin >out/kernel.gz; cat out/phone.dtb >>out/kernel.gz; gzip -nc </dev/null >out/empty
    mkbootimg --header_version 0 --pagesize 4096 --base 0 --kernel_offset 0x8000 --ramdisk_offset 0x02000000 \
        --tags_offset 0x01e00000 --kernel out/kernel.gz --ramdisk out/empty --cmdline bytesos --output out/kernel.img'
ls -l out/kernel.bin out/kernel.img
