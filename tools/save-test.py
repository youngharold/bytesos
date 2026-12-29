# Runs in the builder, see setup-test.sh. Home asks an old computer for a copy of the
# files on its disk. Somebody at that computer says no, stops it in the middle, and then
# says yes. What arrives must be what the driver of the kernel has seen there.
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
import signal
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:1500]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind); e = Seen(c, kind); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
c.wired = False; image = "/w/build/windows/disk.img"; n = os.path.getsize(image); at = 100 << 20 if kind == "old" else 0
with open(f"{c.d}/sata", "wb") as f, open(image, "rb") as i:
    f.truncate(3 << 30); f.seek(at); shutil.copyfileobj(i, f)
    if at:                                                        # and one that BitLocker has encrypted
        f.seek(1 << 30); f.write(b"\xeb\x58\x90-FVE-FS-" + bytes(500))
        f.seek(446); f.write(b"".join(struct.pack("<B3xB3xII", 0, 7, s, m) for s, m in ((2048, 65536), (at // 512, n // 512), ((1 << 30) // 512, 65536))) + bytes(16) + b"\x55\xaa")
was = sums(f"{c.d}/sata")

there = {}
for l in open("/w/build/windows/said", encoding="utf-8", errors="replace"):
    p = l.strip().split(" ", 3)
    if p[0] == "F" and not json.loads(p[3]).startswith("/Windows/") and "leave" not in p[3]: there[json.loads(p[3])[1:]] = p[1]
if "About this copy.TXT" in there: there["_About this copy.TXT"] = there.pop("About this copy.TXT")   # that name is ours
def ask(to):
    return subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "-at", f"[{c.ip}%{c.card}]:4244", "save", to], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
def end(p, most=120):
    try: return p.communicate(timeout=most)[0].decode(errors="replace").strip()
    except subprocess.TimeoutExpired: p.kill(); return "NOTHING FOR TOO LONG " + p.communicate()[0].decode(errors="replace")

c.on(True); c.report(); c.meet(); e.until(nice, "save-start"); time.sleep(6)
p = ask("/tmp/no"); e.until(plain, "save-ask"); time.sleep(1.5); e.shot("save-ask"); e.keys("no\n"); s = end(p)
want(p.returncode and "nobody at that computer has said yes" in s and not os.path.exists("/tmp/no"), "a no is a no", s); e.until(nice, "save-back"); time.sleep(2)
p = ask("/tmp/esc"); e.until(plain, "save-ask"); time.sleep(1.5); e.keys("\x1b"); s = end(p); want(p.returncode and "nobody at that computer has said yes" in s, "Esc is a no too", s); e.until(nice, "save-back"); time.sleep(2)

p = ask("/tmp/half"); e.until(plain, "save-ask"); time.sleep(1.5); p.send_signal(signal.SIGSTOP)       # home takes nothing, so it cannot come to an end
e.keys("yes\n"); time.sleep(8); e.shot("save-copying"); e.keys("\x1b"); p2 = e.until(nice, "save-back", 15); want(nice(p2), "Esc ends it, although home takes nothing"); p.send_signal(signal.SIGCONT); s = end(p)
want(p.returncode and "not complete" in s, "stopped in the middle, and home knows it", s); time.sleep(2)

t = time.time(); p = ask("/tmp/copy"); e.until(plain, "save-ask"); time.sleep(1.5); e.keys("yes\n"); s = end(p); want(p.returncode == 0, f"the copy came in {time.time() - t:.0f} seconds", s); say(s)
here = {os.path.relpath(os.path.join(d, f), "/tmp/copy"): hashlib.sha256(open(os.path.join(d, f), "rb").read()).hexdigest() for d, _, all in os.walk("/tmp/copy") for f in all}
about = open("/tmp/copy/About this copy.txt").read(); here.pop("About this copy.txt"); say(about)
short = lambda n: "/".join(x[:90] for x in n.split("/"))           # a long name is cut where it is kept
a, b = {short(n): h for n, h in there.items()}, {short(n): h for n, h in here.items()}
want(len(a) >= 6 and a == b, f"these are all {len(a)} files that the kernel has seen there", (sorted(set(a) ^ set(b)), [n for n in a if n in b and a[n] != b[n]]))
want(f"{len(b)} files" in about and "no Windows has made it" in about and ("completely (1)" in about if kind != "old" else "completely (2)" in about and "BitLocker" in about), "and it says so", about)
r = c.reach("save", "/tmp/copy"); want(r[0] and "new or empty" in r[2], "it does not write into a folder with something in it", r)
e.until(nice, "save-end")
if kind == "old": r = c.reach("windows"); want("BitLocker has encrypted" in r[1], "it tells about the encrypted part", r); say(r[1])
l = open(c.log, "rb").read().decode(errors="replace"); want(not re.search(r"BUG:|Oops|WARNING:|segfault", l), "the kernel has no complaint", l[-900:])
c.off(); want(sums(f"{c.d}/sata") == was and sums(f"{c.d}/nvme") == c.other, "its disks are as they were")
# Only an encrypted one
with open(f"{c.d}/sata", "r+b") as f: f.write(b"\xeb\x58\x90-FVE-FS-" + bytes(500)); f.flush()
c.on(True); r = c.report(); c.meet(); want(r.get("windows"), "it offers to look at the encrypted one", r.get("disks"))
for what in (("windows",), ("save", "/tmp/none")): r = c.reach(*what); want(r[0] and "BitLocker has encrypted" in r[2], f"{what[0]}: it says why it cannot", r)
c.off(); say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
