#!/bin/bash
# The internet part against a router that we have not written: that of busybox, on a
# cable that exists only in a container.
set -eu
cd "$(dirname "$0")/.."
go=${GOROOT:+$GOROOT/bin/}go; mkdir -p build/internet
(cd internet && GOTOOLCHAIN=local GOPROXY=off GOOS=linux GOARCH="${BUILDER_ARCH:-$("$go" env GOARCH)}" CGO_ENABLED=0 "$go" test -c -trimpath -o ../build/internet/test .)
docker run --rm -i --pull never --network none --cpus "${CPUS:-1}" --cap-add NET_ADMIN --cap-add SYS_ADMIN -v "$PWD/build/internet:/t:ro" "${PLUG_BUILDER:-bytesos-plug:1}" bash -s <<'IN'
set -eu
mkdir -p /b /var/lib/misc; for a in ip udhcpd; do ln -s "$(command -v busybox)" "/b/$a"; done
export PATH=$PATH:/b
printf 'start 192.168.7.20\nend 192.168.7.30\nmax_leases 11\ninterface veth0\noption subnet 255.255.255.0\noption router 192.168.7.1\noption dns 192.168.7.1\noption lease 600\nlease_file /tmp/leases\n' >/tmp/conf
touch /tmp/leases
# The router lives in a network of its own, or the kernel would take its answers for our own
unshare -n bash -c 'until ip link set veth0 up 2>/dev/null; do sleep 0.1; done; ip addr add 192.168.7.1/24 dev veth0; exec udhcpd -f /tmp/conf' & r=$!
ip link add lan0 type veth; sleep 0.5; ip link set veth0 netns $r; ip link set lan0 up
LINK=1 /t/test -test.v -test.run Link; kill $r
IN
