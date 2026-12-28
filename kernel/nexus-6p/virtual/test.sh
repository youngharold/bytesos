#!/bin/bash
# SPDX-License-Identifier: GPL-2.0-only
# test.sh   everything that can be tested without the phone, in less than a minute: a press, harmful
# programs, short turns, five faults, alarms while a core goes off. Needs DTB like ../build.sh
set -u; cd "$(dirname "$0")/.."; mkdir -p out; bad=0
build() { env $2 ./build.sh >"out/t-$1.build" 2>&1 && cp out/kernel.bin "out/t-$1.bin" || { echo "$1 did not build"; exit 1; }; }
build press "ORDER=1 SECONDS_=6"; build quiet "SECONDS_=2"; build harm "HARM=1 STRESS=1 SECONDS_=3"; build race "RACE=1 SECONDS_=2"
build note "FAULT=6 NOTE=1 SECONDS_=2"
for f in 1 2 3 4 5 6; do build "f$f" "FAULT=$f SECONDS_=4"; done
KERNEL=out/t-press.bin OUT=out/first ./virtual/run.sh 1 >/dev/null     # so that it is compiled once
one() { n=$1; shift; KERNEL=out/t-$n.bin OUT=out/t-$n nice ./virtual/run.sh "$@" >"out/t-$n.log" 2>&1; }
LIFT=1 one press 8 1200 1080 & one harm 6 & one race 5 & wait
one f1 3 & one f2 3 & one f3 3 & wait; one f4 3 & one f5 3 & one quiet 3 & wait; one f6 3 & one note 3 & wait
cp out/t-press.bin out/t-deaf.bin; cp out/t-press.bin out/t-mute.bin
DEAF=1 one deaf 3 & MUTE=1 one mute 3 & wait; cp out/t-quiet.bin out/t-dead.bin; DEAD=1 one dead 3
want() { grep -q -- "$2" "out/t-$1.log" && echo "ok    $1: $2" || { echo "WRONG $1: $2"; bad=1; }; }
want press "counted to   00061a80"; want press "touch field  1439 x 2559"; want press "both have the same result"; want press "says: pressed    1 times"; want press "end at"
want press "its name     S3718"; want press "^supply 22: on"; want quiet "nothing was sent"
want deaf "it did not do it"; want deaf "^supply 22: off"; want mute "supply 22 is off again"; want mute "both have the same result"
grep -q "^supply 22: " out/t-quiet.log out/t-harm.log && { echo "WRONG: a wish was sent"; bad=1; }; { grep "STRANGE\|NOBODY WAKES" out/t-*.log; grep "nobody answers" out/t-[!nf]*.log; } | grep . && { echo "WRONG: see above"; bad=1; }
want harm "both have the same result"; want harm "outside its window"; want harm "not in its memory"; want harm "it still runs"
for t in deep far kernel reach; do grep -A2 "harmful: $t" out/t-harm.log | grep -q "reached for something it does not have" && echo "ok    harm: $t" || { echo "WRONG harm: $t"; bad=1; }; done
for t in greedy twice; do grep -A1 "harmful: $t" out/t-harm.log | grep -q "refused" && echo "ok    harm: $t" || { echo "WRONG harm: $t"; bad=1; }; done
want harm "the second wall held 27 of 27, our memory is as it was"; want race "[1-9][0-9]* times too late"
want race "alarm after 380 us: off"; want race "end at"; want race "2nd watchdog 80010078"
want f1 "it read from 00000000, where nothing is"; want f2 "it wrote to 00080000, which it may not"; want f3 "it jumped to 03400000, which it may not"
want f4 "it wrote to .*, where nothing is"; want f5 "FAULT on core 00000002"; want f5 "end at"
want f6 "it got no answer from an address it used shortly before"; want note "NO ANSWER, noticed on core 0"; want note "both have the same result"; want note "times no answer"; want dead "the second stays on"; want quiet "power chip: 857 00"; grep -q "power chip: 857 00" out/t-dead.log && { echo "WRONG dead: no watchdog is left"; bad=1; }
[ $bad = 0 ] && echo "all good" || { echo "SOMETHING IS WRONG"; exit 1; }
