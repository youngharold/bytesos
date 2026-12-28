#!/bin/bash
# Start out/plug.img in virtual computers, the old way, the new way and with Secure Boot, and
# tap B: "Bytes Kernel (first try)". It has to start, one key presses the button of its
# program, Esc ends it. With Secure Boot it must say why it cannot start, and BytesOS starts.
# The last one taps Esc instead, as many start menus want it: BytesOS has to start at once.
# On a screen without memory of its own ("blind") the kernel gives up, and the computer starts
# again by itself. Their disks must be the same afterwards, to the last bit. plug-test.sh tests the other entry.
set -eu
cd "$(dirname "$0")/.."
[ -e /pc ] || exec docker run --rm --network none --cpus "${CPUS:-3}" -v "$PWD:/w" "${PLUG_BUILDER:-bytesos-plug:1}" bash /w/tools/first-try-test.sh "$@"
[ $# -gt 0 ] || set -- old new secure esc blind
mkdir -p /w/build/plug/try; exec python3 - "$@" <<'PY'
import concurrent.futures, hashlib, os, random, re, shutil, socket, subprocess, sys, tempfile, time
w = tempfile.mkdtemp(); o = "/w/build/plug/try"
def one(n):
    d = f"{w}/{n}"; os.mkdir(d); shutil.copy("/w/out/plug.img", f"{d}/plug"); os.truncate(f"{d}/plug", 1 << 30)
    if n == "esc":                          # BytesOS tells the serial port that it is there
        c = subprocess.run(["mtype", "-i", f"{d}/plug@@1M", "::/EFI/debian/grub.cfg"], check=True, capture_output=True).stdout
        open(f"{d}/cfg", "wb").write(c.replace(b"consoleblank=0", b"consoleblank=0 plug.report=ttyS0")); subprocess.run(["mcopy", "-o", "-i", f"{d}/plug@@1M", f"{d}/cfg", "::/EFI/debian/grub.cfg"], check=True)
    r = random.Random(n)
    for disk in ("sata", "nvme"): open(f"{d}/{disk}", "wb").write(r.randbytes(32 << 20))
    sums = lambda: [hashlib.file_digest(open(f"{d}/{x}", "rb"), "sha256").hexdigest() for x in ("sata", "nvme", "plug")]
    before = sums(); log = f"{o}/{n}.log"; open(log, "w").close(); kind = {"new": "", "blind": "", "secure": ".ms"}.get(n); f = "/usr/share/OVMF/OVMF_"
    firmware = []
    if kind is not None:
        shutil.copy(f"{f}VARS_4M{kind}.fd", f"{d}/v")
        firmware = ["-drive", f"if=pflash,format=raw,readonly=on,file={f}CODE_4M{kind}.fd", "-drive", f"if=pflash,format=raw,file={d}/v"]
        if kind: firmware += ["-global", "driver=cfi.pflash01,property=secure,value=on"]
    q = subprocess.Popen(["qemu-system-x86_64", "-machine", "q35,smm=on", "-accel", "tcg,thread=multi", "-smp", "2", "-m", "512", "-display", "none", *(["-vga", "none", "-device", "virtio-gpu-pci"] if n == "blind" else ["-vga", "std"]), "-nic", "none", "-no-reboot",
        "-device", "qemu-xhci", "-drive", f"if=none,id=plug,format=raw,file={d}/plug", "-device", "usb-storage,drive=plug,bootindex=1,removable=on",
        "-drive", f"if=none,id=s,format=raw,file={d}/sata", "-device", "ich9-ahci,id=ah", "-device", "ide-hd,drive=s,bus=ah.0",
        "-drive", f"if=none,id=v,format=raw,file={d}/nvme", "-device", "nvme,drive=v,serial=N1", "-serial", f"file:{log}", "-monitor", f"unix:{d}/mon,server,nowait", *firmware], stderr=open(f"{o}/{n}.qemu", "w"))
    m = socket.socket(socket.AF_UNIX)
    while True:
        try: m.connect(f"{d}/mon"); break
        except OSError: time.sleep(.1)
    say = lambda *c: [(m.send(x.encode() + b"\n"), time.sleep(.3)) for x in c]
    text = lambda: open(log, errors="replace").read().replace("\r", "")
    def until(what, wait):
        end = time.time() + wait
        while time.time() < end and q.poll() is None:
            if re.search(what, text()): return True
            time.sleep(.2)
        return bool(re.search(what, text()))
    def dots():                             # what is on the screen
        say(f"screendump {d}/p"); time.sleep(.3)
        try: return open(f"{d}/p", "rb").read()
        except OSError: return b""
    start = time.time(); bad = []
    # Somebody holds B down, and the keyboard says it again and again, until something of ours is on the screen or in the log
    done = {"secure": "cannot start while Secure Boot is on", "esc": "REPORT"}.get(n, "came from")
    while time.time() - start < 60 and not re.search(done, text()): m.send(b"sendkey esc 30\n" if n == "esc" else b"sendkey b 30\n"); time.sleep(.1)
    if n == "esc":
        if "REPORT" not in text(): bad.append("BytesOS does not start")
        q.terminate(); t = time.time() - start
    elif n == "blind":
        if not until("kind of dots 3", 10): bad.append("not the screen this test is for")
        try: q.wait(40)
        except subprocess.TimeoutExpired: bad.append("it does not end"); q.kill()
        t = time.time() - start
    elif n == "secure":
        dots(); shutil.copy(f"{d}/p", f"{o}/{n}.ppm")
        if not re.search(done, text()): bad.append("it does not say why")
        if not until("BytesOS starts", 20): bad.append("BytesOS does not start after that")
        if "came from" in text(): bad.append("IT STARTED")
        q.terminate(); t = 0
    else:
        if not until("Space, Enter", 40): bad.append("the kernel did not come up")
        t = time.time() - start; say("sendkey spc")
        if not until("pressed +1 times", 5): bad.append("the button was not pressed")
        dots(); shutil.copy(f"{d}/p", f"{o}/{n}.ppm") if os.path.exists(f"{d}/p") else None
        say("sendkey esc")
        try: q.wait(15)
        except subprocess.TimeoutExpired: bad.append("no restart after Esc"); q.kill()
        if not re.search("^restart", text(), re.M): bad.append("no end in the log")
        if ("came from    an old BIOS" if n == "old" else "came from    UEFI") not in text(): bad.append("came another way")
    q.wait()
    if sums() != before: bad.append("A DISK HAS CHANGED")
    return n, bad, t
wrong = 0
with concurrent.futures.ThreadPoolExecutor(2) as pool:
    for n, bad, t in pool.map(one, sys.argv[1:]):
        wrong |= bool(bad)
        print("WRONG" if bad else "right", f"{n}:", ", ".join(bad) or ("says that it cannot start with Secure Boot, BytesOS starts" if n == "secure" else f"BytesOS starts, {t:.0f} s" if n == "esc" else f"cannot use this screen, restart after {t:.0f} s" if n == "blind" else f"the first try ran, button and Esc work, {t:.0f} s after the start") + ", the disks are the same")
sys.exit(wrong)
PY
