#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# Build out/kernel.efi for a computer with a 64-bit x86 processor and UEFI. Needs clang, or GCC
# for that processor, and python3.
# For tests: FAULT=1 to 4 does something forbidden after a second, HARM=1 lets harmful
# programs try, PRESS=4 presses the button after a second and lets it go in second 4, STRESS=1
# gives each program only 50 microseconds at a time, SECONDS_=n runs n seconds instead of 5.
# OUT=folder/out puts everything there, so that several versions can be built side by side.
set -eu; cd "$(dirname "$0")"; o=${OUT:-out}; mkdir -p "$o"
cc=${CC:-}; [ -n "$cc" ] || { clang --version >/dev/null 2>&1 && cc="clang -target x86_64-unknown-none-elf -fdirect-access-external-data" || cc=gcc; }
[ "$o/logo.bin" -nt ../nexus-6p/logo.png ] || python3 ../nexus-6p/picture.py ../nexus-6p/logo.png "$o/logo.bin"
for p in button counter sums; do python3 ../core/make.py ../programs/$p.txt "$o/$p.bin" >/dev/null; done
python3 ../programs/all-bad.py ../programs/bad-*.txt >"$o/bad.bin"
parts=()
for f in *.S *.c ../core/{check.c,translate-x86-64.c,run.c,first.c,words.c,files.S}; do
    n=${f##*/}; parts+=("$o/${n%.*}.o")
    $cc -c -DFAULT="${FAULT:-0}" -DSECONDS="${SECONDS_:-5}" ${HARM:+-DHARM} ${PRESS:+-DPRESS=$PRESS} ${STRESS:+-DPIECE=50} -std=gnu11 -O2 -Wall -Wextra -Werror \
        -ffreestanding -fpie -fno-stack-protector -fno-asynchronous-unwind-tables -fno-builtin -mno-red-zone -mgeneral-regs-only \
        -I. -Wa,-I"$o" -o "$o/${n%.*}.o" "$f"
done
python3 efi.py "$o/kernel.efi" "${parts[@]}"
