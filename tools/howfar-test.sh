#!/bin/bash
# Does the phone see how far a computer comes that starts from it? Virtual computers read the drive,
# and the part of the start screen that follows them says what it sees. Each row is a computer:
#   old       with an old BIOS and old USB ports
#   new       with a new one
#   secure    with Secure Boot
#   small     with a 32-bit processor: it gets the menu and loads nothing
#   again     switched on twice
#   pulled    the cable comes out while it loads
#   other     another Linux looks at the drive and starts nothing
# Needs out/plug.img and the test program: cd start && GOOS=linux CGO_ENABLED=0 go test -c -o ../build/howfar/start.test .
set -eu
cd "$(dirname "$0")/.."
if [ ! -e /pc ]; then
    exec docker run --rm --pull never --network none --cpus "${CPUS:-4}" -v "$PWD:/w:ro" "${PLUG_BUILDER:-bytesos-plug:1}" bash /w/tools/howfar-test.sh "$@"
fi
code=/usr/share/OVMF; ok=0
one() { # one NAME, and says what the phone has seen
    n=$1; d=/tmp/$n; mkdir -p "$d/data/plug"; cp /w/out/plug.img "$d/data/plug/plug.img"; cp "$d/data/plug/plug.img" "$d/data/plug/drive.img"
    truncate -s 1G "$d/data/plug/drive.img"; sync "$d/data/plug/drive.img"
    HOWFAR=$d /w/build/howfar/start.test -test.run FollowForReal >"$d/seen" 2>&1 & see=$!
    sleep 2
    if [ "$n" = other ]; then # what a Linux does with every new drive
        blkid -p "$d/data/plug/drive.img" >/dev/null || :; blkid -p -O 1048576 "$d/data/plug/drive.img" >/dev/null || :; mdir -i "$d/data/plug/drive.img@@1M" :: >/dev/null; sleep 3
    else
        cpu=max; [ "$n" != small ] || cpu=pentium3
        usb="qemu-xhci,id=usb"; case $n in old | pulled) usb="ich9-usb-ehci1,id=usb" ;; esac # slow, so there is time to pull it out
        how=(-machine pc)
        case $n in
        new) cp $code/OVMF_VARS_4M.fd "$d/vars"; how=(-machine q35 -drive "if=pflash,format=raw,unit=0,readonly=on,file=$code/OVMF_CODE_4M.fd" -drive "if=pflash,format=raw,unit=1,file=$d/vars") ;;
        secure) cp $code/OVMF_VARS_4M.ms.fd "$d/vars"; how=(-machine q35,smm=on -global driver=cfi.pflash01,property=secure,value=on -drive "if=pflash,format=raw,unit=0,readonly=on,file=$code/OVMF_CODE_4M.secboot.fd" -drive "if=pflash,format=raw,unit=1,file=$d/vars") ;;
        esac
        qemu-system-x86_64 -accel tcg,thread=multi -cpu $cpu -smp 1 -m 1024 -display none -vga std -nic none "${how[@]}" -device "$usb" \
            -drive "if=none,id=plug,format=raw,readonly=on,file=$d/data/plug/drive.img" -device usb-storage,bus=usb.0,id=stick,drive=plug,bootindex=1,removable=on \
            -monitor "unix:$d/mon,server,nowait" >"$d/qemu" 2>&1 & pc=$!
        tell() { python3 -c 'import socket,sys,time; m=socket.socket(socket.AF_UNIX); m.connect(sys.argv[1]); m.send(sys.argv[2].encode()+b"\n"); time.sleep(1)' "$d/mon" "$1"; }
        wait_for() { for _ in $(seq "${LONG:-70}"); do ! grep -q "$1" "$d/seen" || return 0; kill -0 $pc || return 1; sleep 1; done; return 1; }
        case $n in
        small) wait_for "read the menu" || :; sleep 8 ;;
        pulled) wait_for "loads BytesOS" || :; tell "device_del stick"; sleep 6 ;;
        again) wait_for "has loaded" || :; sleep 2; sleep 3; echo "-- once more" >>"$d/seen"; tell system_reset; sleep 3; for _ in $(seq 60); do [ "$(grep -c 'has loaded' "$d/seen")" -lt 2 ] || break; sleep 1; done ;;
        *) wait_for "has loaded" || :; sleep "${AFTER:-25}" ;; # BytesOS starts there, and looks at its drive too
        esac
        kill $pc 2>/dev/null || :
    fi
    kill $see; last=$(grep "^[0-9.]* s: it" "$d/seen" | tail -1)
    case $n in
    small) want="read the menu, 0 %" ;;
    pulled) want="loads BytesOS, " ;;
    other) want="has looked at the drive\|has read the start program" ;;
    *) want="has loaded BytesOS, 100 %" ;;
    esac
    good=right; echo "$last" | grep -q "$want" || good=WRONG
    [ "$n" != again ] || [ "$(grep -c "has read the menu\|has loaded" "$d/seen")" -ge 4 ] || good=WRONG
    { echo "== $n: $good"; grep "s: it\|--\|cannot" "$d/seen" | awk '{l=$0; sub(/^[0-9.]* s: /,"",l); sub(/, [0-9]* %/,"",l); if (l!=was) print "   " $0; was=l; keep=$0} END {print "   " keep}'; } >"$d/said"
    [ $good = right ]
}
[ $# -gt 0 ] || set -- old new secure small again pulled other
for n in "$@"; do one "$n" 2>"/tmp/$n.err" & done
for _ in "$@"; do wait -n || ok=1; done
for n in "$@"; do cat "/tmp/$n/said" 2>/dev/null || { echo "== $n: ended early"; tail -5 "/tmp/$n.err" "/tmp/$n/qemu"; }; done
exit $ok
