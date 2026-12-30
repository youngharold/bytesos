# Runs in the builder, see bring-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
import zipfile

ID, STORE = "10ec:8029", f"{w}/drivers.zip"
RARE = ("8390.ko", "ne2k-pci.ko")
def cpio(files):                                # what the kernel unpacks after the system, over what is there
    b = b""
    for n, d in [*files, ("TRAILER!!!", b"")]:
        b += b"070701" + b"".join(b"%08X" % x for x in (1, 0o100644, 0, 0, 1, 0, len(d), 0, 0, 0, 0, len(n) + 1, 0)) + n.encode() + b"\0"
        b += bytes(-len(b) % 4) + d; b += bytes(-len(b) % 4)
    return b
# The drive has the driver of every card that QEMU can pretend. So this one loses one: its lists do not know it any
# more, and its files are broken. Then only what home brings can help
with zipfile.ZipFile("/w/out/drivers.zip") as a, zipfile.ZipFile(STORE, "w") as b:
    system = open(f"{w}/system", "rb").read()
    assert system == a.read("system") and open(f"{w}/kernel", "rb").read() == a.read("kernel"), "the store does not belong to the drive"
    base = "lib/modules/" + a.read("release").decode() + "/"
    lists = {n: a.read(n).decode().splitlines(True) for n in ("drive.dep", "drive.alias")}
    gone = [l.split(":")[0] for l in lists["drive.dep"] if any(r in l.split(":")[0] for r in RARE)]; assert len(gone) == 2, gone
    less = {"drive.dep": "".join(l for l in lists["drive.dep"] if l.split(":")[0] not in gone), "drive.alias": "".join(l for l in lists["drive.alias"] if l.split()[2] not in ("ne2k-pci", "ne2k_pci"))}
    assert len(less["drive.alias"]) < sum(map(len, lists["drive.alias"]))
    system += bytes(-len(system) % 4) + cpio([(base + "modules.dep", less["drive.dep"].encode()), (base + "modules.alias", less["drive.alias"].encode())] + [(base + f, b"broken") for f in gone])
    for n in a.namelist(): b.writestr(n, system if n == "system" else less.get(n) or a.read(n))
    for f in gone: b.write(f"/pc/usr/{base}{f}", f"modules/{f}")
    open(f"{w}/system", "wb").write(system)
for f in ("plug.img", "image"): run("mcopy", "-o", "-i", f"{w}/{f}@@1M", f"{w}/system", "::/plug/system")
def lacks(r): return [p["id"] for p in r.get("missing") or []]
def cards(r): return [n for n in r["network"] if "ne2k" in json.dumps(n)]

def test(kind):
    c = Computer(kind); c.extra = ["-netdev", "user,id=rare,restrict=on", "-device", "ne2k_pci,netdev=rare,mac=52:54:00:12:34:77"]
    c.on(True); r = c.report(); c.meet(); assert ID in lacks(r), (r.get("missing"), r["network"])
    said = c.reach("drivers", STORE, wait=300); assert said[0] == 0 and f"network card ({ID}): it works now." in said[1] and "ne2k_pci" in said[1], said
    first = said[1]; now = json.loads(c.reach("report")[1]); assert ID not in lacks(now) and len(now["network"]) == len(r["network"]) + 1, now["network"]
    c.off(); c.on(True); r = c.report(); c.meet(); assert ID in lacks(r), "the driver is still there after a new start"
    disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); x = c.reach("install", disk["name"], f"{w}/image"); assert x[0] == 0, x; c.off()
    c.on(False); r = c.report(); assert r.get("own_disk") == disk["name"] and ID in lacks(r), r; me = r["model"][:8]
    for _ in range(20):
        if c.home("-on", me, "hello")[1] == "BytesOS": break
        time.sleep(1)
    said = c.home("-on", me, "drivers", STORE, wait=300); assert said[0] == 0 and "it works now." in said[1], said    # first without a promise
    said = c.home("-on", me, "drivers", STORE, "keep", wait=300); assert said[0] == 0 and "It stays." in said[1], said     # and that can stay
    time.sleep(5); c.off(); c.on(False)           # the power is gone, and it comes back with the driver
    for _ in range(100):
        x = c.home("-on", me, "report")
        if x[0] == 0 and x[1].startswith("{"): break
        time.sleep(1)
    now = json.loads(x[1]); assert ID not in lacks(now) and now.get("place") == "1", now
    said = c.home("-on", me, "drivers", STORE); assert said[0] == 0 and "Nothing is lacking" in said[1], said
    c.off(); assert sums(f"{c.d}/nvme") == c.other, "THE OTHER DISK HAS CHANGED"
    return f"right {kind}: a network card without a driver gets it from home, in its memory and then for good"
bad = 0
with concurrent.futures.ThreadPoolExecutor() as x:
    for k, f in [(k, x.submit(test, k)) for k in sys.argv[1:]]:
        try: say(f.result())
        except Exception as e: bad = 1; say(f"WRONG {k}: {type(e).__name__} {str(e)[:900]}")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
