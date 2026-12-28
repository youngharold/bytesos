#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# run.sh [NAME]   start out/kernel.efi in a virtual computer. Needs Docker with QEMU, OVMF and
# mtools. The log goes to out/NAME.txt, the screen after PICTURE_AT seconds to out/NAME.ppm
set -eu; cd "$(dirname "$0")"; o=${OUT:-out}; n=${1:-run}; mkdir -p "$o"; full=$(cd "$o"; pwd)
docker run --rm --network none -v "$full:/o" -e n="$n" -e at="${PICTURE_AT:-12}" -e most="${MOST:-60}" -e model="${MODEL:-max}" "${QEMU:-bytesos-plug:1}" bash -euc '
    d=$(mktemp -d); cp /usr/share/OVMF/OVMF_VARS_4M.fd $d/v
    truncate -s 34M $d/disk; mformat -i $d/disk -F ::; mmd -i $d/disk ::EFI ::EFI/BOOT; mcopy -i $d/disk /o/kernel.efi ::EFI/BOOT/BOOTX64.EFI
    mkfifo $d/in; (sleep $at; echo "screendump /o/$n.ppm"; sleep $most) >$d/in &
    nice timeout $most qemu-system-x86_64 -machine q35 -cpu $model -m 256 -nic none -display none \
        -drive if=pflash,format=raw,unit=0,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd -drive if=pflash,format=raw,unit=1,file=$d/v \
        -drive format=raw,file=$d/disk -serial file:/o/$n.txt -monitor stdio -no-reboot <$d/in >/dev/null || true'
tr -d "\r" <"$o/$n.txt" | sed -n "/Bytes Kernel/,\$p"
