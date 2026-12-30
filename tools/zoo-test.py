# Runs in the builder, see zoo-test.sh. Very different old computers start from the same drive
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok

# What it is: processor, memory in MB, everything else, and then what has to be found: the
# drivers of its network cards, and how many disks
uhci = "-machine pc,usb=on -device usb-storage,drive=plug,bootindex=1,removable=on"
ide = "-drive if=ide,index=0,format=raw,file={d}/a -drive if=ide,index=2,format=raw,file={d}/b"
fast = "-machine pc -device ich9-usb-ehci1,id=u,addr=1d.7,multifunction=on -device ich9-usb-uhci1,masterbus=u.0,firstport=0,addr=1d.0,multifunction=on -device usb-storage,drive=plug,bus=u.0,bootindex=1,removable=on"
zoo = {
    "pentium4": ("kvm64", 1024, f"{uhci} {ide} -vga cirrus -device rtl8139,netdev=n", "8139cp 8139too", 2),
    "athlon64": ("Opteron_G1", 768, f"-machine pc -device pci-ohci,id=u -device usb-storage,drive=plug,bus=u.0,bootindex=1,removable=on {ide} -vga std -device tulip,netdev=n", "tulip", 2),
    "laptop2005": ("Opteron_G1", 512, f"{uhci} {ide} -vga std -device i82551,netdev=n", "e100", 2),
    "core2": ("core2duo", 2048, f"{fast} {ide} -device ati-vga -vga none -device pcnet,netdev=n", "pcnet32", 2),
    "phenom": ("phenom", 3072, f"{fast} {ide} -vga vmware -device e1000-82545em,netdev=n", "e1000", 2),
    "server": ("core2duo", 1024, f"{fast} -device megasas,id=s -drive if=none,id=x,format=raw,file={{d}}/a -device scsi-hd,drive=x,bus=s.0 -device megasas-gen2,id=m -drive if=none,id=y,format=raw,file={{d}}/b -device scsi-hd,drive=y,bus=m.0 -vga cirrus -device igb,netdev=n", "igb", 2),
    "vmware": ("core2duo", 1024, f"{fast} -device pvscsi,id=s -drive if=none,id=x,format=raw,file={{d}}/a -device scsi-hd,drive=x,bus=s.0 -drive if=ide,index=0,format=raw,file={{d}}/b -vga vmware -device vmxnet3,netdev=n", "vmxnet3", 2),
    "workstation": ("Opteron_G1", 1024, f"{uhci} -device lsi53c895a,id=s -drive if=none,id=x,format=raw,file={{d}}/a -device scsi-hd,drive=x,bus=s.0 -device dc390,id=m -drive if=none,id=y,format=raw,file={{d}}/b -device scsi-hd,drive=y,bus=m.0 -vga cirrus -device ne2k_pci,netdev=n", "ne2k-pci", 2),
    "usbcard": ("core2duo", 1024, f"-machine pc,usb=on -device usb-storage,drive=plug,bootindex=1,removable=on -device sdhci-pci,id=c -drive if=none,id=x,format=raw,file={{d}}/a -device sd-card,drive=x -drive if=ide,index=0,format=raw,file={{d}}/b -vga std -device usb-net,netdev=n", "cdc_ether rndis_host cdc_subset", 2),
    "netbook": ("n270", 1024, f"{uhci} {ide} -vga std -device rtl8139,netdev=n", None, 0),
}
def screen(m, d, name):
    u = socket.socket(socket.AF_UNIX); u.connect(f"{d}/m"); f = f"/shots/{name}.ppm"; u.sendall(f"screendump {f}\n".encode()); time.sleep(1.5); u.close()
    b = open(f, "rb").read(); p = re.match(rb"P6\s+(\d+) (\d+)\s+255\s", b); b = b[p.end():]
    return int(p[1]), int(p[2]), len({b[i:i + 3] for i in range(0, len(b), 3)}), b
def one(name):
    cpu, memory, rest, cards, disks = zoo[name]; d = f"{w}/{name}"; os.mkdir(d); log = f"{d}/log"
    for f in "ab":
        with open(f"{d}/{f}", "wb") as o: o.truncate(8 << 30); o.write(b"\xeb\x3c\x90OLD" + bytes(504) + b"\x55\xaa")
    shutil.copy(f"{w}/plug.img", f"{d}/plug.img"); os.truncate(f"{d}/plug.img", 1 << 30); before = sums(f"{d}/a"), sums(f"{d}/b")
    a = f"qemu-system-x86_64 -accel tcg,thread=multi -smp 2 -display none -cpu {cpu} -m {memory} -nic none -netdev user,id=n,restrict=on -drive if=none,id=plug,format=raw,file={d}/plug.img " + rest.format(d=d) + f" -serial file:{log} -monitor unix:{d}/m,server,nowait"
    t = time.time(); q = subprocess.Popen(a.split(), stdout=open(f"{d}/q", "w"), stderr=subprocess.STDOUT); r = None
    while time.time() < t + (240 if cards else 60) and q.poll() is None:
        m = re.findall(rb"REPORT (\{.*\})\r?\n", open(log, "rb").read()) if os.path.exists(log) else []
        if m: r = json.loads(m[-1])
        if r and (len(r["disks"]) >= disks and any(c.get("name") for c in r["network"]) or time.time() > seen + 25): break
        if r and "seen" not in dir(): seen = time.time()
        if not r: seen = time.time()
        time.sleep(0.5)
    took = time.time() - t; said = open(log, errors="replace").read() if os.path.exists(log) else ""
    if q.poll() is not None: return name, None, took, None, open(f"{d}/q").read()[-500:]
    time.sleep(12 if cards else 0); pic = screen(None, d, name); q.kill(); q.wait()
    return name, r, took, pic, said, before == (sums(f"{d}/a"), sums(f"{d}/b"))
names = sys.argv[1].split(",") if len(sys.argv) > 1 and sys.argv[1] else list(zoo)
with concurrent.futures.ThreadPoolExecutor(int(os.environ.get("AT_ONCE", 3))) as pool:
    for x in concurrent.futures.as_completed([pool.submit(one, n) for n in names]):
        name, r, took, pic, said, *same = x.result(); cards, disks = zoo[name][3:]
        if pic is None: want(False, f"{name}: the virtual machine ended", said); continue
        say(f"     {name}: {took:.0f} s, screen {pic[0]} x {pic[1]} with {pic[2]} colours")
        if not cards:                            # its processor cannot run this system. It has to say that
            want(b"\0" * len(pic[3]) != pic[3], f"{name}: something stands on its screen"); continue
        if not r: want(False, f"{name}: it reports", said[-700:]); continue
        found = [(c.get("driver"), c["name"]) for c in r["network"]]
        want(any(c in cards.split() and n for c, n in found), f"{name}: its network card works ({cards})", (r["network"], [l for l in said.splitlines() if "firmware" in l.lower() or "eth" in l][-6:]))
        want(len(r["disks"]) == disks and r["disks_locked"], f"{name}: it finds {disks} disks and has locked them", r["disks"])
        if len(r["disks"]) != disks: say("\n".join([l[:200] for l in said.splitlines() if re.search("mpt|mega|sas|scsi|ata[0-9]", l, re.I)][-25:]))
        want(same[0], f"{name}: nothing on them has changed")
        want(pic[2] > (100 if r["memory_mb"] >= 700 else 2), f"{name}: " + ("the start screen is there" if r["memory_mb"] >= 700 else "the page of text is there"), pic[:3])
        for l in [l for l in said.splitlines() if "LOG" in l and "command line" not in l and re.search("BUG:|Oops|panic|call trace", l, re.I)][:3]: want(False, f"{name}: the kernel complains", l)
say("NOT PASSED" if bad else "PASS"); sys.exit(bad)
