#!/bin/bash
# The gadget script on a real USB stack: a virtual computer whose kernel has both
# ends of a pretended cable. On one end is the phone with this script, on the
# other end the computer with its own network. The drive, the card, what Windows
# asks, a whole visit of the pretended helper over the cable, and the way home.
# After build.sh and make-drive.sh. Needs Docker, the image of tools/plug.Dockerfile
# (a kernel and QEMU) and one for amd64 with the usual small programs.
#   PLUG=file   the script plug of the phone's system, for the way home
set -eu
cd "$(dirname "$0")"
here=$PWD; out=$(cd ../../../out/helper; pwd); w=${WORK:-$(cd ../../..; pwd)/build/usb-test}
go=${GOROOT:+$GOROOT/bin/}go
rm -rf "$w"; mkdir -p "$w/bin" "$w/data/plug"
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64
"$go" build -trimpath -o "$w/bin/cable" ./cable
(cd ..; "$go" build -trimpath -o "$w/bin/visit" ./try)
(cd ../..; "$go" build -trimpath -o "$w/bin/pretend" .)
cp helper "${PLUG:?PLUG=file is missing}" "$w/bin/"; cp ../../testdata/sick.json "$w/"
cp "$out/helper.img" "$out/helper.sha256" "$w/data/plug/"
cat >"$w/init" <<'IN'
#!/bin/bash
export PATH=/bin; bad=0
mount -t proc p /proc; mount -t sysfs s /sys; mount -t devtmpfs d /dev; mount -t tmpfs t /tmp
exec </dev/null >/dev/ttyS0 2>&1
is() { if [ "$2" = "$3" ]; then echo "good: $1"; else echo "NOT GOOD: $1: $3"; bad=1; fi; }
until_() { for i in $(seq ${2:-30}); do eval "$1" && return 0; sleep 1; done; echo "NOT GOOD: never: $1"; bad=1; return 1; }
cable insmod $(cat /modules/list); mount -t configfs c /sys/kernel/config
g=/sys/kernel/config/usb_gadget; udc=$(ls /sys/class/udc | head -1); echo "port: $udc"
# The phone as it is at home: its shell on the cable, no IPv6, a page for the home
mkdir -p $g/ss/strings/0x409 $g/ss/configs/c.1 $g/ss/functions/acm.0; echo 0x1d6b >$g/ss/idVendor
ln -s $g/ss/functions/acm.0 $g/ss/configs/c.1/; echo "$udc" >$g/ss/UDC
echo 1 >/proc/sys/net/ipv6/conf/default/disable_ipv6; echo 7 >/data/total
cable lo 192.0.2.1; cable listen tcp4 :80 & 
say() { cat /tmp/helper.log /tmp/helper-why 2>/dev/null; }
helper check; helper on; until_ '[ -e /tmp/helper-why ]' 5
is "without the start screen it does not begin" "Only the start screen has the button that ends it." "$(cat /tmp/helper-why)"
is "and the shell is still there" "$udc" "$(cat $g/ss/UDC)"
cp /bin/sleep /bin/start; start 100000 & # the start screen
echo x >>/data/plug/helper.img; helper on; until_ 'grep -q damaged /tmp/helper-why' 9; truncate -s -2 /data/plug/helper.img
touch /tmp/plug-on; helper on; until_ 'grep -q "still a plug" /tmp/helper-why' 5; rm /tmp/plug-on
touch /tmp/plug-off; rm /tmp/helper-why; helper on; until_ 'grep -q "still a plug" /tmp/helper-why' 5; rm /tmp/plug-off
is "a damaged drive or a plug changes nothing" "$udc" "$(cat $g/ss/UDC)"
[ ! -e /data/plug/strange ] || is "no mark" "" "a mark"

helper on; helper on; until_ '[ -e /tmp/helper-on ]' || say
is "the card" help0 "$(cat /tmp/helper-on)"; is "nothing went wrong" "" "$(cat /tmp/helper-why 2>/dev/null)"
is "the shell is away" "" "$(cat $g/ss/UDC)"; is "the marks" "helper since start 7" "$(cat /tmp/plug-off /data/plug/strange | tr '\n' ' ' | sed 's/ $//')"
until_ '[ -b /dev/sda1 ] && grep -qi 02:62:79:74:65:01 /sys/class/net/*/address' 40
pc=$(basename "$(dirname "$(grep -li 02:62:79:74:65:01 /sys/class/net/*/address)")"); echo "the computer calls the card $pc"
is "what Windows is told" "maker 1d6b product 0104 version 0300 class ef serial 000000000001; interface 1: WINNCM " "$(cable windows)"
is "the drive is for reading only" 1 "$(cat /sys/block/sda/ro)"
is "it can be taken out" 1 "$(cat /sys/block/sda/removable)"
is "it is the same drive" "$(cut -d' ' -f1 /data/plug/helper.sha256)" "$(sha256sum </dev/sda | cut -d' ' -f1)"
dd if=/dev/zero of=/dev/sda bs=512 count=1 2>/dev/null && is "writing" "not possible" "possible"
mkdir -p /mnt; mount -t vfat -o ro /dev/sda1 /mnt && is "its files" "helper-amd64.exe helper-arm64.exe README.txt" "$(ls /mnt | sort -f | tr '\n' ' ' | sed 's/ $//')"; umount /mnt

# The computer gets its own network, as if it were another machine
unshare -n sleep 100000 & sleep 1; net=$!
in_pc() { nsenter -t $net -n "$@"; }
cable give "$pc" $net; is "the computer has the card" "" "$(ls /sys/class/net | grep "^$pc$")"
in_pc sh -c "echo 0 >/proc/sys/net/ipv6/conf/$pc/disable_ipv6 2>/dev/null; ip link set $pc up"
until_ 'cable own help0 | grep -q fe80' ; sleep 2
is "the phone has one address on it" "fe80::62:79ff:fe74:6502/64" "$(cable own help0)"
digits() { grep -aoE '^ +[0-9]{3} [0-9]{3}$' $1 | head -1 | tr -d ' '; }
met() { until [ -n "$(digits /tmp/visit)" ] && [ -n "$(digits /tmp/pretend)" ]; do sleep 1; done; sleep 1; echo y; }
touch /tmp/visit /tmp/pretend
(met; for i in "look system" "look space" "fix print" y report; do sleep 3; echo "$i"; done; sleep 5; echo end; sleep 5) | visit -card help0 -records /tmp/r >/tmp/visit 2>&1 &
(met; sleep 100000) | in_pc pretend -cable -pretend /sick.json >/tmp/pretend 2>&1 &
until_ 'grep -aq Finished /tmp/pretend' 120; tail -15 /tmp/pretend; tail -25 /tmp/visit
is "a look and a repair over the cable" "yes yes" "$(grep -aq 'free of' /tmp/visit && echo yes) $(grep -aq 'The print service runs again' /tmp/visit && echo yes)"
is "both have the same digits" "$(digits /tmp/visit)" "$(digits /tmp/pretend)"
[ -n "$(digits /tmp/visit)" ] || bad=1
# What else can the computer reach?
cable listen tcp6 '[::]:81' & sleep 1
is "a port that is open for IPv6 shows that the way works" yes "$(in_pc cable call tcp6 "[fe80::62:79ff:fe74:6502%$pc]:81" 2>/dev/null)"
is "the phone's page is not there with IPv6" "" "$(in_pc cable call tcp6 "[fe80::62:79ff:fe74:6502%$pc]:80" 2>/dev/null)"
in_pc cable old "$pc" 169.254.7.7 192.0.2.1 02:62:79:74:65:02
is "nor with the phone's address at home" "" "$(in_pc cable call tcp4 192.0.2.1:80 2>/dev/null)"
is "which works on the phone itself" yes "$(cable call tcp4 192.0.2.1:80)"

# Somebody ejects the drive. It comes back when the computer lets go of the phone
cable eject /dev/sda; sleep 6; is "ejected" "" "$(cat $g/helper/functions/mass_storage.0/lun.0/file)"
# This cable cannot be pulled, so only the script is told that it was
echo "not attached" >/tmp/state; state=$(readlink -f "/sys/class/udc/$udc")/state; mount --bind /tmp/state "$state"
until_ '[ -n "$(cat $g/helper/functions/mass_storage.0/lun.0/file)" ]' 12 && echo "good: the drive is back"
is "still for reading only" 1 "$(cat $g/helper/functions/mass_storage.0/lun.0/ro)"
umount "$state"

helper home; sleep 4; is "home is not possible before off" help0 "$(cat /tmp/helper-on)"
helper off; until_ '[ ! -e /tmp/helper-on ] && [ ! -e /tmp/plug.lock ]' 15
is "off: no cable" "" "$(cat $g/helper/UDC)"; is "off: the shell stays away" "" "$(cat $g/ss/UDC)"
is "off: the marks stay" "helper since start 7" "$(cat /tmp/plug-off /data/plug/strange | tr '\n' ' ' | sed 's/ $//')"
until_ '[ -z "$(pidof -x helper)" ]' 5 && echo "good: nothing of it runs"
helper home; until_ '[ -n "$(cat $g/ss/UDC)" ]' 15
is "home: the shell is back" "$udc" "$(cat $g/ss/UDC)"; sleep 1; is "home: no mark" "" "$(ls /tmp/plug-off /data/plug/strange /tmp/no-care 2>/dev/null)"

# Killed in the middle, then off and home
helper on; until_ '[ -e /tmp/helper-on ]'; kill -9 "$(cat /tmp/helper-pid)"; sleep 1
is "killed: the marks are there" "helper since start 7" "$(cat /tmp/plug-off /data/plug/strange | tr '\n' ' ' | sed 's/ $//')"
helper off; until_ '[ ! -e /tmp/helper-on ]' 9; sleep 3; is "killed: off" "" "$(cat $g/helper/UDC)$(cat $g/ss/UDC)"
helper home; until_ '[ -n "$(cat $g/ss/UDC)" ]' 15 && echo "good: killed: home"
sleep 2; helper on 6; until_ '[ -e /tmp/helper-on ]'; until_ '[ ! -e /tmp/helper-on ] && [ -n "$(cat $g/ss/UDC)" ]' 25 && echo "good: for a few seconds, then home by itself"
is "no mark" "" "$(ls /tmp/plug-off /data/plug/strange 2>/dev/null)"
[ $bad = 0 ] && echo "RESULT GOOD" || { say; cat /tmp/plug.log; echo "RESULT NOT GOOD"; }
cable halt
IN
chmod +x "$w/init"; ln -s cable "$w/bin/ip"
docker run --rm --platform linux/amd64 --network none "${SMALL:-bytesos-wine-amd64:1}" bash -c '
    cd /; p="bash sh cat ls head cut mkdir ln rm touch sleep setsid sha256sum pidof sync mount umount grep sed tr sort dirname basename truncate cp dd seq tail unshare nsenter readlink"
    f=$(for i in $p; do command -v $i; done); l=$(for i in $f; do ldd $(readlink -f $i); done | grep -oE "/[^ ]+" | sort -u)
    tar chf - --transform "s,^usr/bin/,bin/,;s,^usr/sbin/,bin/,;s,^sbin/,bin/,;s,^usr/lib,lib," $(echo $f $l | tr " " "\n" | sed "s,^/,," | sort -u)' >"$w/small.tar"
docker run --rm --network none --cpus 3 -v "$w:/w" "${PLUG_BUILDER:-bytesos-plug:1}" bash -euc '
    r=$(mktemp -d); tar xf /w/small.tar -C $r; mkdir -p $r/proc $r/sys $r/dev $r/tmp $r/modules
    cp -a /w/bin/. $r/bin/; cp -a /w/data /w/init /w/sick.json $r/
    m=$(ls -d /pc/usr/lib/modules/*); export m; depmod -b /pc/usr $(basename $m) 2>/dev/null || true
    python3 - "$r" <<PY
import lzma, os, sys
m, r = os.environ["m"], sys.argv[1]
name = lambda f: os.path.basename(f).split(".ko")[0].replace("-", "_")
deps, by = {}, {}
for d, _, fs in os.walk(m):
    for f in fs:
        if ".ko" in f: by[name(f)] = d + "/" + f
if os.path.getsize(m + "/modules.dep"):
    for l in open(m + "/modules.dep"):
        f, _, d = l.partition(":"); deps[name(f)] = [name(x) for x in d.split()]
done = []
def take(n):
    if n in done or n not in by: return
    for d in deps.get(n, []): take(d)
    if n in done: return
    done.append(n); b = open(by[n], "rb").read()
    open(f"{r}/modules/{n}.ko", "wb").write(lzma.decompress(b) if by[n].endswith(".xz") else b)
for n in "configfs udc_core libcomposite usb_f_ncm usb_f_mass_storage usb_f_acm usb_common usbcore scsi_mod sd_mod usb_storage cdc_ncm vfat nls_cp437 nls_ascii nls_iso8859_1 ipv6 dummy_hcd".split(): take(n)
open(f"{r}/modules/list", "w").write(" ".join(f"/modules/{n}.ko" for n in done))
PY
    (cd $r; find . -print0 | cpio --null -o -H newc --quiet) >/w/system
    timeout ${LONG:-420} qemu-system-x86_64 -accel tcg,thread=multi -smp 2 -m 1024 -nic none -display none -no-reboot \
        -kernel /pc/boot/vmlinuz-$(basename $m) -initrd /w/system -append "quiet loglevel=4 console=ttyS0 panic=-1" -serial file:/w/log || true'
tr -d '\r' <"$w/log" | grep -v "^\[" ; grep -q "^RESULT GOOD" <(tr -d '\r' <"$w/log")
