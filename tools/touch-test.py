# Runs in the builder, see setup-test.sh. This computer has a touch screen, and nobody
# uses anything but a finger.
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind); e = Seen(c, kind)
# "Ready" is the only green on it, and the first program has looked at everything then
ready = lambda p: sum(g > 180 and r < 100 and b < 170 for r, g, b in zip(p[2][::3], p[2][1::3], p[2][2::3])) > 100

f = Finger(c); qmp, mtt, send, at, tap = f.qmp, f.mtt, f.send, f.at, f.tap

# Its other disk was joined with a second one, which is not there any more
n = os.path.getsize(f"{c.d}/nvme")
with open(f"{c.d}/nvme", "r+b") as o: o.seek(n - 1024); o.write(b"Intel Raid ISM Cfg Sig. 1.3.00")
c.other = sums(f"{c.d}/nvme")
c.on("bare"); home = e.until(ready, "home", 200); want(ready(home), "the start screen comes")
if kind == "tall":                               # the kernel does not know that this one lies on its side
    want(home[0] < home[1], "it is an unknown tablet, so the picture stands on its narrow side", home[:2])
    said = lambda n: os.path.exists(c.log) and open(c.log, errors="replace").read().count(f"the picture is turned by {n} quarters")
    for n in (1, 3, 2, 0, 1):                    # every side, and once more. The finger has to follow, or it hits nothing
        was = said(n); tap(0.75 if f.turn & 1 else 0.5, 0.9 if f.turn & 1 else 0.93); time.sleep(1.5); e.shot("choose")
        tap(0.5, (387 + 3 * 230) / (2560 * 800 if f.turn & 1 else 1440 * 1280) * (1280 if f.turn & 1 else 800)); end = time.time() + 20
        while said(n) == was and time.time() < end: time.sleep(0.5)
        want(said(n) > was, f"a tap on Turn the picture turns it by {n}"); e.turn = f.turn = n; time.sleep(4); home = e.until(ready, "home", 60)
    want(ready(home), "the start screen is back")
time.sleep(1.5); home = e.shot("home")            # "Ready" can be there before the lines below it are
W, H = home[:2]; want(W > H, "the picture is as wide as somebody holds it", (W, H)); same = lambda p: sum(a != b for a, b in zip(p[2][W * 3 * H // 4:], home[2][W * 3 * H // 4:])) < 200
qmp(send(*at(0, 0.75, 0.9))); time.sleep(1); held = e.shot("held"); want(held[2] != home[2], "a finger that lies on a line is seen")
qmp(send(*at(1, 0.75, 0.9)), send(mtt("end", 1))); time.sleep(1.5); want(same(e.shot("two")), "two fingers press nothing")
qmp(send(mtt("end", 0))); time.sleep(1); qmp(send(*at(0, 0.75, 0.9)))
qmp(send(mtt("update", 0), *at(0, 0.09, 0.49)[1:]), send(mtt("end", 0))); time.sleep(1.5)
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
k = new_page(lambda: tap(0.75, 0.49), "1", "2", "Keys", "Esc", "Enter"); want(k, "a tap on Install asks a question, with keys under it"); e.shot("question")
tap(0.5, 0.02); time.sleep(1); want(not ready(e.shot("still")), "a tap beside them changes nothing")
key("Esc"); want(ready(e.until(ready, "again")), "Esc goes back"); time.sleep(1)
new_page(lambda: tap(0.75, 0.49), "1", "2")
k = new_page(lambda: key("2"), "Keys"); want("2" not in k and k, "a tap on a line of the list chooses it"); e.shot("name")
new_page(lambda: key("Keys"), "q", "Del"); key("ABC", "K", "abc", "i", "x", "Del", "t", "Space", "#+=", "/", "Hide"); e.shot("named")
k = new_page(lambda: key("Enter"), "Enter"); e.shot("sure"); before = sums(f"{c.d}/sata")
key("Keys", "e", "r", "a", "s", "Enter"); time.sleep(3); want(sums(f"{c.d}/sata") == before, "a part of the word erases nothing")
if ready(e.until(ready, "not-yet")):
    time.sleep(1); new_page(lambda: tap(0.75, 0.49), "2"); new_page(lambda: key("2"), "q"); new_page(lambda: key("Enter"), "e")
e.shot("typing"); key("e", "r", "a", "s", "e"); e.shot("typed"); key("Enter")
end = time.time() + 150
while time.time() < end and '"own_disk":"sda"' not in text().replace(" ", ""): time.sleep(1)
want('"own_disk":"sda"' in text().replace(" ", ""), "BytesOS is on the disk, and nobody had a keyboard", text()[-900:]); want(ready(e.until(ready, "done", 60)), "and the start screen is back")
time.sleep(1); done = e.shot("done"); tap(0.75, 0.9); differs = lambda p: sum(a != b for a, b in zip(p[2], done[2])) > 20000
want(differs(e.until(differs, "off-again")), "Switch off opens, also when Install is gone"); time.sleep(1); tap(0.5, 387 / 2560 * W / H); want(e.ended(), "a tap on Switch off does it")
if bad and not e.ended(0.1): e.shot("last")
if kind == "tall" and not bad:                   # now from its own disk
    c.on(""); end = time.time() + 200
    corner = lambda p: b"".join(p[2][y * p[0] * 3:(y * p[0] + p[0] * 3 // 10) * 3] for y in range(200))  # the name and "Ready": the list beside them is another one now
    while not said(1) and time.time() < end: time.sleep(1)
    time.sleep(5); wide = e.until(ready, "own", 60); want(said(1) == 1 and ready(wide) and sum(a != b for a, b in zip(corner(wide), corner(done))) < 3000, "it remembers that after a restart, without the stick")
    time.sleep(2); tap(0.75, 0.9); time.sleep(1.5); tap(0.5, (387 + 3 * 230) / (2560 * 800) * 1280); end = time.time() + 30
    while not said(3) and time.time() < end: time.sleep(0.5)
    want(said(3) == 1, "there it turns to the other side"); time.sleep(12); c.off(); c.on(""); end = time.time() + 200
    while not said(3) and time.time() < end: time.sleep(1)
    want(said(3) == 1 and not said(1), "and that is written down too"); c.off()
    c.log = c.log[:-1] + "1"
want('"raid":true' in open(c.log, errors="replace").read().replace(" ", ""), "it knows a disk that belongs to a RAID")
log = open(c.log, errors="replace").read(); want("it has a touch screen: 32768 x 32768" in log, "it says so", log[-600:]); c.off() if not e.ended(0.1) else None
want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("NOT PASSED" if bad else "PASS"); sys.exit(bad)
