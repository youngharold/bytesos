#!/bin/bash
# Our Wi-Fi station in a virtual computer with two simulated radios. The other one
# is a pretended router: a wrong password, the right one, data, thrown out, router gone.
#   tools/wifi-test.sh
set -eu
cd "$(dirname "$0")/.."
go=${GO:-go}; mkdir -p build/wifi
(cd wifi && "$go" vet . && "$go" test . && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "$go" build -tags router -trimpath -ldflags "-s -w" -o ../build/wifi/try ./try)
docker run --rm -i --network none --cpus "${CPUS:-2}" -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" bash -s <<'IN'
set -eu
w=$(mktemp -d); cd "$w"; k=$(ls /pc/usr/lib/modules); mkdir -p root m/lib
cp -r /pc/usr/lib/modules m/lib/; depmod -b m "$k"
for x in ccm ctr cmac gcm mac80211_hwsim; do modprobe -d "$w/m" -S "$k" --show-depends $x 2>/dev/null || true; done | awk '$1=="insmod" && !seen[$2]++ {print $2}' >list
n=0; while read -r f; do n=$((n + 1)); o=$(printf "%03d-%s" $n "$(basename "${f%.xz}")"); xz -dc "$f" >"root/$o"; echo "$o"; done <list >root/order
cp /w/build/wifi/try root/init; (cd root; find . | cpio -o -H newc --quiet) >i
timeout "${LONG:-150}" qemu-system-x86_64 -accel tcg,thread=multi -smp 2 -m 512 -nographic -nic none -no-reboot -kernel "/pc/boot/vmlinuz-$k" -initrd i \
    -append "console=ttyS0 quiet loglevel=4 panic=1" </dev/null 2>&1 | tr -d '\r' | grep -av "^$" | tail -60 | tee out
grep -qx PASS out
IN
