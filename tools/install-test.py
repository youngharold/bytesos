# Runs in the builder, see install-test.sh
import concurrent.futures, fcntl, hashlib, json, os, random, re, shutil, socket, struct, subprocess, sys, tempfile, time
w = tempfile.mkdtemp(); say = lambda *a: print(*a, flush=True)
shutil.copy("/w/out/plug.img", f"{w}/image")
# The drive that starts the virtual computer also reports to its serial port, as in plug-test.sh
shutil.copy(f"{w}/image", f"{w}/plug.img")
run = lambda *a, **k: subprocess.run(a, check=True, capture_output=True, **k).stdout
def talkative(f):
    cfg = run("mtype", "-i", f"{f}@@1M", "::/EFI/debian/grub.cfg").decode()
    cfg = re.sub(r"(linux /plug/kernel .*)", r"\1 plug.report=ttyS0 plug.prove", cfg)
    open(f"{f}.cfg", "w").write(cfg); run("mcopy", "-o", "-i", f"{f}@@1M", f"{f}.cfg", "::/EFI/debian/grub.cfg")
open(f"{w}/broken", "wb").write(b"070701" + b"0" * 104 + b"\0" * 402)
talkative(f"{w}/plug.img"); [run("mcopy", "-i", f"{w}/plug.img@@1M", f"::/plug/{n}", w) for n in ("kernel", "system")]; shutil.copy(f"{w}/plug.img", f"{w}/image")
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
def card(name):
    t = open("/dev/net/tun", "r+b", buffering=0)
    fcntl.ioctl(t, 0x400454CA, struct.pack("16sH22x", name.encode(), 0x1002)); fcntl.ioctl(t, 0x400454CB, 1); t.close()
    fcntl.ioctl(s, 0x8914, struct.pack("16sH22x", name.encode(), 0x1043))
sums = lambda f: hashlib.file_digest(open(f, "rb"), "sha256").hexdigest()

class Computer:
    def __init__(self, kind):
        self.kind, self.d, self.n = kind, f"{w}/{kind}", 0; os.mkdir(self.d)
        with open(f"{self.d}/sata", "wb") as f:                  # an old system, with a table and its copy
            f.truncate(3 << 30); f.write(b"\xeb\x3c\x90OLD" + bytes(504) + b"\x55\xaa"); f.seek(512); f.write(b"EFI PART"); f.seek((3 << 30) - 512); f.write(b"EFI PART")
        with open(f"{self.d}/nvme", "wb") as f: f.truncate(1 << 30); f.write(random.randbytes(1 << 20))
        self.other = sums(f"{self.d}/nvme")
        for v in ("OVMF_VARS_4M.fd", "OVMF_VARS_4M.ms.fd"): shutil.copy(f"/usr/share/OVMF/{v}", self.d)
    def on(self, plug):
        self.n += 1; self.card = f"{self.kind[:4]}{self.n}"; card(self.card); self.log = f"{self.d}/log{self.n}"
        a = "qemu-system-x86_64 -accel tcg,thread=multi -smp 2 -m 1024 -display none -vga std -nic none -device qemu-xhci -device usb-kbd".split()
        a += ["-machine", "q35" + (",smm=on" if self.kind == "secure" else "")]
        if self.kind != "old":
            ms = ".ms" if self.kind == "secure" else ""
            if ms: a += "-global driver=cfi.pflash01,property=secure,value=on".split()
            a += ["-drive", f"if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M{ms}.fd", "-drive", f"if=pflash,format=raw,file={self.d}/OVMF_VARS_4M{ms}.fd"]
        if plug:
            shutil.copy(f"{w}/plug.img", f"{self.d}/plug.img"); os.truncate(f"{self.d}/plug.img", 1 << 30)
            a += f"-drive if=none,id=plug,format=raw,file={self.d}/plug.img -device usb-storage,drive=plug,bootindex=1,removable=on".split()
            a += f"-netdev tap,id=c,ifname={self.card},script=no,downscript=no -device usb-net,netdev=c".split()
        self.lan = f"lan{self.kind[:4]}{self.n}"; card(self.lan)  # its own network card, in the house's network
        a += f"-netdev tap,id=l,ifname={self.lan},script=no,downscript=no -device {'e1000' if self.kind == 'old' else 'e1000e'},netdev=l".split()
        a += f"-drive if=none,id=s,format=raw,file={self.d}/sata -device ich9-ahci,id=ah -device ide-hd,drive=s,bus=ah.0,serial=S1,bootindex=2".split()
        a += f"-drive if=none,id=v,format=raw,file={self.d}/nvme -device nvme,drive=v,serial=N1 -serial file:{self.log} -serial null".split()
        self.q = subprocess.Popen(a, stdout=open(f"{self.log}.qemu", "w"), stderr=subprocess.STDOUT); self.at = time.time()
    def off(self): self.q.kill(); self.q.wait()
    def report(self, most=100):
        while time.time() < self.at + most:
            m = re.findall(rb"REPORT (\{.*\})", open(self.log, "rb").read() if os.path.exists(self.log) else b"")
            if m: return json.loads(m[-1])
            if self.q.poll() is not None: break
            time.sleep(0.5)
        raise Exception(f"{self.kind}: no report from start {self.n}")
    def reach(self, *do, wait=90):
        p = subprocess.run(["/w/build/plug/reach", "-key", f"{self.d}/home", "-at", f"[{self.ip}%{self.card}]:4244", *do], capture_output=True, timeout=wait)
        return p.returncode, p.stdout.decode(errors="replace").strip(), p.stderr.decode(errors="replace").strip()
    def home(self, *do, key="home", wait=90):   # without the phone, by its name
        p = subprocess.run(["/w/build/plug/reach", "-key", f"{self.d}/{key}", *do], capture_output=True, timeout=wait)
        return p.returncode, p.stdout.decode(errors="replace").strip(), p.stderr.decode(errors="replace").strip()
    def silent(self, *questions):               # nobody else gets an answer in the house's network
        u = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM); u.settimeout(2); i = socket.if_nametoindex(self.lan)
        for q in questions:
            u.sendto(q, ("ff02::1", 4242, 0, i))
        try: return f"answers a stranger: {u.recvfrom(200)}"
        except socket.timeout: return ""
    def meet(self):
        u = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM); u.settimeout(1); i = socket.if_nametoindex(self.card)
        for _ in range(30):
            u.sendto(b"BytesOS?", ("ff02::1", 4242, 0, i))
            try: self.ip = u.recvfrom(64)[1][0].split("%")[0]; break
            except socket.timeout: pass
        for _ in range(20):
            who = re.search(r"-phone (\S{43}) once", self.reach("hello")[2])
            if who: break
            time.sleep(0.5)
        r = self.reach("-phone", who[1], "hello"); assert r[1] == "BytesOS", r

def test(kind):
    c = Computer(kind); out = []
    c.on(True); r = c.report(); assert r["disks_locked"] and not r.get("own_disk"), r; c.meet()
    disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); assert disk["gb"] == 3, disk
    bad = c.reach("install", "sdz", f"{w}/image"); assert bad[0], "installs on a disk that is not there"
    # Cut the power somewhere in the middle of writing: the first sector is empty then
    p = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "-at", f"[{c.ip}%{c.card}]:4244", "install", disk["name"], f"{w}/image"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    end = time.time() + 60; empty = lambda: not any(open(f"{c.d}/sata", "rb").read(512))
    while time.time() < end and not empty(): time.sleep(0.01)
    time.sleep(random.uniform(0, 0.3)); c.off(); p.wait()
    out.append("power cut " + ("in the middle" if empty() else "too late, it was ready already"))
    # Once more until it is ready, and then again: the same computer gets a second name
    c.on(True); c.report(); c.meet(); r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0, r; c.off()
    c.on(True); c.report(); c.meet(); t = time.time()
    r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0 and len(r[1]) == 43, r
    out.append(f"finished by the plug in {time.time() - t:.0f} s"); time.sleep(1); c.off()
    assert sums(f"{c.d}/nvme") == c.other, "THE OTHER DISK HAS CHANGED"
    c.on(False); r = c.report(); t = time.time() - c.at
    assert r.get("own_disk") == disk["name"] and r["disks_locked"], r
    assert r["start"] == {"old": "BIOS", "new": "UEFI", "secure": "UEFI, Secure Boot"}[kind], r["start"]
    assert sums(f"{c.d}/nvme") == c.other, "THE OTHER DISK HAS CHANGED"
    out.append(f"starts from its own disk without the plug, report after {t:.0f} s, all disks locked again")
    # Its own network: home finds it by its name, and nobody else hears anything
    me = r["model"][:8]; r = c.home("-on", me, "hello"); assert r[1] == "BytesOS", r
    at = re.search(r"\[(fe80\S+)%" + c.lan + r"\]:4244", c.home("find")[1]); assert at, c.home("find")
    q = c.silent(b"BytesOS?", b"BytesOS? " + b"A" * 43); assert not q, q
    thief = c.home("-on", me, "hello", key="home"); assert thief[0] == 0
    shutil.copy(f"{c.d}/home.computers", f"{c.d}/thief.computers")
    names = [l.split()[0] for l in open(f"{c.d}/home.computers")]; assert len(names) > 1; name = names[-1]
    p = c.home("-at", f"[{at[1]}%{c.lan}]:4244", "-phone", names[0], "hello"); assert p[0], "its old name still counts"
    p = c.home("-at", f"[{at[1]}%{c.lan}]:4244", "-phone", name, "hello", key="thief"); assert p[0], ("A STRANGER COMES IN", p)
    for port in (4242, 22, 80):
        x = socket.socket(socket.AF_INET6); x.settimeout(2)
        try: x.connect((at[1], port, 0, socket.if_nametoindex(c.lan))); raise Exception(f"PORT {port} IS OPEN")
        except (ConnectionRefusedError, socket.timeout): pass
    p = c.home("-on", me, "install", "nvme0n1", f"{w}/image"); assert p[0] and "only through the phone" in p[2], p
    # Another BytesOS in its memory, over the network, and it is still the same one
    up = lambda: float(c.home("-on", me, "file", "/proc/uptime", wait=120)[1].split()[0])
    before = up(); t = time.time(); r = c.home("-on", me, "system", f"{w}/kernel", f"{w}/system", wait=120); assert r[0] == 0, r
    time.sleep(3)
    while True:
        try:
            if up() < before + 2: break
        except (IndexError, ValueError): pass
        assert time.time() < t + 150, "the new system does not come back"
    out.append(f"home works on it over the network, a new system in its memory answers after {time.time() - t:.0f} s")
    # Three more starts, and each time somebody just pulls the power at some moment
    for i in range(3):
        c.off(); c.on(False); time.sleep(random.uniform(0, 14)); c.off(); c.on(False); r = c.report(); assert r.get("own_disk") and r["disks_locked"], r
        r = c.home("-on", me, "hello"); assert r[1] == "BytesOS", r
    out.append("three more starts without the phone, after three power cuts")
    # A new system for good, in the first spare place
    def place(want, most=200):                  # which one runs, when it answers again
        end = time.time() + most; got = "nobody"
        while time.time() < end:
            r = c.home("-on", me, "report", wait=120)
            if r[0] == 0 and r[1].startswith("{"):
                got = json.loads(r[1]).get("place", "")
                if got == want: return
            time.sleep(2)
        raise Exception(f"place {want!r} does not run, but {got!r}")
    t = time.time(); r = c.home("-on", me, "update", f"{w}/kernel", f"{w}/system", wait=400); assert r[1] == "it runs the new one", r
    place("1"); out.append(f"an update runs after {time.time() - t:.0f} s")
    time.sleep(3); c.off(); c.on(False); place("1")
    # One that does not start: the one before comes back by itself
    t = time.time(); r = c.home("-on", me, "system", f"{w}/kernel", f"{w}/broken", wait=120)
    time.sleep(10); place("1", 240); out.append(f"a broken system in the memory is gone after {time.time() - t:.0f} s")
    p = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "-on", me, "update", f"{w}/kernel", f"{w}/broken"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    t = time.time(); time.sleep(25); place("1", 240); p.kill(); out.append(f"after a broken update the one before is back in {time.time() - t:.0f} s")
    # The place itself is damaged: the first system stays
    c.off(); f = open(f"{c.d}/sata", "r+b"); keep = 48 << 20
    f.seek(keep + (1 << 20) + 5000); f.write(b"DAMAGED"); f.close(); c.on(False); place(""); out.append("with a damaged place the first system stays")
    c.off(); assert sums(f"{c.d}/nvme") == c.other, "THE OTHER DISK HAS CHANGED"
    return "right " + kind + ": " + ", ".join(out)
bad = 0
with concurrent.futures.ThreadPoolExecutor() as x:
    for k, f in [(k, x.submit(test, k)) for k in sys.argv[1:]]:
        try: say(f.result())
        except Exception as e: bad = 1; say(f"WRONG {k}: {type(e).__name__} {str(e)[:600]}")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
