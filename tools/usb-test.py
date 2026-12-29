# Runs in the builder, see setup-test.sh. Somebody saves the files of an old computer onto
# a USB drive, at its own keyboard. /shots/usb.img is the drive. What is on it then must
# be what the driver of the kernel has seen on the disk.
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:1500]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind); e = Seen(c, kind); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
c.wired = False; image = "/w/build/windows/disk.img"
dying, n = kind == "dying", os.path.getsize(image)
with open(f"{c.d}/sata", "wb") as f, open(image, "rb") as i:
    f.truncate(3 << 30); f.seek(1 << 20 if dying else 0); shutil.copyfileobj(i, f)
    if dying:                                                     # and a second part whose beginning is gone
        f.seek(1 << 30); f.write(b"\xeb\x52\x90NTFS    " + bytes(500))
        f.seek(446); f.write(b"".join(struct.pack("<B3xB3xII", 0, 7, a // 512, m // 512) for a, m in ((1 << 20, n), (1 << 30, 3 << 29))) + bytes(32) + b"\x55\xaa")
def record(b, name):                                              # where the disk describes this file, and where its content begins
    cluster = b[0x0d] * 512; name = name.encode("utf-16le"); at = -1
    while (at := b.find(b"FILE", at + 1)) >= 0:
        if at % 1024 == 0 and name in b[at:at + 1024] and b[at + 0x16] & 1:
            o = at + int.from_bytes(b[at + 0x14:at + 0x16], "little")
            while b[o:o + 4] != b"\xff\xff\xff\xff":
                if b[o] == 0x80 and b[o + 8]:
                    r = o + int.from_bytes(b[o + 32:o + 34], "little"); k, m = b[r] & 15, b[r] >> 4
                    return at, int.from_bytes(b[r + 1 + k:r + 1 + k + m], "little", signed=True) * cluster
                o += int.from_bytes(b[o + 4:o + 8], "little")
            return at, None
    raise Exception("it is not on this disk")
if dying:
    b = open(image, "rb").read(); places = [1 << 30, 1 << 20] + [x + (1 << 20) for x in (record(b, "$Money.xls")[0], record(b, "longer")[1], record(b, "packed-noise")[1] + 70000 // 4096 * 4096)]
    open(f"{c.d}/sick", "w").write("".join(f'[inject-error]\nevent = "none"\niotype = "read"\nerrno = "5"\nsector = "{x // 512}"\nonce = "off"\n' for x in places)); c.sick = f"blkdebug:{c.d}/sick:"
was = sums(f"{c.d}/sata"); full = "/tmp/full.img"
run("truncate", "-s", "70M", full); run("mkfs.vfat", "-F", "32", "-s", "1", full); open("/tmp/60", "wb").truncate(60 << 20); run("mcopy", "-i", full, "/tmp/60", "::/"); u = "/shots/usb.img"; empty = open(full, "rb").read()
if not os.path.exists(u): run("truncate", "-s", "300M", u); run("mkfs.vfat", "-F", "32", u)
fat = open(u, "rb").read(90)[82:87] == b"FAT32"
def monitor(line): e.tell(line, pause=0.3)
def put(file, name, more=""): monitor(f"drive_add 0 if=none,id=d{name},format=raw,file={file}{more}"); monitor(f"device_add usb-storage,drive=d{name},id={name},removable=on")
def page(name, most=60): e.until(plain, name, most); time.sleep(2); return e.shot(name)
def back(name): p = e.until(nice, name, 60); want(nice(p), "the start screen is back"); time.sleep(3)
def still(name, most=120):                              # the page stays the same for ten seconds: it waits for somebody
    end, was, since = time.time() + most, None, time.time()
    while time.time() < end:
        q = e.shot(name); p = q[2]
        if p != was or not plain(q): was, since = p, time.time()
        if time.time() - since > 10: return True
        time.sleep(1)
    return False

c.on("bare"); c.report(); e.until(nice, "usb-start"); time.sleep(6)
e.keys("f"); want(still("usb-none"), "without a drive it asks for one")
put(full, "small"); time.sleep(4); e.keys("\n"); time.sleep(4); want(still("usb-small"), "it sees a drive"); e.keys("\x1b"); back("usb-back")
want(open(full, "rb").read() == empty, "nothing was written before somebody said yes")
def words(most=60, was=len(open(c.log, "rb").read())):            # what the log says about the next copy
    end = time.time() + most
    while time.time() < end:
        m = re.search(rb"onto a USB drive has ended: ([^\r\n]*)", open(c.log, "rb").read()[was:])
        if m: return m[1].decode(errors="replace")
        time.sleep(1)
    return "nothing for too long"
def end(what, name, ok):
    now = len(open(c.log, "rb").read()); e.keys("f"); time.sleep(4); still(name); e.keys("yes\n"); what(); s = words(120, now); want(ok in s, f"{name}: {ok}", s); time.sleep(3); e.shot(name + "-end"); e.keys("\x1b"); back("usb-back")
def sign(img, more=()): run("sync"); return "This copy is not complete.txt" in subprocess.run(["mdir", "-/", "-b", "-i", img, "::"], capture_output=True, text=True, env={**os.environ, "LC_ALL": "C.UTF-8"}).stdout
if not dying:
    end(lambda: 0, "usb-full", "the drive is full"); monitor("device_del small"); time.sleep(2); want(sign(full), "half a copy says that it is one")
    run("truncate", "-s", "300M", "/tmp/slow.img"); run("mkfs.vfat", "-F", "32", "/tmp/slow.img"); put("/tmp/slow.img", "slow", ",bps_wr=1000000"); time.sleep(4)
    end(lambda: (time.sleep(5), e.shot("usb-slow-writes"), monitor("device_del slow")), "usb-pulled", "taken it out"); time.sleep(2); want(sign("/tmp/slow.img"), "and so does that one")
else: monitor("device_del small"); time.sleep(2)
put(u, "large"); time.sleep(4)
e.keys("f"); time.sleep(4); want(still("usb-ask"), "it sees the other drive"); e.keys("no\n"); back("usb-back")
e.keys("f"); time.sleep(1); e.keys("\n\nx\n"); time.sleep(4); want(still("usb-ask"), "somebody impatient does not end it"); e.keys("yes\n"); time.sleep(.2); e.keys("o"); time.sleep(3); e.shot("usb-writes"); want(still("usb-done", 400), "it comes to an end"); e.keys("\n"); back("usb-end")
l = open(c.log, "rb").read().decode(errors="replace"); want(not re.search(r"BUG:|Oops|WARNING:|segfault", l), "the kernel has no complaint", l[-900:])
monitor("device_del large"); time.sleep(2); c.off(); want(sums(f"{c.d}/sata") == was and sums(f"{c.d}/nvme") == c.other, "its disks are as they were")
if dying: want(open(full, "rb").read() == empty, "nothing was written to the drive that nobody has chosen")
if fat:
    os.environ["LC_ALL"] = "C.UTF-8"; f = subprocess.run(["fsck.vfat", "-n", u], capture_output=True, text=True); want(f.returncode == 0, "the drive is in order", f.stdout); os.makedirs("/tmp/u"); run("mcopy", "-s", "-n", "-i", u, "::*", "/tmp/u")
    top = os.listdir("/tmp/u"); say(top); want(len(top) == 1, "one new folder", top); top = f"/tmp/u/{top[0]}"; about = open(f"{top}/About this copy.txt").read(); say(about)
    short = lambda n: "/".join(x[:90] for x in n.replace("/Many (2)/", "/Many/").split("/"))   # a very long name is cut where it is kept
    here2 = len(os.listdir(f"{top}/Users/Zoë/Many (2)")); want(here2 > 50, f"a full folder has a second one with {here2} files")
    here = {short(os.path.relpath(os.path.join(d, n), top)): hashlib.sha256(open(os.path.join(d, n), "rb").read()).hexdigest() for d, _, all in os.walk(top) for n in all}
    said = [l.strip().split(" ", 3) for l in open("/w/build/windows/said", encoding="utf-8", errors="replace") if l.startswith("F ") and '"/Windows/' not in l and "leave" not in l]
    there = {short(json.loads(t[3])[1:]).replace("About this copy.TXT", "_About this copy.TXT"): t[1] for t in said}; good = [t for t in there if here.get(t) == there[t]]
    if not dying: want(len(there) > 9 and len(good) == len(there) == len(here) - 1, f"on it are the {len(there)} files that the kernel has seen on the disk", set(there) ^ set(here))
    else:
        lost = [t for t in there if t not in good]; say("lost:", lost)
        want({"$Money.xls", "longer", "packed-noise"} <= set(lost) and len(good) > 6, f"{len(good)} of {len(there)} files are whole", lost); want(all(f"\n{t}: " in about for t in lost), "each of the others is named", about)
        say("the first sector of its Windows is dead too, and its spare one serves")
        want("longer: it is damaged" in about and "Part sda2 of a disk, 1.6 GB: it cannot be read" in about, "and the part that cannot be read too", about)
    want("no Windows has made it" in about, "it says what else is in this computer", about)
else: say("this drive has to be read elsewhere")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
