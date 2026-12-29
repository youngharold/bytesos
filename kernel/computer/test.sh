#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# test.sh   everything in virtual computers, three at a time, in about a minute and a half: both ways to
# start, the button by keyboard and mouse, harmful programs, short turns, five faults, a network
# card, and computers of different age and size
set -u; cd "$(dirname "$0")"; mkdir -p out; bad=0
build() { mkdir -p "out/$1/out"; env $2 OUT="out/$1/out" ./build.sh >"out/$1/build" 2>&1 || { cat "out/$1/build"; echo "$1: did not build"; exit 1; }; }
wait_for() { while [ "$(jobs -rp | wc -l)" -ge "$1" ]; do sleep 0.1; done; }
run() {         # NAME BUILD VARIABLE=...
    local n=$1 b=$2; shift 2; mkdir -p "out/$n.run"; cp "out/$b/out/kernel.efi" "out/$n.run/"; wait_for 3
    env OUT="out/$n.run" MOST=50 PICTURE_AT=30 "$@" ./run.sh >"out/$n.log" 2>&1 &
}
want() { grep -q -- "$2" "out/$1.log" && echo "ok    $1: $2" || { echo "WRONG $1: $2"; bad=1; }; }
for b in "press:PRESS=9 SECONDS_=6" "harm:HARM=1 PRESS=3 SECONDS_=3" "stress:STRESS=1 SECONDS_=2" "both:HARM=1 PRESS=3 STRESS=1" "f1:FAULT=1" "f2:FAULT=2" "f3:FAULT=3" "f4:FAULT=4" "f5:FAULT=5" \
    "five:FIVE=1 HARM=1 PRESS=3 SECONDS_=3" "try:TRY=1 SECONDS_=15" "bare:TRY=1 BARE=1 SECONDS_=15" "deaf:DEAF=1 PRESS=3 SECONDS_=4" "net:SECONDS_=45" "net-bad:HARM=1 SECONDS_=45" "net-kill:KILL=100 SECONDS_=45" "net-sick:SICK=1 SECONDS_=45"; do wait_for 3; build "${b%%:*}" "${b#*:}" & done; wait
run press press; run harm harm; run stress stress; run f1 f1; run f2 f2; run f3 f3; run f4 f4; run f5 f5; run aged press MODEL=qemu64; run intel both MODEL=Skylake-Client
# the start from an old BIOS, and what old computers are like
run bios press OLD=1 CORES=4 MEMORY=64; run bios-harm harm OLD=1 MODEL=core2duo CORES=2; run bios-f2 f2 OLD=1; run bios-f4 f4 OLD=1 SIZE=640x480x24; run five five OLD=1; run no-nx harm OLD=1 MODEL=max,-nx
run bits32 press OLD=1 MODEL=qemu32 MOST=15; run cores press CORES=4 MEMORY=128
run card press OLD=1 "EXTRA=-netdev user,id=n -device e1000,netdev=n -device e1000e"; run card-new press "EXTRA=-netdev user,id=n -device e1000,netdev=n -device qemu-xhci"; run deaf deaf OLD=1 MODEL=qemu64; run older press OLD=1 "EXTRA=-machine pc -vga cirrus"; run no-keys press "EXTRA=-machine q35,i8042=off"
run key try OLD=1 SIZE=640x480x16 "KEYS=sendkey spc,sendkey ret,sendkey a,picture,sendkey esc"; run mouse try "KEYS=mouse_move 0 -60,mouse_button 1,mouse_button 0,mouse_move 0 300,mouse_button 1,picture,mouse_button 0,sendkey esc"
run bare bare OLD=1 SIZE=800x600x32 "KEYS=sendkey spc,sendkey spc,sendkey spc,sendkey spc,picture,sendkey esc"
# a network card, with home at the other end of its cable. 70000, because the card counts to 65535 and begins again
run net net "HOME_=ping=70000 odd flood=20000 send=2048"; run net-old net OLD=1 MODEL=qemu64 "EXTRA=-machine pc" "HOME_=ping=10000 send=512"; run net-sleep net "HOME_=ping=10 quiet=8 ping=10"
run net-port net OLD=1 CORES=2 "EXTRA=-device pcie-root-port,id=p" CARD=,disable-legacy=on,bus=p,rx_queue_size=1024,page-per-vq=on "HOME_=ping=10000"
run net-harm net-bad "HOME_=ping=10 quiet=6 ping=1000 send=64"
for n in new old; do run net-kill-$n net-kill $([ $n = new ] || echo OLD=1) "HOME_=ping=100 send=4096 ping=1000"; done
run net-sick net-sick "HOME_=ping=2600"
run net-mute press "EXTRA=-netdev user,id=n -device virtio-net-pci,netdev=n,vectors=0"; run net-aged press "EXTRA=-netdev user,id=n -device virtio-net-pci,netdev=n,disable-modern=on"
wait
want press "came from    UEFI"; want press "pressed    1 times"; want press "both have the same result"; want press "^restart"
for n in harm bios-harm five no-nx; do
    for t in "deep" "far" "kernel" "reach"; do grep -A2 "harmful: $t" "out/$n.log" | grep -q "reached for something it does not have" && echo "ok    $n: $t" || { echo "WRONG $n: $t"; bad=1; }; done
    for t in "greedy" "twice"; do grep -A1 "harmful: $t" "out/$n.log" | grep -q "refused" && echo "ok    $n: $t" || { echo "WRONG $n: $t"; bad=1; }; done
    want $n "outside its window"; want $n "not in its memory"; want $n "it still runs"; want $n "^restart"; want $n "empty caches: program 2 came to its end"
done
# QEMU lets the 27th, invd, do nothing. A real processor must refuse it: then it is 32 of 32
# On the processor of 2006 two more go through: a program can ask where our tables are
want bios-harm "the second wall held 29 of 32, our memory is as it was"
for n in harm five no-nx; do want $n "the second wall held 31 of 32, our memory is as it was"; done
grep -q "WE COULD READ" out/*.log && { echo "WRONG: the walls came down"; bad=1; }
want stress "both have the same result"; want stress "^restart"
want f1 "it read from 00000000, where nothing is"; want f2 "it wrote to .*, which it may not"; want f3 "it jumped to .*, which it may not"; want f4 "ran out of stack"; want f5 "bytes for a dot"; want f5 "QEMU has ended by itself"
want aged "pressed    1 times"; want aged "both have the same result"; want intel "both have the same result"; want intel "pressed    1 times"
want bios "came from    an old BIOS"; want bios "processors 4"; want bios "pressed    1 times"; want bios "both have the same result"; want bios "^restart"
want bios-f2 "it wrote to .*, which it may not"; want bios-f4 "ran out of stack"; want bios-f4 "640 x 480 .* 3 bytes"; want five "levels 5"; want no-nx "both have the same result"
grep -q . out/bits32.log && { echo "WRONG: a processor with 32 bits said something"; bad=1; } || echo "ok    bits32: it starts again without a word"
want aged "NOT EVEN, we use the one of the firmware"; want aged "NOT STEADY, we wait awake"; want press "MHz, steady"; want cores "processors 4"; want cores "pressed    1 times"
for n in card card-new; do want $n "[1-9] may no longer write into the memory"; want $n "pressed    1 times"; done; grep -q "DO NOT OBEY" out/*.log && { echo "WRONG: a device does not obey"; bad=1; }
want net "70000 echoes came back as they were, 0 asked for again"; want net "6023 odd packets"; want net "20000 at once"; want net "2048 pieces arrived whole"; want net "arrived whole, pieces:   2048"
for n in net-old net-port; do want $n "10000 echoes came back as they were, 0 asked for again"; done; want net-old "512 pieces arrived whole"; want net-sleep "asleep       9[0-9]\{5\} millionths"
for n in net net-old net-port net-sleep net-harm net-kill-new net-kill-old net-sick; do want $n "home: done"; [ $(grep -c "home: " out/$n.log) -gt 2 ] || bad=1; want $n "^restart"; done; want net-mute "without a signal of its own"; want net-aged "of an older kind"; for n in net-mute net-aged; do want $n "pressed    1 times"; done
# eleven bad drivers, nine of them want their card to reach what is not theirs, and after them the good one works
while read -r t why; do grep -A2 "harmful: card-$t" out/net-harm.log | grep -q "program 3 stopped at step .*: $why" && echo "ok    net-harm: $t: $why" || { echo "WRONG net-harm: $t"; bad=1; }; done <<'BAD'
address only the kernel writes this register
signal only the kernel writes this register
look it may not read this register
outside the card would reach outside of its memory
far the card would reach outside of its memory
moved there is no such ring, or it has it already
buffer there is no such buffer
long there is no such buffer
trick nobody knows what the card would do with the memory then
vain it reached for something it does not have
claims it reached for something it does not have
BAD
# the driver is ended a hundred times while one file arrives, and a driver that never gets anywhere stays off
for n in net-kill-new net-kill-old; do
    want $n "the driver was started again 100 times"; want $n "4096 pieces arrived whole"; want $n "1000 echoes came back as they were, 0 asked for again"; want $n "^restart"
    awk '/this transfer has begun/ { a = NR } /now it was the last time/ { b = NR } /a transfer arrived whole/ { c = NR } END { exit !(a && a < b && b < c) }' out/$n.log && echo "ok    $n: all of it during the transfer" || { echo "WRONG $n: not during the transfer"; bad=1; }
done
want net-harm "it fell ten times without carrying a single packet, it stays off"; want net-harm "it fell 300 times in an hour, it stays off"
want net-harm "that took \([5-9][0-9][0-9]\|[1-9][0-9][0-9][0-9]\) ms"; want net-sick "header is invalid"; want net-sick "2600 echoes came back as they were"; want net-harm "1000 echoes came back as they were"; want net-harm "64 pieces arrived whole"; want net-harm "second wall held 31 of 32, our memory is as it was"; want net-harm "^restart"
want deaf "we wait awake"; want deaf "pressed    1 times"; want deaf "^restart"; want older "800 x 600 .* 3 bytes"; want older "pressed    1 times"; want older "clock        [1-9]"; want no-keys "no old keyboard chip"; want no-keys "pressed    1 times"
want key "640 x 480 .* 2 bytes"; want key "a keyboard, a mouse"; want key "pressed    2 times"; want key "^Esc"; want mouse "pressed    1 times"; want mouse "^Esc"
grep -q "pressed    2 times" out/mouse.log && { echo "WRONG mouse: a click beside the button counts"; bad=1; }
want bare "tables       NONE"; want bare "NOT EVEN, we use it"; want bare "the keyboard does not call"; want bare "pressed    4 times"; want bare "^Esc"
for n in key mouse bare; do python3 - "out/$n.run/run.ppm" <<'PY' && echo "ok    $n: logo, button and log are on the screen" || { echo "WRONG $n: the picture"; bad=1; }; done
import sys                                # purple and white dots of the logo above, letters below
b = open(sys.argv[1], "rb").read(); _, size, _, p = b.split(b"\n", 3); w, h = map(int, size.split())
near = lambda a, c: all(abs(x - y) < 9 for x, y in zip(a, c)); dots = [p[i:i + 3] for i in range(0, w * h * 3, 3)]; top = dots[:w * h // 2]
sys.exit(not (sum(near(d, (0x95, 0x4d, 0xed)) for d in top) > 10000 and sum(d[0] > 247 for d in top) > 1000 and sum(d[0] > 100 for d in dots[w * h // 2:]) > 5000))
PY
[ $bad = 0 ] && echo "all good" || { echo "SOMETHING IS WRONG"; exit 1; }
