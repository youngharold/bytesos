#!/bin/bash
# Start out/plug.img in virtual computers: the old way, the new way and with
# Secure Boot. Their disks must be the same afterwards, to the last bit. A fourth
# one has a cable to a pretended phone and a network card of its own, and may
# answer on the cable only, also after the cable was pulled out once. The fifth
# one gets nothing but the drive, and has to eject it once BytesOS runs.
# "cable" also lets home in and starts the same system once more from its memory.
# With SECURE=1 that one has Secure Boot on.
set -eu
cd "$(dirname "$0")/.."
if [ ! -e /pc ]; then
    exec docker run --rm --network none --cap-add NET_ADMIN --device /dev/net/tun \
        -e SECURE="${SECURE:-}" --sysctl net.ipv6.conf.all.disable_ipv6=0 --sysctl net.ipv6.conf.default.disable_ipv6=0 --cpus "${CPUS:-3}" -v "$PWD:/w" "${PLUG_BUILDER:-bytesos-plug:1}" bash /w/tools/plug-test.sh "$@"
fi
w=$(mktemp -d); o=/w/build/plug/test; rm -rf /w/build/plug/test; mkdir -p "$o"
# The same drive, but its report also goes to the serial port
cp /w/out/plug.img "$w/plug.img"
mcopy -i "$w/plug.img@@1M" ::/EFI/debian/grub.cfg "$w/grub.cfg"
mcopy -i "$w/plug.img@@1M" ::/plug/kernel ::/plug/system "$w/"; export w
sed -i 's/consoleblank=0/consoleblank=0 plug.prove plug.drive=46f4:0001 plug.report=ttyS0 console=ttyS0 console=tty0/' "$w/grub.cfg"
mcopy -o -i "$w/plug.img@@1M" "$w/grub.cfg" ::/EFI/debian/grub.cfg
truncate -s 1G "$w/plug.img"   # as the phone shows it
python3 - "$w" <<'PY'
import os, random, struct, sys
w = sys.argv[1]; r = random.Random(7)
def disk(name, mb, kind, off, magic):       # one partition with a known system on it
    d = bytearray(r.randbytes(mb << 20)); d[:512] = bytes(512); p = 2048 * 512
    d[0x1be:0x1ce] = struct.pack("<B3sB3sII", 0, b"\xfe\xff\xff", kind, b"\xfe\xff\xff", 2048, (mb << 11) - 2048); d[0x1fe:0x200] = b"\x55\xaa"
    d[p:p + 512] = bytes(512); d[p + off:p + off + len(magic)] = magic
    open(f"{w}/{name}", "wb").write(d)
disk("sata", 96, 7, 3, b"NTFS    "); disk("nvme", 64, 0x83, 0x438, b"\x53\xef")
PY
(cd "$w" && sha256sum sata nvme >before)
one() { # one NAME QEMU-ARGUMENTS...
    n=$1; shift; net="-nic none -netdev user,id=n,restrict=on -device usb-net,netdev=n"
    if [ $n = cable ]; then
        python3 - <<'PY'
import fcntl, socket, struct
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
for name in (b"cable", b"lan", b"later"):   # network cards that stay, and are switched on
    t = open("/dev/net/tun", "r+b", buffering=0)
    fcntl.ioctl(t, 0x400454CA, struct.pack("16sH22x", name, 0x1002)); fcntl.ioctl(t, 0x400454CB, 1); t.close()
    fcntl.ioctl(s, 0x8914, struct.pack("16sH22x", name, 0x1043))
PY
        net="-nic none"
        for c in cable:usb-net lan:e1000; do net="$net -netdev tap,id=${c%:*},ifname=${c%:*},script=no,downscript=no -device ${c#*:},netdev=${c%:*},id=card-${c%:*}"; done
        # QEMU can lose a cable whose card it takes away, so the second time has its own
        net="$net -netdev tap,id=later,ifname=later,script=no,downscript=no"
    fi
    [ $n != alone ] || net="-nic none"
    usb=qemu-xhci
    # Old computers have another kind of USB port: one part for fast things, one for slow ones
    [ $n != old ] || usb="ich9-usb-ehci1,id=usb,addr=1d.7,multifunction=on -device ich9-usb-uhci1,masterbus=usb.0,firstport=0,addr=1d.0,multifunction=on -device ich9-usb-uhci2,masterbus=usb.0,firstport=2,addr=1d.1,multifunction=on -device ich9-usb-uhci3,masterbus=usb.0,firstport=4,addr=1d.2,multifunction=on"
    for d in sata nvme plug.img; do cp --reflink=auto --sparse=always "$w/$d" "$w/$n-$d"; done
    timeout "${LONG:-100}" qemu-system-x86_64 -accel tcg,thread=multi -smp 2 -m 1024 -display none -vga std \
        -smbios type=1,manufacturer="Test Works",product="Virtual $n",serial=SERIAL-OF-ONE -smbios type=0,date=05/06/2014,version=A07 \
        -device $usb -drive if=none,id=plug,format=raw,file="$w/$n-plug.img" -device usb-storage,drive=plug,bootindex=1,removable=on \
        $net -device usb-kbd \
        -drive if=none,id=s,format=raw,file="$w/$n-sata" -device ich9-ahci,id=ah -device ide-hd,drive=s,bus=ah.0,serial=S1,model="TEST DISK" \
        -drive if=none,id=v,format=raw,file="$w/$n-nvme" -device nvme,drive=v,serial=N1 \
        -serial file:"$o/$n.log" -monitor unix:"$w/$n.mon",server,nowait "$@" >"$o/$n.qemu" 2>&1 &
    q=$!; s=$(date +%s)
    until grep -aq '^REPORT .*}' "$o/$n.log" 2>/dev/null; do kill -0 $q 2>/dev/null || break; sleep 1; done
    t=$(($(date +%s) - s)); sleep 1; talk=
    [ $n != cable ] || talk=$(python3 - "$w/$n.mon" <<'PY'
import json, socket, sys, time
def ask(card, tries):                       # who is there?
    u = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM); u.settimeout(1); i = socket.if_nametoindex(card)
    for _ in range(tries):
        u.sendto(b"BytesOS?", ("ff02::1", 4242, 0, i))
        try:
            b, a = u.recvfrom(64); return a if b == b"BytesOS" else None
        except socket.timeout: pass
def get(a, path):
    c = socket.create_connection(a[:2] if "%" in a[0] else (f"{a[0]}%{socket.if_indextoname(a[3])}", 4242), 4)
    c.sendall(f"GET {path} HTTP/1.0\r\n\r\n".encode()); d = b""
    while (x := c.recv(65536)): d += x
    return d
a = ask("cable", 15)
if not a: print("nobody answers on the cable"); raise SystemExit
r = json.loads(get(a, "/report").split(b"\r\n\r\n", 1)[1])
bad = []
if not r["disks_locked"] or len(r["rows"]) < 4: bad.append("report over the cable")
import io, tarfile
s = time.time(); h, d = get(a, "/machine").split(b"\r\n\r\n", 1); s = time.time() - s
try:
    t = tarfile.open(fileobj=io.BytesIO(d)); names = t.getnames(); log = t.extractfile("kernel-log.txt").read()
    print(f"a description of {len(names)} files, {len(d)} bytes, {s:.1f} s", file=sys.stderr)
    if len(names) < 200 or b"Linux version" not in log or not any(n.endswith("/DSDT") for n in names) or not any(n.endswith("/driver") for n in names): bad.append("the description lacks something")
    if b"SERIAL-OF-ONE" in b"".join(t.extractfile(n).read() for n in names): bad.append("THE DESCRIPTION SAYS WHICH ONE IT IS")
except Exception as e: bad.append(f"no description: {e}")
if b" 404 " not in get(a, "/")[:40]: bad.append("offers more than the report")
if ask("lan", 4): bad.append("ANSWERS ON ITS OWN NETWORK CARD")
i = socket.if_nametoindex("lan")            # and its cable address must not work from there either
for h in [a[0].split("%")[0]]:
    s = socket.socket(socket.AF_INET6); s.settimeout(2)
    try: s.connect((h, 4242, 0, i)); bad.append("OPEN ON ITS OWN NETWORK CARD")
    except OSError: pass
import os, re, subprocess
w = os.environ["w"]
def reach(*do, key="home", wait=30):
    p = subprocess.run(["/w/build/plug/reach", "-key", f"{w}/{key}", "-at", f"[{a[0].split('%')[0]}%cable]:4244", *do], capture_output=True, timeout=wait)
    return p.returncode, p.stdout, p.stderr.decode(errors="replace")
def up():
    r = reach("file", "/proc/uptime")
    if r[0]: raise OSError(r[2])
    return float(r[1].split()[0])
who = re.search(r"-phone (\S{43}) once", reach("hello")[2])
if not who: bad.append("the door says nothing")
elif reach("-phone", who[1], "hello")[1] != b"BytesOS\n": bad.append("the door is shut")
else:
    if reach("-phone", who[1], "hello", key="thief")[0] == 0: bad.append("LETS A SECOND PHONE IN")
    if b"processor" not in reach("file", "/proc/cpuinfo")[1]: bad.append("nothing to read")
    if reach("file", "/proc/kcore")[0] == 0 or reach("file", "/dev/sda")[0] == 0: bad.append("TELLS TOO MUCH")
    before = up(); t = time.time(); r = reach("system", f"{w}/kernel", f"{w}/system", wait=60)
    if r[0]: bad.append("no new system: " + r[2].strip()[-200:])
    else:
        now = None
        while time.time() - t < 80:
            time.sleep(1)
            try: now = up()
            except Exception: continue
            if now < before + time.time() - t - 3: break
        else: bad.append("the new system does not answer")
        if reach("hello", key="thief")[0] == 0: bad.append("THE NEW SYSTEM LETS A SECOND PHONE IN")
        if reach("file", "/door.next")[0] == 0: bad.append("THE KEY LIES AROUND")
        print(f"started again from memory, answers after {time.time() - t:.0f} s with the same key, it runs for {now} s", file=sys.stderr)
m = socket.socket(socket.AF_UNIX); m.connect(sys.argv[1])
m.send(b"device_del card-cable\n"); time.sleep(3)   # pulled out and plugged in again
m.send(b"device_add usb-net,netdev=later,id=again\n")
a = ask("later", 15)
if not a: bad.append("silent after it was plugged in again")
m.close()
if a and b'"disks_locked":true' not in get(a, "/report"): bad.append("no report after it was plugged in again")
print(", ".join(bad) or "talks on the cable only, also when plugged in again"); time.sleep(1)
PY
    ) || talk="the talk over the cable ended early"
    [ $n != alone ] || talk=$(python3 - "$w/$n.mon" <<'PY'
import socket, sys, time
m = socket.socket(socket.AF_UNIX); m.connect(sys.argv[1]); m.settimeout(1)
def info():
    m.send(b"info block plug\n"); b = b""
    try:
        while True: b += m.recv(65536)
    except socket.timeout: return b.decode(errors="replace")
for _ in range(20):
    s = info()
    if "tray open" in s: print("the drive is ejected"); break
else: print("THE DRIVE IS STILL IN", s[-200:])
PY
    ) || talk="nobody could look at the drive"
    python3 - "$w/$n.mon" "$o/$n.ppm" <<'PY' || true
import socket, sys, time
s = socket.socket(socket.AF_UNIX); s.connect(sys.argv[1]); s.settimeout(5)
s.send(f"screendump {sys.argv[2]}\n".encode()); time.sleep(1.5)
s.send(b"sendkey o\n"); time.sleep(6)            # switch it off the way its owner would
PY
    python3 - "$o/$n" <<'PY' || true
import struct, sys, zlib                  # the picture as PNG
b = open(sys.argv[1] + ".ppm", "rb").read(); _, size, _, px = b.split(b"\n", 3); W, H = map(int, size.split())
rows = b"".join(b"\0" + px[y * W * 3:(y + 1) * W * 3] for y in range(H))
part = lambda t, d: struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d))
open(sys.argv[1] + ".png", "wb").write(b"\x89PNG\r\n\x1a\n" + part(b"IHDR", struct.pack(">IIBBBBB", W, H, 8, 2, 0, 0, 0)) + part(b"IDAT", zlib.compress(rows)) + part(b"IEND", b""))
PY
    rm -f "$o/$n.ppm"
    if kill -0 $q 2>/dev/null; then off="did not switch off"; kill $q; else off="switched off"; fi
    wait $q 2>/dev/null || true
    for d in sata nvme; do cp "$w/$n-$d" "$w/$d.after"; done
    same=$(cd "$w"; for d in sata nvme; do [ "$(sha256sum <"$n-$d")" = "$(sha256sum <"$d")" ] || echo "$d CHANGED"; done)
    python3 - "$o/$n.log" "$n" "$t" "$off" "${same:-the disks are the same}" "$talk" <<'PY'
import json, sys
log, n, t, off, same, talk = sys.argv[1:]
r = [l for l in open(log, errors="replace") if l.startswith("REPORT ")]
if not r: print(f"WRONG {n}: no report after {t} s, {off}, {same}"); sys.exit(1)
r = json.loads(r[0][7:]); d = {x["kind"]: x for x in r["disks"]}
want = {"old": "BIOS", "new": "UEFI", "secure": "UEFI, Secure Boot", "cable": "UEFI, Secure Boot" if __import__("os").environ.get("SECURE") else "BIOS", "alone": "UEFI"}[n]
bad = [w for w, ok in {
    "start " + r["start"]: r["start"] == want, "maker": r["maker"] == "Test Works" and r["year"] == "2014",
    "locks": r["disks_locked"] and all(x["locked"] for x in r["disks"]), "disks": len(r["disks"]) == 2,
    "Windows": any(x.get("contents") == "Windows" for x in r["disks"]), "Linux": any(x.get("contents") == "Linux" for x in r["disks"]),
    "health": all(x["health"] == "good" for x in r["disks"]), "its own network card": n != "cable" or any(x["kind"] == "cable" and x.get("driver", "").startswith("e1000") for x in r["network"]), "plug's network": n == "alone" or any(x["kind"] == "plug" for x in r["network"]),
    off: off == "switched off", same: same == "the disks are the same",
    talk: not talk or talk.startswith("talks on the cable only") or talk == "the drive is ejected"}.items() if not ok]
print("WRONG" if bad else "right", f"{n}: report after {t} s, {off}, {same}" + (f", {talk}" if talk else "") + (", but: " + ", ".join(bad) if bad else ""))
sys.exit(bool(bad))
PY
}
declare -A run
if [ $# -eq 0 ]; then set -- old new secure cable alone; fi
for n; do
    [ $n$SECURE != cable1 ] || set_secure=1
    case $n in
    old|cable) if [ -n "${set_secure:-}" ]; then cp /usr/share/OVMF/OVMF_VARS_4M.ms.fd "$w/v3"; set_secure=
        one cable -machine q35,smm=on -global driver=cfi.pflash01,property=secure,value=on -drive if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.ms.fd -drive if=pflash,format=raw,file="$w/v3" & run[$n]=$!; continue; fi
        one $n -machine q35 & run[$n]=$! ;;
    new|alone) cp /usr/share/OVMF/OVMF_VARS_4M.fd "$w/v1-$n"
        one $n -machine q35 -drive if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.fd -drive if=pflash,format=raw,file="$w/v1-$n" & run[$n]=$! ;;
    secure) cp /usr/share/OVMF/OVMF_VARS_4M.ms.fd "$w/v2"
        one secure -machine q35,smm=on -global driver=cfi.pflash01,property=secure,value=on -drive if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.ms.fd -drive if=pflash,format=raw,file="$w/v2" & run[$n]=$! ;;
    esac
done
bad=0
for n; do wait "${run[$n]}" || { echo "NOT PASSED: $n"; bad=1; }; done
exit $bad
