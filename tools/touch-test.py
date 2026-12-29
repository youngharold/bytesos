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
# The questions of the first program, with keys on the screen. The log says where they are.
text = lambda: open(c.log, errors="replace").read()
def keys(*names, wait=20):
    end = time.time() + wait
    while time.time() < end:
        l = [x for x in text().splitlines() if "keys of " in x]
        if l:
            size, all = l[-1].split("keys of ")[1].split(":", 1); w, h = map(int, size.split(" x "))
            k = {x.rsplit(",", 4)[0]: list(map(int, x.rsplit(",", 4)[1:])) for x in all.split()}
            if all_in(names, k): return w, h, k
        time.sleep(0.2)
    return 0, 0, {}
all_in = lambda names, k: all(n in k for n in names)
def at_key(name, wait=20):
    w, h, k = keys(name, wait=wait)
    if not k: want(False, "there is a key " + name); return
    x, y, wide, high = k[name]; line = 32 if H // 32 == h else 16; one = line // 2
    return (x + wide / 2) * one / W, (y + high / 2) * line / H
def key(*names):
    for n in names:
        p = at_key(n)
        if p: qmp(send(*at(0, *p))); time.sleep(0.25); qmp(send(mtt("end", 0))); time.sleep(1.2 if n in ("Keys", "Hide") else 0.35)
def new_page(do, *names): # nobody can press what was not there yet
    n = text().count("keys of "); do(); end = time.time() + 40
    while text().count("keys of ") == n and time.time() < end: time.sleep(0.2)
    w, h, k = keys(*names); time.sleep(1); return k
k = new_page(lambda: tap(0.75, 0.42), "1", "2", "Keys", "Esc", "Enter"); want(k, "a tap on Install asks a question, with keys under it"); e.shot("question")
tap(0.5, 0.02); time.sleep(1); want(not ready(e.shot("still")), "a tap beside them changes nothing")
key("Esc"); want(ready(e.until(ready, "again")), "Esc goes back"); time.sleep(1)
new_page(lambda: tap(0.75, 0.42), "1", "2")
k = new_page(lambda: key("2"), "Keys"); want("2" not in k and k, "a tap on a line of the list chooses it"); e.shot("name")
new_page(lambda: key("Keys"), "q", "Del"); key("ABC", "K", "abc", "i", "x", "Del", "t", "Space", "#+=", "/", "Hide"); e.shot("named")
k = new_page(lambda: key("Enter"), "Enter"); e.shot("sure"); before = sums(f"{c.d}/sata")
key("Keys", "e", "r", "a", "s", "Enter"); time.sleep(3); want(sums(f"{c.d}/sata") == before, "a part of the word erases nothing")
if ready(e.until(ready, "not-yet")):
    time.sleep(1); new_page(lambda: tap(0.75, 0.42), "2"); new_page(lambda: key("2"), "q"); new_page(lambda: key("Enter"), "e")
e.shot("typing"); key("e", "r", "a", "s", "e"); e.shot("typed"); key("Enter")
end = time.time() + 150
while time.time() < end and '"own_disk":"sda"' not in text().replace(" ", ""): time.sleep(1)
want('"own_disk":"sda"' in text().replace(" ", ""), "BytesOS is on the disk, and nobody had a keyboard", text()[-900:]); want(ready(e.until(ready, "done", 60)), "and the start screen is back")
time.sleep(1); done = e.shot("done"); tap(0.75, 0.8 if kind == "old" else 0.9); differs = lambda p: sum(a != b for a, b in zip(p[2], done[2])) > 20000
want(differs(e.until(differs, "off-again")), "Switch off opens, one line higher than before"); time.sleep(1); tap(0.5, 387 / 2560 * W / H); want(e.ended(), "a tap on Switch off does it")
if bad: e.shot("last")
want('"raid":true' in open(c.log, errors="replace").read().replace(" ", ""), "it knows a disk that belongs to a RAID")
log = open(c.log, errors="replace").read(); want("it has a touch screen: 32768 x 32768" in log, "it says so", log[-600:]); c.off() if not e.ended(0.1) else None
want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("NOT PASSED" if bad else "PASS"); sys.exit(bad)
