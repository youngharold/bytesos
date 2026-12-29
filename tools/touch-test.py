# Runs in the builder, see setup-test.sh. This computer has a touch screen, and nobody
# uses anything but a finger.
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind); e = Seen(c, kind)
c.extra = ["-device", "virtio-multitouch-pci", "-qmp", f"unix:{c.d}/qmp,server,nowait"]
# "Ready" is the only green on it, and the first program has looked at everything then
ready = lambda p: sum(g > 180 and r < 100 and b < 170 for r, g, b in zip(p[2][::3], p[2][1::3], p[2][2::3])) > 100

def qmp(*all):
    u = socket.socket(socket.AF_UNIX); u.connect(f"{c.d}/qmp"); f = u.makefile("rw")
    f.readline()
    for x in ({"execute": "qmp_capabilities"}, *all):
        f.write(json.dumps(x) + "\n"); f.flush()
        while True:
            a = json.loads(f.readline())
            if "event" not in a: break
        assert "error" not in a, a
        time.sleep(0.15)
    u.close()
mtt = lambda kind, slot, axis="x", value=0: {"type": "mtt", "data": {"type": kind, "slot": slot, "tracking-id": -1 if kind == "end" else slot + 5, "axis": axis, "value": value}}
send = lambda *ev: {"execute": "input-send-event", "arguments": {"events": list(ev)}}
at = lambda slot, x, y: (mtt("begin", slot), mtt("data", slot, "x", int(x * 32767)), mtt("data", slot, "y", int(y * 32767)))
def tap(x, y): qmp(send(*at(0, x, y)), send(mtt("end", 0)))

# Its other disk was joined with a second one, which is not there any more
n = os.path.getsize(f"{c.d}/nvme")
with open(f"{c.d}/nvme", "r+b") as f: f.seek(n - 1024); f.write(b"Intel Raid ISM Cfg Sig. 1.3.00")
c.other = sums(f"{c.d}/nvme")
c.on("bare"); home = e.until(ready, "home", 200); want(ready(home), "the start screen comes")
W, H = home[:2]; same = lambda p: sum(a != b for a, b in zip(p[2][W * 3 * H // 4:], home[2][W * 3 * H // 4:])) < 200
qmp(send(*at(0, 0.75, 0.9)), send(mtt("begin", 1), *at(1, 0.2, 0.2)[1:]), send(mtt("end", 1)))
time.sleep(1); held = e.shot("held"); want(held != home, "a finger that lies on a line is seen")
qmp(send(mtt("update", 0), mtt("data", 0, "x", 3000), mtt("data", 0, "y", 16000)), send(mtt("end", 0))); time.sleep(1.5)
want(same(e.shot("slid")), "one that slides off presses nothing")
tap(0.75, 0.9); time.sleep(1.5); off = e.shot("off"); want(not same(off) and not e.ended(1), "a tap opens the last line, Switch off")
tap(0.03, 387 / 2560 * W / H * 0.45); time.sleep(1.5); want(same(e.shot("back")), "the arrow goes back")
tap(0.75, 0.42); plain = lambda p: e.colours(p) <= 20
asks = e.until(plain, "question"); want(plain(asks), "a tap on Install asks a question"); time.sleep(2); tap(0.5, 0.5); time.sleep(1)
want(plain(e.shot("still")), "a short tap there changes nothing")
qmp(send(*at(0, 0.5, 0.5))); time.sleep(2); qmp(send(mtt("end", 0))); want(ready(e.until(ready, "again")), "and a long one goes back, so nobody is stuck without a keyboard")
time.sleep(1); tap(0.75, 0.9); time.sleep(1.5); tap(0.5, 387 / 2560 * W / H); want(e.ended(), "a tap on Switch off does it")
want('"raid":true' in open(c.log, errors="replace").read().replace(" ", ""), "it knows a disk that belongs to a RAID")
log = open(c.log, errors="replace").read(); want("it has a touch screen: 32768 x 32768" in log, "it says so", log[-600:]); c.off() if not e.ended(0.1) else None
want(sums(f"{c.d}/nvme") == c.other, "its disks are as they were")
say("NOT PASSED" if bad else "PASS"); sys.exit(bad)
