# Runs in the builder, see setup-test.sh. There is a Windows on the disk of this computer with
# all that it needs to start, but the computer has forgotten it: its start list is empty.
# Somebody at its keyboard lets BytesOS put it back. Then the computer starts without the
# stick, and what it starts is the file of Windows (here the start menu of our own drive).
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
import uuid, zlib
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:1500]}")); bad |= not ok
c = Computer("new"); e = Seen(c, "new"); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
n = os.path.getsize("/w/build/windows/ill.img"); esp, win = 34, 34 + 260
with open(f"{c.d}/sata", "wb") as f, open("/w/build/windows/ill.img", "rb") as i:
    f.truncate(3 << 30); f.seek(win << 20); shutil.copyfileobj(i, f)
def table(all, sectors, me, other, parts):   # one of the two tables of such a disk
    h = lambda crc: struct.pack("<8sIIIIQQQQ16sQIII", b"EFI PART", 0x10000, 92, crc, 0, me, other, 34, sectors - 34, uuid.UUID(int=7).bytes_le, parts, 128, 128, zlib.crc32(all))
    return h(zlib.crc32(h(0)))
kinds = ("E3C9E316-0B5C-4DB8-817D-F92DF00215AE", 1, 16), ("C12A7328-F81F-11D2-BA4B-00A0C93EC93B", esp, 260), ("EBD0A0A2-B9E5-4433-87C0-68B6B72699C7", win, n >> 20)
all = b"".join(struct.pack("<16s16sQQQ72s", uuid.UUID(k).bytes_le, uuid.UUID(int=100 + i).bytes_le, at * 2048, (at + long) * 2048 - 1, 0, b"") for i, (k, at, long) in enumerate(kinds)).ljust(128 * 128, b"\0")
last = (3 << 30) // 512 - 1; want(n % (1 << 20) == 0, "the Windows ends with a whole MB", n)
with open(f"{c.d}/sata", "r+b") as f:
    f.seek(446); f.write(struct.pack("<B3xB3xII", 0, 0xee, 1, last) + bytes(48) + b"\x55\xaa")
    f.write(table(all, last + 1, 1, last, 2)); f.seek(1024); f.write(all); f.seek((last - 32) * 512); f.write(all); f.write(table(all, last + 1, last, 1, last - 32))
run("mkfs.fat", "-F", "32", "-s", "1", "--offset", str(esp * 2048), f"{c.d}/sata", str(260 << 10)); there = f"{c.d}/sata@@{esp}M"
run("mcopy", "-i", f"{w}/plug.img@@1M", "::/EFI/BOOT/grubx64.efi", f"{c.d}/grub")
run("mmd", "-i", there, "::/EFI", "::/EFI/Microsoft", "::/EFI/Microsoft/Boot"); run("mcopy", "-i", there, f"{c.d}/grub", "::/EFI/Microsoft/Boot/bootmgfw.efi"); run("mcopy", "-i", there, "/w/tools/seen.py", "::/EFI/Microsoft/Boot/BCD")
fixed = os.environ.get("FIXED")
if fixed: run("mmd", "-i", there, "::/EFI/Boot"); run("mcopy", "-i", there, f"{c.d}/grub", "::/EFI/Boot/bootx64.efi")
was = sums(f"{c.d}/sata")
def words(): return re.sub(r"\x1b\[[0-9;=]*[A-Za-z]", "", open(c.log, "rb").read().decode(errors="replace")) if os.path.exists(c.log) else ""
c.on(False); time.sleep(25); want('"Windows Boot Manager"' not in words(), "alone, this computer does not find its Windows", words()[-800:]); c.off()

def page(name, most=60): e.until(plain, name, most); time.sleep(1.5); return e.shot(name)
c.on("bare"); r = c.report(); want(r.get("windows"), "BytesOS sees that there is a Windows", r.get("disks")); e.until(nice, "start"); time.sleep(8)
def ask(word, name):
    e.keys("c"); page(f"{name}-0"); time.sleep(12); seen = []
    for i in range(1, 12):
        p = e.shot(f"{name}-{i}")
        if nice(p): break
        seen.append(p[2]); e.keys(word + "\n"); time.sleep(4)
    e.until(nice, "back"); time.sleep(3); return len(seen)
if fixed: # then nobody may change what this computer starts
    ask("repair", "fixed"); want("finds something to start on" in words() and "in the start list: changed" not in words(), "it leaves the start list alone", words()[-900:])
    e.keys("o"); want(e.ended(), "O switches it off"); c.off(); want(sums(f"{c.d}/sata") == was, "nothing was written on a disk"); say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
a = ask("", "no"); b = ask("repair", "repair"); want(b == a + 1, "with the word it does it, and says so", (a, b))
x = ask("repair", "after"); want(x == a - 1, "it does not offer it again", (a, x))
l = open(c.log, "rb").read().decode(errors="replace"); want(not re.search(r"BUG:|Oops|WARNING:|segfault", l), "the kernel has no complaint", l[-900:])
e.keys("o"); want(e.ended(), "O switches it off"); c.off(); want(sums(f"{c.d}/sata") == was and sums(f"{c.d}/nvme") == c.other, "nothing was written on a disk")
c.on(False); end = time.time() + 60
while time.time() < end and not re.search(r'starting Boot[0-9A-F]{4} "Windows Boot Manager"', words()): time.sleep(1)
want(re.search(r'starting Boot[0-9A-F]{4} "Windows Boot Manager"', words()), "alone, the computer starts the file of Windows now", words()[-800:]); time.sleep(5); e.shot("windows"); c.off()
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
