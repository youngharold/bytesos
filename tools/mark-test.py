# Runs in the builder, see setup-test.sh. The Windows on the disk of this computer has written
# down that its file system had errors. Somebody at its keyboard lets BytesOS set the mark
# that tells Windows to check its disk. Exactly this bit may change, and the one in its copy.
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:1500]}")); bad |= not ok
c = Computer(sys.argv[1]); e = Seen(c, sys.argv[1]); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
at = 100 << 20; w = bytearray(open("/w/build/windows/awake.img", "rb").read()); marks = []
for i in range(0, len(w), 1024): # the empty disk of our tests says that it is older than it is
    if w[i:i+4] == b"FILE" and w[i+0x2c:i+0x30] == bytes((3, 0, 0, 0)):
        o = i + 0x38
        while w[o] != 0x70: o += struct.unpack_from("<I", w, o + 4)[0]
        w[o+32:o+34] = bytes((3, 1)); marks.append(at + o + 34)
with open(f"{c.d}/sata", "wb") as f:
    f.truncate(3 << 30); f.seek(at); f.write(w); f.seek(446)
    f.write(b"".join(struct.pack("<B3xB3xII", 0, 7 if s > 2048 else 0x27, s, m) for s, m in ((2048, 65536), (at // 512, len(w) // 512))) + bytes(32) + b"\x55\xaa")
# Its other disk begins with something that nobody knows, as an encrypted one does. While it is
# there, a Windows could sleep on it, and nothing is offered. So this computer has an empty one.
with open(f"{c.d}/nvme", "r+b") as f: f.write(bytes(1 << 20))
c.other = sums(f"{c.d}/nvme")
well = sums(f"{c.d}/sata"); want(len(marks) == 2, "the mark has its two places", marks)
with open(f"{c.d}/sata", "r+b") as f:
    for m in marks: f.seek(m); f.write(b"\x01")
marked = sums(f"{c.d}/sata")
with open(f"{c.d}/sata", "r+b") as f:
    for m in marks: f.seek(m); f.write(b"\x00")
want(sums(f"{c.d}/sata") == well != marked, "it is not there yet")

def page(name, most=60): e.until(plain, name, most); time.sleep(1.5); return e.shot(name)
c.on("bare"); r = c.report(); want(r.get("windows"), "it sees that there is a Windows", r.get("disks")); e.until(nice, "start"); time.sleep(8)
def ask(word, name):
    """goes through all pages, says this word to each, and stops where the next page is the start screen"""
    e.keys("c"); page(f"{name}-0"); time.sleep(12); n = 0
    for i in range(1, 12):
        if nice(e.shot(f"{name}-{i}")): break
        n += 1; e.keys(word + "\n"); time.sleep(4)
    e.until(nice, "back"); time.sleep(3); return n
a = ask("", "no"); want(a > 2 and sums(f"{c.d}/sata") == well, f"Enter alone changes nothing on the disk, after {a} pages", a)
b = ask("yes", "yes"); want(a == b and sums(f"{c.d}/sata") == well, "and yes is not the word", (a, b))
d = ask("repair", "repair"); want(sums(f"{c.d}/sata") == marked, "with the word these two bits are set, and nothing else is changed"); want(d == a + 1, "and it says so", (a, d))
time.sleep(4); r = c.report(900); want(r["disks_locked"] and r.get("changed_disk") == "sda", "all disks are locked again, and the start screen says which one was changed", r)
x = ask("repair", "after"); want(x == a - 1 and sums(f"{c.d}/sata") == marked and open(c.log, "rb").read().count(b"is set: ") == 1, "it does not offer it again", (a, x))
l = open(c.log, "rb").read().decode(errors="replace"); want("0 becomes 1" in l, "what stood there before is in its log", l[-600:]); want(not re.search(r"BUG:|Oops|WARNING:|segfault", l), "the kernel has no complaint", l[-900:])
e.keys("o"); want(e.ended(), "O switches it off"); c.off(); want(sums(f"{c.d}/sata") == marked and sums(f"{c.d}/nvme") == c.other, "its disks are as they should be")

# A second Windows sleeps on the same disk. It would not know about any change
with open(f"{c.d}/sata", "r+b") as f:
    for m in marks: f.seek(m); f.write(b"\x00")
    two = at + len(w); f.seek(two); f.write(open("/w/build/windows/ill.img", "rb").read()); f.seek(446 + 32 + 4); f.write(struct.pack("<B3xII", 7, two // 512, len(w) // 512))
both = sums(f"{c.d}/sata"); c.on("bare"); c.report(300); e.until(nice, "two"); time.sleep(8); y = ask("repair", "two")
want(y > a and sums(f"{c.d}/sata") == both, "while another Windows sleeps, it changes nothing", (a, y)); l = open(c.log, "rb").read().decode(errors="replace"); want("no mark for sda2: A Windows on this computer sleeps" in l, "and it knows why", l[-900:]); c.off()
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
