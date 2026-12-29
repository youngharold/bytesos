# Runs in the builder, see setup-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind, cpu="Nehalem", memory=2048); e = Seen(c, kind); f = Finger(c); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
before = sums(f"{c.d}/sata")
def still(name, most, pause=5):                  # until the picture stays as it is. True when it does
    end, now = time.time() + most, e.shot(name)
    while time.time() < end:
        time.sleep(pause); was, now = now, e.shot(name)
        if was[2] == now[2]: return now
    return None
c.on("bare"); r = c.report(); p = e.until(nice, "asleep"); time.sleep(3); asleep = e.shot("asleep"); want(nice(asleep), "it shows the start screen, with an AI that sleeps")
t = time.time(); e.keys("a"); time.sleep(3); p = e.shot("coming"); want(p[2] != asleep[2], "A brings it from the stick")
awake = still("awake", 300); want(awake and awake[2] != asleep[2] and nice(awake), f"it is here after about {time.time() - t:.0f} s"); time.sleep(20)
e.keys("a"); time.sleep(2); p = e.shot("ask"); want(p[2] != awake[2], "now A opens the page for questions"); 
# The own words with a finger, see ../start/words.go. Two thumbs write, and a keyboard writes the same there
W, H = p[:2]; tall = 2560 * H // W; high = min(200, (tall - 60 - 232 - 224 - 70) // 5); rows = ["1234567890", "qwertyuiop", "asdfghjkl'", "^zxcvbnm,<", "-.?    !!!"]
def key(k): r, row = next((r, row) for r, row in enumerate(rows) if k in row); i = row.index(k) + (row.count(k) - 1) / 2; return (60 + (i + 0.5) * 244) / 2560, (tall - 60 - (5 - r) * high + high / 2) / tall
f.tap(0.5, 377 / tall); time.sleep(2.5); empty = e.shot("words"); want(empty[2] != p[2], "a finger opens the keys for own words")
for k in "how mu<uch ": f.tap(*key(k)); time.sleep(0.3)
for i, k in enumerate("memory?"): f.qmp(f.send(*f.at(i % 2, *key(k))), *([f.send(f.mtt("end", 1 - i % 2))] if i else []))
f.qmp(f.send(f.mtt("end", 0))); time.sleep(1.5); by = e.shot("by-finger"); want(by[2] != empty[2], "it writes")
for _ in "how much memory?": e.keys("\b")
time.sleep(1); want(e.shot("gone")[2] == empty[2], "the keyboard takes back every letter of it"); e.keys("how much memory?"); time.sleep(1.5); want(e.shot("typed")[2] == by[2], "and it had been the right ones")
typed = e.shot("typed"); f.tap(*key("!")); time.sleep(3); thinks = e.shot("thinks"); want(thinks[2] != typed[2], "it thinks")
t = time.time(); p = still("answer", 500, 7); want(p and p[2] != thinks[2], f"it has answered after about {time.time() - t:.0f} s"); want(sums(f"{c.d}/sata") == before, "no disk was changed")
knows = re.findall(rb"the list of wishes already\? (\w+)", open(c.log, "rb").read()); want(knows == [b"true"], "it did not have to read the list of wishes", knows)

# With BytesOS it goes onto the disk
e.keys("\n"); time.sleep(1); e.keys("put BytesOS on this computer for good\n"); time.sleep(3); t = time.time(); p = still("offer", 300, 7); say(f"     the offer is there after about {time.time() - t:.0f} s")
disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); e.keys("\n"); p = e.until(plain, "which", 30); want(plain(p), "it offers what somebody has asked for in their own words, and Enter begins it"); time.sleep(1); e.keys(str(1 + [d["name"] for d in r["disks"]].index(disk["name"])) + "\n"); time.sleep(1); e.keys("\n"); time.sleep(1); e.keys("erase\n"); end = time.time() + 120
while time.time() < end and c.report(1800).get("own_disk") != disk["name"]: time.sleep(1)
want(c.report(1800).get("own_disk") == disk["name"], "BytesOS is on its disk"); e.shot("stores"); t = time.time(); p = e.until(nice, "done", 280); want(nice(p), f"and its AI {time.time() - t:.0f} s later"); time.sleep(3); e.shot("done"); c.off()
names = run("mdir", "-b", "-i", f"{c.d}/sata@@1M", "::/").decode(); want("ai.cfg" not in names and "carried" not in names and "plug" in names.lower(), "what only belongs on the stick is not on the disk", names)
c.on(False); r = c.report(300); want(r.get("own_disk") == disk["name"], "without the stick it starts from its own disk", r); e.until(nice, "alone"); time.sleep(3); e.keys("h"); e.until(plain, "window"); time.sleep(3)
q = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "new"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT); time.sleep(12); q.stdin.write(b"yes\n"); q.stdin.flush(); time.sleep(2); e.keys("yes\n")
out = q.communicate(timeout=200)[0].decode(); want(q.returncode == 0, "a home is let in", out); name = open(f"{c.d}/home.computers").read().split()[0]; end = time.time() + 400; x = ""
while time.time() < end and "works and listens" not in x: x = c.home("-on", name, "work")[1]; time.sleep(3)
want("ai  works and listens" in x and "kept on its disk" in x, "its AI works again by itself", x); e.until(nice, "again"); time.sleep(3); e.shot("again")

# The stick puts it over the BytesOS that is there. Its AI comes along again, for a new home as well
c.off(); c.on("bare"); c.report(300); e.until(nice, "over"); time.sleep(3); e.keys("i"); e.until(plain, "same"); time.sleep(1); e.keys("\n"); time.sleep(1); e.keys("erase\n"); time.sleep(15); p = e.until(nice, "twice", 280); want(nice(p), "BytesOS and its AI go onto the same disk again"); time.sleep(3)
os.remove(f"{c.d}/home.computers"); e.keys("h"); e.until(plain, "window"); time.sleep(3); q = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "new"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT); time.sleep(12); q.stdin.write(b"yes\n"); q.stdin.flush(); time.sleep(2); e.keys("yes\n")
out = q.communicate(timeout=200)[0].decode(); want(q.returncode == 0, "a home is let in without another start", out); name = open(f"{c.d}/home.computers").read().split()[0]; x = c.home("-on", name, "work")[1]; want("ai  works" in x and "kept on its disk" in x, "and finds the AI there", x)
x = c.home("-on", name, "log")[1]; want("stays away" not in x and "the start screen:" not in x and not re.search(r"BUG:|Oops|WARNING:|segfault", x), "the start screen has never failed, and the kernel has no complaint", x[-900:])
c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
