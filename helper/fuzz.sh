#!/bin/bash
# Every fuzz target for a while, three at a time with one processor each.
# fuzz.sh [SECONDS for each]. What breaks something is kept in testdata/fuzz.
cd "$(dirname "$0")" || exit 1
one() {
    cd "$1" || exit 1
    o=$(GOMAXPROCS=1 nice go test -run '^$' -fuzz "^$3\$" -fuzztime "$S" -fuzzminimizetime 20x -parallel 1 "$2" 2>&1); bad=$?
    # Go sometimes calls the end of the time a failure. A real one leaves an input.
    [ $bad = 0 ] || grep -q 'Failing input\|testdata/fuzz\|panic' <<<"$o" || ! grep -q 'context deadline exceeded' <<<"$o" || bad=0
    echo "$3: $(grep -oE 'execs: [0-9]+' <<<"$o" | tail -1), $([ $bad = 0 ] && echo good || echo BROKEN)"
    [ $bad = 0 ] || { grep -A20 -E -e '--- FAIL' <<<"$o" | head -30; exit 1; }
}
export -f one; export S=${1:-15}s
grep -roE '^func Fuzz[A-Za-z]+' --include='*_test.go' . | sed -E 's/:func / /' | while read -r f n; do
    case $f in ./phone/*) d=$(dirname "${f#./phone/}"); echo "phone ./$d $n";; *) echo ". . $n";; esac
done | xargs -P3 -L1 bash -c 'one "$@"' _ && echo "GOOD: nothing breaks" || { echo "NOT GOOD"; exit 1; }
