#!/bin/sh
# On the phone, in the folder with hear, pace, model/ and the recordings: speed, memory, heat, power.
# draw is the tool that reads the power from the battery (8 s to switch over, 3 s to settle).
cd "$(dirname "$0")" || exit 1
Z=/sys/class/thermal/thermal_zone0/temp
cool() { i=0; while [ "$(cat $Z)" -gt 45000 ] && [ $i -lt 60 ]; do sleep 1; i=$((i + 1)); done; }
power() { sleep 2; draw 8 2>&1 | tail -1; }
up() { cut -d' ' -f1 /proc/uptime; }
head -c 1600000 /dev/zero >quiet50.raw; head -c 16000 /dev/zero >quiet05.raw; head -c 48000 /dev/zero >quiet15.raw
case ${1:-all} in
all | idle)
    cool; ./pace quiet50.raw >/dev/null & echo "nobody listens:        $(power)"; kill $!
    ./pace quiet50.raw | ./hear -m model -w model/words.txt -v 2>quiet.log >/dev/null & echo "listens to silence:    $(power)"; wait; cat quiet.log ;;
esac
case ${1:-all} in
all | work)
    for t in 4 2 1; do
        cool; a=$(cat $Z); ( power >power.log ) &
        cat own.raw own.raw | ./hear -m model -w model/words.txt -t $t -v 2>work.log >said.$t; b=$(cat $Z); wait
        echo "threads $t, heat $a to $b: $(cat work.log)"; echo "   $(cat power.log)"
    done ;;
esac
case ${1:-all} in
all | wait)
    for f in world creature; do for t in 4 2; do
        cool; n=$(wc -c <$f.raw); s=$(up)
        ./pace quiet05.raw $f.raw quiet15.raw | ./hear -m model -w model/words.txt -t $t | while read -r l; do echo "$f, threads $t: $(up) $s $n $l"; done
    done; done | while read -r f x t e s n l; do echo "$f $x $t text $(echo "$e $s $n" | awk '{printf "%.2f", $1 - $2 - 0.5 - $3 / 32000}') s after the last word (model loading included in the first second)"; done ;;
esac
