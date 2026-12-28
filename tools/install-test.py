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
talkative(f"{w}/plug.img"); shutil.copy(f"{w}/plug.img", f"{w}/image")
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
    # Cut the power somewhere in the middle of writing
    p = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "-at", f"[{c.ip}%{c.card}]:4244", "install", disk["name"], f"{w}/image"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    end = time.time() + 60
    while time.time() < end and open(f"{c.d}/sata", "rb").read(6) == b"\xeb\x3c\x90OLD": time.sleep(0.02)
    time.sleep(random.uniform(0, 1.2)); c.off(); p.wait()
    first = open(f"{c.d}/sata", "rb").read(512); state = "ready already" if first[510:] == b"\x55\xaa" else "not started yet" if first[:3] == b"\xeb\x3c\x90" else "in the middle"
    out.append(f"power cut {state}")
    c.on(True); c.report(); c.meet(); t = time.time()
    r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0 and len(r[1]) == 43, r
    out.append(f"finished by the plug in {time.time() - t:.0f} s"); time.sleep(1); c.off()
    assert sums(f"{c.d}/nvme") == c.other, "THE OTHER DISK HAS CHANGED"
    c.on(False); r = c.report(); t = time.time() - c.at; c.off()
    assert r.get("own_disk") == disk["name"] and r["disks_locked"], r
    assert r["start"] == {"old": "BIOS", "new": "UEFI", "secure": "UEFI, Secure Boot"}[kind], r["start"]
    assert sums(f"{c.d}/nvme") == c.other, "THE OTHER DISK HAS CHANGED"
    out.append(f"starts from its own disk without the plug, report after {t:.0f} s, all disks locked again")
    return "right " + kind + ": " + ", ".join(out)
bad = 0
with concurrent.futures.ThreadPoolExecutor() as x:
    for k, f in [(k, x.submit(test, k)) for k in sys.argv[1:]]:
        try: say(f.result())
        except Exception as e: bad = 1; say(f"WRONG {k}: {type(e).__name__} {str(e)[:600]}")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
