# Runs in the builder, see stubborn-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
import struct

FIRST, SECOND = r"\EFI\BOOT\BOOTX64.EFI", r"\EFI\Microsoft\Boot\bootmgfw.efi"
wide = lambda s: s.encode("utf-16-le") + b"\0\0"

def records(b):
    """What a virtual computer keeps: each with 60 bytes in front, and where the next one would go"""
    at = struct.unpack_from("<H", b, 48)[0]; at = at + 28 + 3 & ~3; all = []
    while b[at:at + 2] == b"\xaa\x55":
        names, size = struct.unpack_from("<II", b, at + 36); end = at + 60 + names + size
        all.append((at, end, names)); at = end + 3 & ~3
    assert b[at:at + 2000] == b"\xff" * 2000, "no room"
    return all, at

def asked(store):
    """Somebody has asked shim to trust another key, and never finished that"""
    b = bytearray(open(store, "rb").read())
    for name in ("MokNew", "MokAuth"):
        n, data = wide(name), b"?" * 64; at = records(b)[1]
        r = b"\xaa\x55\x3f\0" + struct.pack("<I", 7) + bytes(28) + struct.pack("<II", len(n), len(data)) + bytes.fromhex("50ab5d6046e00043abb63dd810dd8b23") + n + data
        b[at:at + len(r)] = r
    open(store, "wb").write(b)

def lead(store):
    """The line of BytesOS in the start list of a virtual computer leads to the name of Windows from now on"""
    b = bytearray(open(store, "rb").read())
    all, at = records(b)
    ours = [r for r in all if b[r[0] + 2] == 0x3f and wide(FIRST) in b[r[0]:r[1]] and b[r[0] + 60:r[0] + 68] == "Boot".encode("utf-16-le")]; assert ours, "no line of BytesOS"
    start, end, names = ours[-1]; head, line = b[start:start + 60 + names], bytes(b[start + 60 + names:end])
    old = b"\4\4" + struct.pack("<H", 4 + len(wide(FIRST))) + wide(FIRST); new = b"\4\4" + struct.pack("<H", 4 + len(wide(SECOND))) + wide(SECOND)
    assert line.count(old) == 1; ways = struct.unpack_from("<H", line, 4)[0]
    line = line[:4] + struct.pack("<H", ways + len(new) - len(old)) + line[6:].replace(old, new)
    struct.pack_into("<I", head, 40, len(line)); b[start + 2] = 0x3c    # that one does not count any more
    b[at:at + len(head) + len(line)] = head + line; open(store, "wb").write(b)

def test(kind):
    c = Computer(kind); store = f"{c.d}/OVMF_VARS_4M{'.ms' if kind == 'secure' else ''}.fd"; image = f"{c.d}/sata@@1M"
    c.on(True); r = c.report(); c.meet(); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD")
    r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0, r; c.off()
    c.on(False); r = c.report(); assert r.get("own_disk") == disk["name"], r; time.sleep(3); c.off()    # now it has its line
    lead(store); shutil.copy(store, f"{store}.led"); run("mdel", "-i", image, "::/EFI/BOOT/BOOTX64.EFI"); run("mren", "-i", image, "::/EFI/Microsoft", "::/EFI/Other")
    c.on(False)
    try: c.report(45)
    except Exception: pass
    else: raise Exception("IT STARTS WITHOUT THAT NAME AS WELL, so this proves nothing")
    c.off(); run("mren", "-i", image, "::/EFI/Other", "::/EFI/Microsoft"); shutil.copy(f"{store}.led", store)    # OVMF drops a line that leads nowhere
    for i in range(3):
        if i == 2: asked(store)
        c.on(False); r = c.report(160); assert r.get("own_disk") == disk["name"] and r["disks_locked"], r; goes(r)
        assert r["start"] == {"new": "UEFI", "secure": "UEFI, Secure Boot"}[kind], r["start"]; c.off()
    return "right " + kind + ": it starts by the name of Windows, twice, also with an unfinished wish for another key, and not without that name"
bad = 0
with concurrent.futures.ThreadPoolExecutor() as x:
    for k, f in [(k, x.submit(test, k)) for k in sys.argv[1:]]:
        try: say(f.result())
        except Exception as e: bad = 1; say(f"WRONG {k}: {type(e).__name__} {str(e)[:600]}")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
