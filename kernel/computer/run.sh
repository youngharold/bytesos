#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# run.sh [NAME]   start out/kernel.efi in a virtual computer. Needs Docker with QEMU, OVMF and
# mtools, and for OLD=1, the start from an old BIOS, SeaBIOS and the parts of GRUB for it.
# The log goes to out/NAME.txt, the screen after PICTURE_AT seconds to out/NAME.ppm.
# KEYS="sendkey spc,picture,mouse_move 0 9" is typed as soon as the kernel is ready. MODEL is the
# processor, CORES how many, MEMORY in MB, SIZE of the screen, EXTRA more words for QEMU.
# HOME_="ping=100 send=100" puts a network card in, CARD says more about it, and home.py at the other
# end of its cable. When that has finished, Esc is pressed.
set -eu; cd "$(dirname "$0")"; o=${OUT:-out}; n=${1:-run}; mkdir -p "$o"; full=$(cd "$o"; pwd); : >"$o/$n.txt"
docker run --rm --network none -v "$full:/o" -v "$PWD/home.py:/home.py:ro" -e home="${HOME_:-}" -e card="${CARD:-}" -e n="$n" -e at="${PICTURE_AT:-12}" -e most="${MOST:-60}" -e model="${MODEL:-max}" \
    -e old="${OLD:-}" -e keys="${KEYS:-}" -e cores="${CORES:-1}" -e memory="${MEMORY:-256}" -e size="${SIZE:-1024x768x32}" -e extra="${EXTRA:-}" "${QEMU:-bytesos-plug:1}" bash -euc '
    d=$(mktemp -d); firmware=
    if [ -n "$old" ]; then
        printf "%s\n" "set root=(hd0,msdos1)" "set gfxpayload=$size,auto" "linux /kernel" boot >$d/cfg
        grub-mkimage -O i386-pc -d /pc/usr/lib/grub/i386-pc -p / -c $d/cfg -o $d/core biosdisk part_msdos fat linux all_video
        truncate -s 40M $d/part; mformat -i $d/part -h 255 -s 63 -H 2048 -F ::; mcopy -i $d/part /o/kernel.efi ::/kernel
        python3 -c "
import struct
b = bytearray(open(\"/pc/usr/lib/grub/i386-pc/boot.img\", \"rb\").read()); core = open(\"$d/core\", \"rb\").read(); part = open(\"$d/part\", \"rb\").read()
b[0x5c:0x64] = struct.pack(\"<Q\", 1); b[0x66:0x68] = b\"\x90\x90\"
b[0x1be:0x200] = struct.pack(\"<B3sB3sII\", 0x80, b\"\xfe\xff\xff\", 12, b\"\xfe\xff\xff\", 2048, len(part) // 512) + bytes(48) + b\"\x55\xaa\"
open(\"$d/disk\", \"wb\").write(b + core + bytes(2047 * 512 - len(core)) + part)"
    else
        cp /usr/share/OVMF/OVMF_VARS_4M.fd $d/v
        firmware="-drive if=pflash,format=raw,unit=0,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd -drive if=pflash,format=raw,unit=1,file=$d/v"
        truncate -s 34M $d/disk; mformat -i $d/disk -F ::; mmd -i $d/disk ::EFI ::EFI/BOOT; mcopy -i $d/disk /o/kernel.efi ::EFI/BOOT/BOOTX64.EFI
    fi
    if [ -n "$home" ]; then
        python3 -I /home.py $d/cable $home >/o/$n.home 2>&1 & them=$!
        until [ -S $d/cable ]; do sleep 0.1; done
        extra="$extra -netdev stream,id=n,server=off,addr.type=unix,addr.path=$d/cable -device virtio-net-pci,netdev=n,mac=52:54:00:12:34:57,romfile=$card"
    fi
    mkfifo $d/in; (
        if [ -n "$home" ]; then
            while kill -0 $them 2>/dev/null; do sleep 0.2; done; echo "screendump /o/$n.ppm"; sleep 0.3; echo "sendkey esc"
        elif [ -n "$keys" ]; then
            until grep -aq "^program 0" /o/$n.txt; do sleep 0.2; done; sleep 0.5
            IFS=,; for k in $keys; do [ "$k" != picture ] || { k="screendump /o/$n.ppm"; sleep 0.5; }; echo "$k"; sleep 0.3; done
        else sleep $at; echo "screendump /o/$n.ppm"; fi; sleep $most) >$d/in &
    nice timeout $most qemu-system-x86_64 -machine q35 -cpu $model -smp $cores -m $memory -nic none -display none $firmware $extra \
        -drive format=raw,file=$d/disk -serial file:/o/$n.txt -monitor stdio -no-reboot <$d/in >/dev/null && echo "QEMU has ended by itself" >>/o/$n.txt || true'
[ -z "${HOME_:-}" ] || cat "$o/$n.home"
tr -d "\r" <"$o/$n.txt" | sed -n "/Bytes Kernel/,\$p"
