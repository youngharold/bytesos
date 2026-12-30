#!/bin/bash
# Load every driver of out/plug.img in a virtual computer, in the order in which BytesOS does it.
set -eu
cd "$(dirname "$0")/.."
if [ ! -e /pc ]; then
    (cd plug && GOOS=linux GOARCH=amd64 CGO_ENABLED=0 "${GO:-go}" test -c -o ../build/plug/drivers.test .)
    exec docker run --rm --pull never --network none --cpus "${CPUS:-3}" -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" bash /w/tools/drivers-test.sh </dev/null
fi
w=$(mktemp -d); mcopy -i "/w/out/plug.img@@1M" ::/plug/kernel ::/plug/system "$w/"
mkdir "$w/more"; cp /w/build/plug/drivers.test "$w/more/"; (cd "$w/more" && find . | cpio -o -H newc --quiet) >"$w/more.cpio"
cat "$w/system" "$w/more.cpio" >"$w/start"
timeout "${LONG:-280}" qemu-system-x86_64 -accel tcg,thread=multi -smp 2 -m 1024 -display none -no-reboot -nic none -serial file:"$w/said" -kernel "$w/kernel" -initrd "$w/start" \
    -append "console=ttyS0 loglevel=3 panic=5 rdinit=/drivers.test -- -test.v -test.run=^TestAllDrivers$" || true
tr -cd '\11\12\40-\176' <"$w/said" | grep -E "^before|BAD|ALL DRIVERS|panic|Oops|BUG" | head -60
grep -aq "ALL DRIVERS: .* 0 bad" "$w/said" && echo "PASS drivers" || { echo "FAIL drivers"; tail -c 1500 "$w/said"; exit 1; }
