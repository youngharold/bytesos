#!/bin/sh
# over-air-test.sh [SECOND_SHIFT]   What new programs from home need of a real Linux: a storage that
# is full, and two networks, of which only one may let home in. About 20 s. See start/overair.go.
# With the folder of Second Shift, its tools/over-air.sh also gives a real start screen to a
# pretended phone, once a good one and once one that fails there. What starts the new start screen on
# the phone has a test of its own in Second Shift, with the same name.
set -eu
[ $# = 0 ] || other=$(cd "$1" && pwd)
cd "$(dirname "$0")/.."; w=$(mktemp -d); trap 'rm -rf "$w"' EXIT
export GOTOOLCHAIN=local GOPROXY=off GOMAXPROCS="${CPUS:-3}"; go=${GOROOT:+$GOROOT/bin/}go
(cd start && CGO_ENABLED=0 GOOS=linux GOARCH="${BUILDER_ARCH:-$("$go" env GOARCH)}" "$go" test -c -o "$w/start.test" .)
run() { docker run --rm --pull never --network none --cpus 2 -v "$w:/t:ro" -v "$PWD/start:/s:ro" -w /s "$@"; }
image=${BUILDER:-second-shift-builder:1}
run --tmpfs /small:size=5m -e SMALL=/small "$image" /t/start.test -test.v -test.timeout 60s -test.run '^TestAir' >"$w/full" 2>&1 || { cat "$w/full"; exit 1; }
grep -e '^---' "$w/full"
# The phone has a card in the house, one to a computer on its cable, and one as a helper. The other
# side has them all, and it sends what belongs to the house over the cable
run --cap-add NET_ADMIN --cap-add SYS_ADMIN --security-opt apparmor=unconfined "$image" sh -c '
    ip="busybox ip"; test="/t/start.test -test.v -test.run ^TestCards$"
    unshare -n sleep 20 & other=$!; sleep 1
    for c in "help0 192.168.43" "plug0 192.168.42" "wlan0 192.168.77"; do
        set -- $c
        $ip link add "$1" type veth && $ip link set veth0 name "to$1" && $ip link set "to$1" netns $other || exit 1
        $ip addr add "$2.1/24" dev "$1"; $ip link set "$1" up
        nsenter -t $other -n $ip addr add "$2.2/24" dev "to$1"; nsenter -t $other -n $ip link set "to$1" up
    done
    # What comes from the address of the cable goes there
    nsenter -t $other -n $ip rule add from 192.168.42.2 table 42
    nsenter -t $other -n $ip route add 192.168.77.1 dev toplug0 table 42
    for f in /proc/sys/net/ipv4/conf/*/rp_filter; do echo 0 >"$f" 2>/dev/null; done
    CARDS=here $test >/tmp/here & here=$!
    CARDS=there nsenter -t $other -n $test; r=$?
    wait $here && [ $r = 0 ] || { cat /tmp/here; exit 1; }' >"$w/cards" 2>&1 || { cat "$w/cards"; exit 1; }
grep -e '^---' "$w/cards"
[ -n "${other:-}" ] || { echo "all right"; exit 0; }

# A whole phone: job-start begins this program, which plays the start screen. Two of them, one newer
arch=${BUILDER_ARCH:-$("$go" env GOARCH)}
[ "$arch" = arm64 ] || { echo "the rest needs an ARM processor"; exit 0; }
export CGO_ENABLED=0 GOOS=linux GOARCH=arm64; now=$(date +%s)
(cd home && "$go" build -trimpath -o "$w/reach" .)
mkdir "$w/old" "$w/new"
for n in old new; do
    (cd start && "$go" test -c -ldflags="-s -w -X bytesos/start.built=bytesos-start-built-$now." -o "$w/$n/start" .); now=$((now + 60))
done
run -v "$other:/o:ro" "$image" bash -c '
    export REACH=/t/reach HOME_KEY=/tmp-home EVERY=1 GUARD=8
    wrong() { echo "WRONG: $*"; cat /tmp/start.log /data/learned/record.txt; ls -l /data/new; exit 1; }
    mkdir -p /data/settings; cp /t/old/start /o/initramfs/keep-log /bin/; chmod 755 /bin/keep-log
    sed "s#/sys/module/panel[a-z0-9_]*#/tmp#; s#/sys/class/graphics/fb0#/tmp#" /o/initramfs/job-start >/job-start
    # as in caretaker.c: a session for each job, and what it had started goes with it
    caretaker() { while :; do setsid busybox sh /job-start & p=$!; echo $p >/job; wait $p; kill -9 -$p; sleep 0.3; done >/dev/null 2>&1; }
    on() { rm -rf /tmp/*; touch /tmp/at-work; cp /data/settings/start.json /tmp/; caretaker & phone=$!; }
    off() { kill -9 $phone; kill -9 -$(cat /job); wait $phone 2>/dev/null; }
    log() { for i in $(seq "$2"); do grep -q "$1" /tmp/start.log 2>/dev/null && return; sleep 0.5; done; wrong "not in the log: $1"; }
    next() { # another program that is newer. It says itself when it was built
        n=$((n + 1)); mkdir -p /$n; python3 -c "
import sys; b = open(\"/t/new/start\", \"rb\").read(); a = b\"bytesos-start-built-%d.\" % int(sys.argv[1])
assert a in b; open(sys.argv[2], \"wb\").write(b.replace(a, b\"bytesos-start-built-%d.\" % (int(sys.argv[1]) + int(sys.argv[3]))))" "$new" "/$n/start" "$n"
        start=/$n/start; }
    new=$(/t/reach phone built /t/new/start); n=0
    echo "{\"updates\":true,\"door\":\"$(/t/reach -key $HOME_KEY name)\"}" >/data/settings/start.json
    on; log "it runs" 20; key=$(cat /data/settings/door.name)
    give() { /o/tools/over-air.sh $start 127.0.0.1 $key; }

    next; give || wrong "a good one gives $?"
    [ "$(cat /data/new/start.tries)" = "$(cat /data/new/start.good) 0" ] || wrong "the count"
    give | grep "it runs well" || wrong "a second time"
    echo -n "hang later" >/how; off; on; log "now it hangs" 40; rm /how; log "the start screen hangs, so it ends" 40
    for i in $(seq 20); do [ $(grep -c "it runs" /tmp/start.log) = 2 ] && break; sleep 0.5; done; [ $i -lt 20 ] || wrong "it does not begin again"; sleep 1

    next; echo -n crash >/how; give && wrong "a bad one is good"; log "it runs" 10
    give && wrong "the bad one again"
    next; echo -n hang >/how; give && wrong "one that hangs is good"
    [ $(wc -l </data/new/start.bad) = 2 ] || wrong "not both are bad"; rm /how

    next; /t/reach -key $HOME_KEY -at 127.0.0.1 phone give $start || wrong "it is not taken"
    off; on; for i in $(seq 40); do [ ! -e /data/new/start.aside ] || break; sleep 0.5; done; sleep 2
    /t/reach -key $HOME_KEY -at 127.0.0.1 phone state | grep -q "\"new_aside\": true" || wrong "home has not come, and it stays"
    give || wrong "home gives it again, and it gives $?"
    off; LONG=3 give && wrong "nobody is there"; true' || exit 1
echo "all right"
