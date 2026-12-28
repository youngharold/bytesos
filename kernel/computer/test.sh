#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# test.sh   everything at once in virtual computers, in about half a minute: the button, harmful
# programs, short turns, four faults, and processors of different age
set -u; cd "$(dirname "$0")"; mkdir -p out; bad=0
one() {         # NAME "VARIABLES" MODEL
    mkdir -p "out/$1/out"; env $2 OUT="out/$1/out" ./build.sh >"out/$1/build" 2>&1 || { echo "$1: did not build"; return 1; }
    OUT="out/$1/out" MODEL=$3 MOST=50 PICTURE_AT="${4:-20}" ./run.sh >"out/$1.log" 2>&1
}
want() { grep -q -- "$2" "out/$1.log" && echo "ok    $1: $2" || { echo "WRONG $1: $2"; bad=1; }; }
one press "PRESS=9 SECONDS_=6" max & one harm "HARM=1 SECONDS_=3" max & one stress "STRESS=1 SECONDS_=2" max & wait
one f1 FAULT=1 max & one f2 FAULT=2 max & one f3 FAULT=3 max & wait
one f4 FAULT=4 max & one old "PRESS=3" qemu64 & one intel "HARM=1 PRESS=3 STRESS=1" Skylake-Client & wait
want press "pressed    1 times"; want press "both have the same result"; want press "^restart"
for t in "deep" "far" "kernel" "reach"; do grep -A2 "harmful: $t" out/harm.log | grep -q "reached for something it does not have" && echo "ok    harm: $t" || { echo "WRONG harm: $t"; bad=1; }; done
for t in "greedy" "twice"; do grep -A1 "harmful: $t" out/harm.log | grep -q "refused" && echo "ok    harm: $t" || { echo "WRONG harm: $t"; bad=1; }; done
want harm "outside its window"; want harm "not in its memory"; want harm "it still runs"; want harm "^restart"
# QEMU lets the 27th, invd, do nothing. A real processor must refuse it: then it is 32 of 32
want harm "empty caches: program 2 came to its end"; want harm "the second wall held 31 of 32, our memory is as it was"
grep -q "WE COULD READ" out/*.log && { echo "WRONG: the walls came down"; bad=1; }
want stress "both have the same result"; want stress "^restart"
want f1 "it read from 00000000, where nothing is"; want f2 "it wrote to .*, which it may not"; want f3 "it jumped to .*, which it may not"; want f4 "ran out of stack"
want old "pressed    1 times"; want old "both have the same result"; want intel "both have the same result"; want intel "pressed    1 times"
[ $bad = 0 ] && echo "all good" || { echo "SOMETHING IS WRONG"; exit 1; }
