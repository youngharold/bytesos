# Runs in the builder, see setup-test.sh. The Windows on the disk of this computer has lost its
# first sector. Somebody at its keyboard lets BytesOS repair it. "dying" has a disk that
# never gets this sector back.
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:1500]}")); bad |= not ok
kind = sys.argv[1]; dying = kind == "dying"; c = Computer("old" if dying else kind); e = Seen(c, kind); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
at = 100 << 20; n = os.path.getsize("/w/build/windows/ill.img")
with open(f"{c.d}/sata", "wb") as f, open("/w/build/windows/ill.img", "rb") as i:
    f.truncate(3 << 30); f.seek(at); shutil.copyfileobj(i, f)
    f.seek(446); f.write(b"".join(struct.pack("<B3xB3xII", 0, 7 if s > 2048 else 0x27, s, m) for s, m in ((2048, 65536), (at // 512, n // 512))) + bytes(32) + b"\x55\xaa")
well = sums(f"{c.d}/sata")
if dying:
    open(f"{c.d}/sick", "w").write(f'[inject-error]\nevent = "none"\niotype = "read"\nerrno = "5"\nsector = "{at // 512}"\nonce = "off"\n'); c.sick = f"blkdebug:{c.d}/sick:"
else:
    with open(f"{c.d}/sata", "r+b") as f: f.seek(at); f.write(bytes(512))
ill = sums(f"{c.d}/sata"); want(dying or ill != well, "its first sector is gone")

def page(name, most=60): e.until(plain, name, most); time.sleep(1.5); return e.shot(name)
c.on("bare"); r = c.report(); want(r.get("windows"), "it still sees that there is a Windows", r.get("disks")); e.until(nice, "start"); time.sleep(8)
def ask(word, name):
    """goes through all pages, says this word to each, and stops where the next page is the start screen"""
    e.keys("c"); page(f"{name}-0"); time.sleep(12); seen = []
    for i in range(1, 12):
        p = e.shot(f"{name}-{i}")
        if nice(p): break
        seen.append(p[2]); e.keys(word + "\n"); time.sleep(4)
    e.until(nice, "back"); time.sleep(3); return len(seen)
a = ask("", "no"); want(a > 2 and sums(f"{c.d}/sata") == ill, f"Enter alone changes nothing on the disk, after {a} pages", a)
b = ask("yes", "yes"); want(a == b and sums(f"{c.d}/sata") == ill, "and yes is not the word", (a, b))
d = ask("repair", "repair"); now = sums(f"{c.d}/sata")
want(now == well, "with the word every byte of the disk is as it was when Windows was well", (d, now, well))
want(d == a + 1, "and it says so", (a, d))
time.sleep(4); r = c.report(900); want(r["disks_locked"] and r.get("changed_disk") == "sda", "all disks are locked again, and the start screen says which one was changed", r)
if not dying: x = ask("repair", "after"); want(x < a and sums(f"{c.d}/sata") == well and open(c.log, "rb").read().count(b"is written: ") == 1, "it does not offer it again", (a, x))
l = open(c.log, "rb").read().decode(errors="replace"); want("the first sector of" in l, "what lay there before is in its log", l[-600:]); want(not re.search(r"BUG:|Oops|WARNING:|segfault", l), "the kernel has no complaint", l[-900:])
e.keys("o"); want(e.ended(), "O switches it off"); c.off(); want(sums(f"{c.d}/sata") == well and sums(f"{c.d}/nvme") == c.other, "its disks are as they should be")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
