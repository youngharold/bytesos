# Virtual computers for install-test.py and work-test.py. Runs in the builder
import concurrent.futures, fcntl, hashlib, json, os, random, re, shutil, socket, struct, subprocess, sys, tempfile, threading, time
w = tempfile.mkdtemp(); say = lambda *a: print(*a, flush=True)
shutil.copy(os.environ.get("IMAGE", "/w/out/plug.img"), f"{w}/image")
# The drive that starts the virtual computer also reports to its serial port, as in plug-test.sh
shutil.copy(f"{w}/image", f"{w}/plug.img")
run = lambda *a, **k: subprocess.run(a, check=True, capture_output=True, **k).stdout
def talkative(f):
    cfg = run("mtype", "-i", f"{f}@@1M", "::/EFI/debian/grub.cfg").decode()
    cfg = re.sub(r"(linux /plug/kernel .*)", r"\1 plug.report=ttyS0 plug.prove", cfg)
    open(f"{f}.cfg", "w").write(cfg); run("mcopy", "-o", "-i", f"{f}@@1M", f"{f}.cfg", "::/EFI/debian/grub.cfg")
open(f"{w}/broken", "wb").write(b"070701" + b"0" * 104 + b"\0" * 402)
talkative(f"{w}/plug.img"); [run("mcopy", "-i", f"{w}/plug.img@@1M", f"::/plug/{n}", w) for n in ("kernel", "system")]; shutil.copy(f"{w}/plug.img", f"{w}/image")
way = os.environ.get("WAY", "")                  # as if the phone had found out that only this way helps: "2 psmouse"
if way:
    n, *less = way.split(); open(f"{w}/way.cfg", "wb").write(f"set way={n}\nset without={','.join(less)}\n".encode().ljust(512, b"\n"))
    run("mcopy", "-o", "-i", f"{w}/plug.img@@1M", f"{w}/way.cfg", "::/")
def goes(r):                                      # does it say that it was started like that?
    n, *less = way.split() or ["1"]; assert (str(r.get("way") or 1), r.get("without") or []) == (n, less), (way, r.get("way"), r.get("without"))
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
def card(name):
    t = open("/dev/net/tun", "r+b", buffering=0)
    fcntl.ioctl(t, 0x400454CA, struct.pack("16sH22x", name.encode(), 0x1002)); fcntl.ioctl(t, 0x400454CB, 1); t.close()
    fcntl.ioctl(s, 0x8914, struct.pack("16sH22x", name.encode(), 0x1043))
sums = lambda f: hashlib.file_digest(open(f, "rb"), "sha256").hexdigest()

class Computer:
    def __init__(self, kind, cpu="", memory=1024):
        self.cpu, self.memory = cpu, memory
        self.kind, self.d, self.n = kind, f"{w}/{kind}", 0; os.mkdir(self.d)
        with open(f"{self.d}/sata", "wb") as f:                  # an old system, with a table and its copy
            f.truncate(3 << 30); f.write(b"\xeb\x3c\x90OLD" + bytes(504) + b"\x55\xaa"); f.seek(512); f.write(b"EFI PART"); f.seek((3 << 30) - 512); f.write(b"EFI PART")
        with open(f"{self.d}/nvme", "wb") as f: f.truncate(1 << 30); f.write(random.randbytes(1 << 20))
        self.other = sums(f"{self.d}/nvme")
        for v in ("OVMF_VARS_4M.fd", "OVMF_VARS_4M.ms.fd"): shutil.copy(f"/usr/share/OVMF/{v}", self.d)
    def on(self, plug):
        self.n += 1; self.card = f"{self.kind[:4]}{self.n}"; card(self.card); self.log = f"{self.d}/log{self.n}"
        a = "qemu-system-x86_64 -accel tcg,thread=multi -smp 2 -display none -nic none -device qemu-xhci -device usb-kbd".split() + ["-vga", getattr(self, "vga", "std")]
        a += "-global ICH9-LPC.noreboot=off -action watchdog=reset".split()  # the clock in its chipset
        a += ["-D", f"{self.log}.trace"] + [x for e in ("pci_cfg_write", "e1000e_rx_set_rctl", "e1000e_core_ctrl_sw_reset", "e1000e_rx_written_to_guest") for x in ("-trace", f"enable={e}")]
        a += ["-m", str(self.memory)] + (["-cpu", self.cpu] if self.cpu else [])
        a += ["-machine", "q35" + (",smm=on" if self.kind == "secure" else "")]
        if self.kind != "old":
            ms = ".ms" if self.kind == "secure" else ""
            if ms: a += "-global driver=cfi.pflash01,property=secure,value=on".split()
            a += ["-drive", f"if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M{ms}.fd", "-drive", f"if=pflash,format=raw,file={self.d}/OVMF_VARS_4M{ms}.fd"]
        if plug:
            shutil.copy(f"{w}/plug.img", f"{self.d}/plug.img"); os.truncate(f"{self.d}/plug.img", 1 << 30)
            a += f"-drive if=none,id=plug,format=raw,file={self.d}/plug.img -device usb-storage,drive=plug,id=drive,bootindex=1,removable=on".split()
        if plug == "stick":                      # only a drive, and one line in it says whose it is
            open(f"{self.d}/home.cfg", "w").write("set whose=plug.home=" + self.home("name")[1] + "\n")
            run("mcopy", "-o", "-i", f"{self.d}/plug.img@@1M", f"{self.d}/home.cfg", "::/")
            if os.path.exists(f"{self.d}/wifi.cpio"): run("mcopy", "-o", "-i", f"{self.d}/plug.img@@1M", f"{self.d}/wifi.cpio", "::/")
        elif plug and plug != "bare":            # a bare one says nothing about a home
            a += f"-netdev tap,id=c,ifname={self.card},script=no,downscript=no -device usb-net,netdev=c,id=cable".split()
        self.lan = f"lan{self.kind[:4]}{self.n}"; card(self.lan)  # its own network card, in the house's network
        if getattr(self, "wired", True): a += f"-netdev tap,id=l,ifname={self.lan},script=no,downscript=no -device {getattr(self, 'nic', 'e1000' if self.kind == 'old' else 'e1000e')},netdev=l".split()
        if getattr(self, "air", False):          # behind the pretended router, see wifi-home-test.py
            self.lan = f"air{self.kind[:4]}{self.n}"; card(self.lan)
            a += f"-netdev tap,id=w,ifname={self.lan},script=no,downscript=no -device virtio-net-pci,netdev=w,csum=off,gso=off,guest_csum=off,guest_tso4=off,guest_tso6=off,guest_ecn=off,guest_ufo=off".split()
        a += f"-drive if=none,id=s,format=raw,file={getattr(self, 'sick', '')}{self.d}/sata -device ich9-ahci,id=ah -device ide-hd,drive=s,bus=ah.0,serial=TESTERS1,bootindex=2".split()
        a += f"-drive if=none,id=v,format=raw,file={self.d}/nvme -device nvme,drive=v,serial=TESTERN1 -serial file:{self.log} -serial null".split()
        if getattr(self, "monitor", False): a += ["-monitor", f"unix:{self.d}/monitor,server,nowait"]  # to look at its screen
        a += getattr(self, "extra", [])
        self.q = subprocess.Popen(a, stdout=open(f"{self.log}.qemu", "w"), stderr=subprocess.STDOUT); self.at = time.time()
    def pull(self, *what):                      # take something off its cable while it runs
        u = socket.socket(socket.AF_UNIX); u.connect(f"{self.d}/monitor")
        for x in what: u.sendall(f"device_del {x}\n".encode()); time.sleep(0.5)
        u.close()
    def off(self): self.q.kill(); self.q.wait()
    def report(self, most=100):
        while time.time() < self.at + most:
            m = re.findall(rb"REPORT (\{.*\})\r?\n", open(self.log, "rb").read() if os.path.exists(self.log) else b"")
            if m: return json.loads(m[-1])
            if self.q.poll() is not None: break
            time.sleep(0.5)
        read = lambda f, n: open(f, "rb").read()[-n:].decode(errors="replace").strip() if os.path.exists(f) else ""
        why = f"the virtual machine ended with {self.q.poll()}" if self.q.poll() is not None else f"it still runs after {time.time() - self.at:.0f} s"
        raise Exception(f"{self.kind}: no report from start {self.n}, {why}. QEMU: {read(self.log + '.qemu', 300)!r}. Its last words: {read(self.log, 300)!r}")
    def reach(self, *do, wait=90, key="home", types=""):
        p = subprocess.run(["/w/build/plug/reach", "-key", f"{self.d}/{key}", "-at", f"[{self.ip}%{self.card}]:4244", *do], capture_output=True, timeout=wait,
            input=(do[1] + "\n").encode() if do[0] == "install" else types.encode())   # there is no phone that asks
        return p.returncode, p.stdout.decode(errors="replace").strip(), p.stderr.decode(errors="replace").strip()
    def home(self, *do, key="home", wait=90, types=""):   # without the phone, by its name
        p = subprocess.run(["/w/build/plug/reach", "-key", f"{self.d}/{key}", *do], capture_output=True, timeout=wait, input=types.encode())
        return p.returncode, p.stdout.decode(errors="replace").strip(), p.stderr.decode(errors="replace").strip()
    def silent(self, *questions):               # nobody else gets an answer in the house's network
        u = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM); u.settimeout(2); i = socket.if_nametoindex(self.lan)
        for q in questions:
            u.sendto(q, ("ff02::1", 4242, 0, i))
        try: return f"answers a stranger: {u.recvfrom(200)}"
        except socket.timeout: return ""
    def strays(self):
        # Packets that the network card wrote into memory after a new system had
        # taken over, and before its driver had the card: (changes, packets)
        n = changes = 0
        for t in range(1, self.n + 1):
            off = armed = False
            for l in open(f"{self.d}/log{t}.trace", errors="replace"):
                if "pci_cfg_write" in l and "e1000e" in l and "@0x4 " in l:
                    if not int(l.split("<-")[1], 16) & 4: off = True      # it may not write any more
                    elif off: off, armed = False, True; changes += 1       # the new driver begins
                elif "set_rctl" in l or "sw_reset" in l: armed = False     # and now it has stopped the card
                elif armed and "written_to_guest" in l: n += 1
        return changes, n
    def chatter(self):                          # somebody always says something. With many more a card's room is full before a new system starts
        def talk():
            u = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM)
            while True:
                try: u.sendto(random.randbytes(random.randint(20, 1200)), ("ff02::1", 9999, 0, socket.if_nametoindex(self.lan)))
                except OSError: pass
                time.sleep(random.uniform(0.1, 0.4))
        threading.Thread(target=talk, daemon=True).start()
    def meet(self, key="home"):
        u = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM); u.settimeout(1); i = socket.if_nametoindex(self.card)
        for _ in range(30):
            u.sendto(b"BytesOS?", ("ff02::1", 4242, 0, i))
            try: self.ip = u.recvfrom(64)[1][0].split("%")[0]; break
            except socket.timeout: pass
        for _ in range(20):
            who = re.search(r"-phone (\S{43}) once", self.reach("hello", key=key)[2])
            if who: break
            time.sleep(0.5)
        r = self.reach("-phone", who[1], "hello", key=key); assert r[1] == "BytesOS", r
