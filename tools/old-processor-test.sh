#!/bin/bash
# A computer with a 32-bit processor must say so on its screen, and touch no disk
#   tools/old-processor-test.sh [PLUG.IMG]
set -eu
cd "$(dirname "$0")/.."
docker run --rm -i --network none --cpus 1 -v "$PWD/${1:-out/plug.img}:/plug.img:ro" "${PLUG_BUILDER:-bytesos-plug:1}" python3 - <<'PY'
import hashlib, re, socket, subprocess, sys, time
open("/tmp/disk", "wb").write(b"OLD SYSTEM".ljust(1 << 20, b"x")); was = hashlib.sha256(open("/tmp/disk", "rb").read()).hexdigest()
q = subprocess.Popen("qemu-system-x86_64 -cpu coreduo -m 512 -display none -vga std -monitor unix:/tmp/m,server,nowait -drive file=/tmp/disk,format=raw,if=ide "
                     "-drive if=none,id=p,format=raw,readonly=on,file=/plug.img -device piix3-usb-uhci -device usb-storage,drive=p,bootindex=1".split())
m = socket.socket(socket.AF_UNIX)
for i in range(50):
    try: m.connect("/tmp/m"); break
    except OSError: time.sleep(0.2)
def screen():                                    # what stands in the memory of the screen
    m.sendall(b"xp /4000bx 0xb8000\n"); s = b""; m.settimeout(1)
    try:
        while True: s += m.recv(1 << 16)
    except TimeoutError: pass
    b = [int(x, 16) for l in s.decode(errors="replace").splitlines() for x in re.findall(r"0x([0-9a-f]{2})\b", l.partition(": ")[2])]
    return "".join(chr(c) if 32 <= c < 127 else " " for c in b[::2])
end = time.time() + 45; t = ""
while time.time() < end and "take this drive out" not in t: time.sleep(1); t = screen()
q.kill()
ok = "32-bit processor" in t and "take this drive out" in t and hashlib.sha256(open("/tmp/disk", "rb").read()).hexdigest() == was
print("ok   a 32-bit computer says so, and its disk is as it was" if ok else "FAIL " + repr(re.sub(" +", " ", t)))
sys.exit(not ok)
PY
