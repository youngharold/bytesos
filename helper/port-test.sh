#!/bin/bash
# Who can reach the phone's port 4243? The finished phone program sits in a
# container with two cards, one like the cable and one like the Wi-Fi. A neighbour
# in the Wi-Fi tries every address that the phone has. None may answer. A small
# open port next to it shows that the neighbour's way would work. Then the cable
# goes, and with it the port. Needs Docker and the image busybox, after build.sh.
set -u
cd "$(dirname "$0")/../out/helper"
img=${BUSYBOX:-busybox:latest}; n=bytesos-port-$$; bad=0
trap 'docker rm -f $n-phone $n-pc $n-other >/dev/null 2>&1; docker network rm $n-cable $n-wifi >/dev/null 2>&1' EXIT
check() { # what, "yes" or "no", what came
    if [ "$2" = "$3" ]; then echo "good: $1"; else echo "NOT GOOD: $1"; bad=1; fi
}
card() { # container, address of the card -> its name there
    docker exec "$1" sh -c "grep -il $2 /sys/class/net/*/address | cut -d/ -f5"
}
reach() { docker exec "$1" timeout 4 nc -w 2 "$2" "$3" </dev/null >/dev/null 2>&1 && echo yes || echo no; }
listens() { docker exec $n-phone sh -c 'cat /proc/net/tcp /proc/net/tcp6' | grep -qE ':1093 0+(:0000)? 0A' && echo yes || echo no; }
docker network create --internal --ipv6 $n-cable >/dev/null && docker network create --internal --ipv6 $n-wifi >/dev/null || exit 1
docker run -d --name $n-phone --cap-add NET_ADMIN --network $n-cable --mac-address 02:62:79:74:65:02 -v "$PWD:/h:ro" "$img" sleep 120 >/dev/null
docker run -d --name $n-pc --cap-add NET_ADMIN --network $n-cable --mac-address 02:62:79:74:65:01 "$img" sleep 120 >/dev/null
docker run -d --name $n-other --cap-add NET_ADMIN --network $n-wifi "$img" sleep 120 >/dev/null
docker network connect $n-wifi $n-phone
cable=$(card $n-phone 02:62:79:74:65:02); wifi=$(docker exec $n-phone ls /sys/class/net | grep '^eth' | grep -v "^$cable$")
docker exec $n-phone ip addr add 169.254.98.121/16 dev "$cable"
docker exec $n-pc ip addr add 169.254.7.7/16 dev eth0
docker exec $n-other ip addr add 169.254.9.9/32 dev eth0
docker exec $n-other ip route add 169.254.98.121 dev eth0 src 169.254.9.9
docker exec $n-phone ip route add 169.254.9.9 dev "$wifi" # so that nothing but the port itself says no
sleep 2
check "a card with another address is refused" yes "$(docker exec $n-phone /h/phone -card "$wifi" -records /tmp/r 2>&1 | grep -q 'is not the card' && echo yes)"
check "without a visit nothing listens" no "$(listens)"
docker exec -d $n-phone sh -c 'nc -lk -p 4244 -e true'
docker exec -d $n-phone sh -c "/h/phone -card $cable -records /tmp/r >/tmp/said 2>&1; echo ended >>/tmp/said"
sleep 2
check "it listens" yes "$(listens)"
own=$(docker exec $n-phone ip -4 -o addr show dev "$wifi" | awk '{print $4}' | cut -d/ -f1)
own6=$(docker exec $n-phone ip -6 -o addr show dev "$wifi" scope link | awk '{print $4}' | cut -d/ -f1)
check "the neighbour's way to the cable's address works, as an open port shows" yes "$(reach $n-other 169.254.98.121 4244)"
check "and the way to the phone's own IPv6 address there" yes "$(reach $n-other "$own6%eth0" 4244)"
check "Wi-Fi: the cable's address" no "$(reach $n-other 169.254.98.121 4243)"
check "Wi-Fi: the phone's own address there, $own" no "$(reach $n-other "$own" 4243)"
check "Wi-Fi: the same with IPv6" no "$(reach $n-other "$own6%eth0" 4243)"
# Linux keeps this kind of address to its card by itself, so there is no open port to compare with
check "Wi-Fi: the cable's IPv6 address" no "$(reach $n-other "fe80::62:79ff:fe74:6502%eth0" 4243)"
check "it still listens" yes "$(listens)"
docker network disconnect $n-cable $n-phone
sleep 4
check "the cable is out: nothing listens" no "$(listens)"
check "and the program says so" yes "$(docker exec $n-phone grep -q 'The cable is out' /tmp/said && echo yes)"
docker network connect $n-cable $n-phone --mac-address 02:62:79:74:65:02 2>/dev/null || true
docker rm -f $n-phone >/dev/null
docker run -d --name $n-phone --cap-add NET_ADMIN --network $n-cable --mac-address 02:62:79:74:65:02 -v "$PWD:/h:ro" "$img" sleep 60 >/dev/null
docker exec $n-phone ip addr add 169.254.98.121/16 dev eth0
sleep 2
for a in "fe80::62:79ff:fe74:6502%eth0" 169.254.98.121; do
    docker exec -d $n-phone sh -c "/h/phone -card eth0 -records /tmp/r >/tmp/said 2>&1"
    sleep 1
    check "the computer on the cable reaches it: $a" yes "$(reach $n-pc "$a" 4243)"
    docker exec $n-phone killall phone 2>/dev/null
done
docker exec -d $n-phone sh -c "/h/phone -card eth0 -records /tmp/r >/tmp/said 2>&1; echo ended >>/tmp/said"
sleep 1
docker exec $n-phone ip link set eth0 down # the plug is switched off
sleep 4
check "the card is switched off: nothing listens" no "$(listens)"
[ $bad = 0 ] && echo "GOOD: only the cable, and only while it is in" || { echo "NOT GOOD"; exit 1; }
