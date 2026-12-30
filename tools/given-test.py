# Runs in the builder, see setup-test.sh. A small program comes to an old computer from the other
# end of its cable, and later from home. The computer tries it, and only somebody there starts it.
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind); e = Seen(c, kind); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
good = '''# Counter
def start():
    return {"n": 1}

def show(s):
    return [title("Counter"), bar(s["n"] / 10), text("Press m for more, z for less"), grid(2, [("m", "more"), ("z", "less")])]

def tap(s, id, said):
    s["n"] += 1 if id == "more" else -1
'''
def file(name, text): open(f"{w}/{name}", "w").write(text); return f"{w}/{name}"
def shows(part, name, what, most=60):
    p = e.until(lambda p: nice(p) and bar(p) is not None and abs(bar(p) - part) < 0.03, name, most); b = bar(p) if nice(p) else "a page of text"
    want(b not in (None, "a page of text") and abs(b - part) < 0.03, what, b)
def back(name): p = e.until(nice, name); want(nice(p), "the start screen is there"); time.sleep(3)

c.on(True); r = c.report(); c.meet(); back("start")
x = c.reach("program", file("good", good), wait=300); want(x[0] == 0 and '"Counter"' in x[1], "it takes one that works", x)
x = c.reach("program", f"{w}/good", wait=300); want(x[0] == 0 and '"Counter"' in x[1], "the same once more is no second one", x)
x = c.reach("program", file("two", good.replace("/ 10", "/ 5")), wait=300); want(x[0] == 0 and '"Counter 2"' in x[1], "another one with this name gets a number", x)
for name, text, why in [("word", good.replace("title(", "headline("), "headline"), ("memory", good.replace('{"n": 1}', '{"n": len("a" * 400000000)}'), "memory"),
        ("endless", good.replace("def show(s):\n", "def show(s):\n    while True:\n        s = s\n"), "never ends"), ("words", "Hello, this is a letter", "")]:
    x = c.reach("program", file(name, text), wait=300); want(x[0] == 1 and "422" in x[2] and why in x[2], f"it does not take this one: {name}", x)
want(c.reach("hello")[1] == "BytesOS", "after all that the computer is well")
for f in ("report", "log"): want("Counter" not in c.reach(f)[1], f"the {f} does not say what somebody has here")
time.sleep(2); e.shot("given"); e.keys("p"); time.sleep(2); e.shot("programs"); e.tell("sendkey down", "sendkey down", "sendkey down", pause=0.5); time.sleep(1); e.keys("\n"); shows(0.1, "counter", "somebody opens it, and it is new")
for k in "mmm": e.keys(k); time.sleep(1.5)
shows(0.4, "used", "it works"); e.keys("\x1b"); time.sleep(1); e.keys("\x1b"); time.sleep(1)

# With BytesOS on its disk they stay, and home can send one without the phone
disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); x = c.reach("install", disk["name"], f"{w}/image", wait=300); want(x[0] == 0, "BytesOS is on its disk", x); me = x[1].split()[-1] if x[0] == 0 else "-"; c.off()
c.on(False); r = c.report(); want(r.get("own_disk") == disk["name"], "it starts from it", r); back("own")
end = time.time() + 60
while time.time() < end and c.home("-on", me, "hello")[0]: time.sleep(1)
x = c.home("-on", me, "program", file("third", "# From home\n" + good), wait=300); want(x[0] == 0 and '"From home"' in x[1], "home sends one through the house", x); time.sleep(5); c.off()
want(all(t in open(f"{c.d}/sata", "rb").read() for t in (b"# Counter", b"# From home")), "all of them lie on the disk")
c.on(False); c.report(); back("own-2"); time.sleep(5); e.keys("p"); time.sleep(2); e.shot("list"); e.tell("sendkey down", "sendkey down", "sendkey down", pause=0.5); time.sleep(1); e.keys("\n"); shows(0.4, "kept", "after a power cut the first one is as somebody has left it")
want(all(d.get("locked") for d in c.report()["disks"]), "all disks are locked", c.report()["disks"])
logs = subprocess.run(["grep", "-ahoE", "BUG:|Oops|segfault|WARNING:.*|panic: .*", *[f"{c.d}/log{i}" for i in range(1, c.n + 1)]], capture_output=True, text=True).stdout; want(not logs, "the kernel has no complaint", logs); c.off()
want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
