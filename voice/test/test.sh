#!/bin/sh
# Tests hear on 64-bit ARM Linux: test.sh FOLDER   (with hear and model/ in it). No sound is played.
set -u
D=$(cd "$1" && pwd) || exit 1
H="$D/hear"; M="$D/model"; T=$(mktemp -d); cd "$(dirname "$0")" || exit 1
trap 'rm -rf "$T"' EXIT
bad=0
is() { if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "BAD  $1: \"$2\" and not \"$3\""; bad=1; fi; }
quiet() { head -c $(($1 * 32)) /dev/zero; }                      # milliseconds
hear() { "$H" -m "$M" "$@" 2>"$T/err"; }

is "words" "$({ quiet 500; cat world.raw; quiet 1500; cat creature.raw; quiet 1500; } | hear)" "That's the way of the world.
She was so strange and human a creature."
is "end without a pause" "$({ quiet 500; cat world.raw; } | hear)" "That's the way of the world."
is "one line and then the end" "$({ quiet 500; cat world.raw; quiet 1500; cat creature.raw; quiet 1500; } | hear -1)" "That's the way of the world."
is "says what it does" "$({ quiet 500; cat world.raw; quiet 1500; } | hear -s 3 3>&1 >/dev/null | tr '\n' ' ')" "ready speech thinking rest rest "
is "silence" "$(quiet 60000 | hear)" ""
quiet 60000 | hear -g 5 >/dev/null; is "gives up after silence" $? 3
is "noise" "$(head -c 960000 /dev/urandom | hear)" ""
is "nothing at all" "$(hear </dev/null)" ""
is "half a sample" "$({ quiet 500; printf x; } | hear)" ""
printf 'WORLD: world\nCreature\n' >"$T/list"
is "writes words as the list does" "$({ quiet 500; cat world.raw; } | hear -w "$T/list")" "That's the way of the WORLD."
printf ' \n---\n\r\nWORLD: world\r\nCREATURE\r\n' >"$T/list"
is "a list with empty lines, from Windows" "$({ quiet 500; cat creature.raw world.raw; } | hear -w "$T/list" | tr '\n' ' ')" "She was so strange and human a CREATURE. That's the way of the WORLD. "
for n in 640 700 760 850 1000; do
    is "goes on $n ms later" "$({ quiet 500; cat world.raw; quiet $n; cat creature.raw; quiet 1500; } | hear | tr '\n' ' ')" "That's the way of the world. She was so strange and human a creature. "
done
for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do cat creature.raw; done | hear >"$T/long"; r=$?
is "somebody who does not stop" "$r $([ "$(wc -l <"$T/long")" -ge 3 ] && echo cut)" "0 cut"
"$H" -m "$T" </dev/null >/dev/null 2>&1; is "no models" $? 1
"$H" -t 99 </dev/null >/dev/null 2>&1; is "wrong option" $? 2

# While it listens: rights gone, and almost no work. The sound comes as slowly as from a microphone.
{ i=0; while [ $i -lt 100 ]; do quiet 100; sleep 0.1; i=$((i + 1)); done; } | "$H" -m "$M" >/dev/null 2>"$T/err" &
p=$!; sleep 5
is "no files, no connections" "$(sed -n 's/^Seccomp:[[:space:]]*//p' "/proc/$p/status") $(grep -c 'going on without' "$T/err")" "2 0"
a=$(cut -d' ' -f14,15 "/proc/$p/stat"); sleep 4; b=$(cut -d' ' -f14,15 "/proc/$p/stat")
n=$((${b% *} + ${b#* } - ${a% *} - ${a#* })); is "almost no work in silence ($n of 400 ticks)" "$([ $n -le 12 ] && echo yes)" yes
wait
[ $bad = 0 ] && echo "all good" || exit 1
