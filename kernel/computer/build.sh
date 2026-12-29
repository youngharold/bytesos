#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# Build out/kernel.efi for a computer with a 64-bit x86 processor, with UEFI or an old BIOS.
# Needs clang, or GCC for that processor, and python3.
# TRY=1 makes the version for the plug: the log is on the screen as well, it runs 60 seconds.
# For tests: FAULT=1 to 4 does something forbidden after a second, 5 hangs at the start, HARM=1 lets harmful
# programs try, PRESS=4 presses the button after a second and lets it go in second 4, STRESS=1
# gives each program only 50 microseconds at a time, SECONDS_=n runs n seconds instead of 5,
# FIVE=1 begins with a map of five levels when it starts from an old BIOS, BARE=1 does not find
# the tables of the firmware, DEAF=1 loses its alarm, KILL=n ends the driver of the network card n times
# while a file arrives, at moments that depend on SEED, SICK=1 makes the card stop after every 500 packets.
# OUT=folder/out puts everything there, so that several versions can be built side by side.
set -eu; cd "$(dirname "$0")"; o=${OUT:-out}; mkdir -p "$o"
cc=${CC:-}; [ -n "$cc" ] || { clang --version >/dev/null 2>&1 && cc="clang -target x86_64-unknown-none-elf -fdirect-access-external-data" || cc=gcc; }
[ "$o/logo.bin" -nt ../nexus-6p/logo.png ] || python3 ../nexus-6p/picture.py ../nexus-6p/logo.png "$o/logo.bin"
python3 letters.py ../../start/letters.png ../../start/letters.json "$o/letters.bin"
for p in button counter sums network talk; do python3 ../core/make.py ../programs/$p.txt "$o/$p.bin" >/dev/null; done
for p in vain claims; do python3 ../core/make.py ../programs/bad-card-$p.txt "$o/$p.bin" >/dev/null; done
python3 ../programs/all-bad.py ../programs/bad-*.txt >"$o/bad.bin"
seconds=${SECONDS_:-5}; [ -z "${TRY:-}" ] || seconds=${SECONDS_:-60}
parts=()
for f in *.S *.c ../core/{check.c,translate-x86-64.c,run.c,card.c,first.c,words.c,files.S}; do
    n=${f##*/}; parts+=("$o/${n%.*}.o")
    $cc -c -DFAULT="${FAULT:-0}" -DSECONDS="$seconds" -DPROGRAMS=5 ${KILL:+-DKILL=$KILL} ${SEED:+-DSEED=$SEED} ${SICK:+-DSICK} ${TRY:+-DTRY} ${FIVE:+-DFIVE} ${BARE:+-DBARE} ${DEAF:+-DDEAF} ${HARM:+-DHARM} ${PRESS:+-DPRESS=$PRESS} ${STRESS:+-DPIECE=50} -std=gnu11 -O2 -Wall -Wextra -Werror \
        -ffreestanding -fpie -fno-stack-protector -fno-asynchronous-unwind-tables -fno-builtin -mno-red-zone -mgeneral-regs-only \
        -I. -Wa,-I"$o" -o "$o/${n%.*}.o" "$f"
done
python3 efi.py "$o/kernel.efi" "${parts[@]}"
