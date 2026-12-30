# See show-test.sh
import os, socket, subprocess, sys, time
sys.path.insert(0, "/w/tools"); from computers import Computer, say
what = sys.argv[1]; none = what.endswith("none")
c = Computer({"none": "new", "oldnone": "old"}.get(what, what), memory=1800); c.monitor = True
if none: c.vga = "none"
c.on("phone"); r = c.report(200); say("ok   it has started,", r.get("model"), f"after {time.time() - c.at:.0f} s")
phone = subprocess.Popen(["/w/build/plug/cable.test", "-test.run", "RealCable", "-test.v", "-test.timeout", "10m"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, env={**os.environ, "CARD": c.card})
fails = 0
def ok(good, *text):
    global fails; fails += not good; say("ok  " if good else "FAIL", *text)
def until(word):
    while l := phone.stdout.readline():
        if l.startswith(word): return l.split()
        if not l.startswith(("===", "DONE")): say("     phone:", l.rstrip())
    raise Exception(f"the phone ended before {word}")
def do(line): phone.stdin.write(line + "\n"); phone.stdin.flush(); return until("DONE")
def ppm(f):
    b = open(f, "rb").read(); h = b.split(b"\n", 3); w, high = map(int, h[1].split()); return w, high, h[3]
u = None
def dump(f):
    global u
    if not u: u = socket.socket(socket.AF_UNIX); u.connect(f"{c.d}/monitor")
    if os.path.exists(f): os.remove(f)
    u.sendall(f"screendump {f}\n".encode())
    for _ in range(50):
        time.sleep(0.1)
        try:
            w, h, b = ppm(f)
            if len(b) == 3 * w * h: return w, h, b
        except (OSError, IndexError, ValueError): pass
def same(name):
    global last
    for _ in range(6):                           # a clock may have gone on between the two
        do(f"shot /shots/{name}.ppm"); last = ppm(f"/shots/{name}.ppm")
        if none: return len(set(last[2][i:i + 3] for i in range(0, len(last[2]), 303))) > 1
        there = dump(f"/shots/{name}-there.ppm")
        if there == last: return True
    return False
try: s = until("SCREEN")
except Exception:
    say(open(c.log, "rb").read()[-1500:].decode(errors="replace")); raise
say("    ", *s)
time.sleep(20 if none else 8)                      # the start screen takes its time in a virtual computer
ok(same("first"), "the phone shows what stands on the screen")
def step(name, text, *what):
    before = last
    for x in what: do(x)
    time.sleep(3); ok(same(name) and last != before, text)
step("back", "Esc on the phone closes the page with the code", "key 0xff1b")
step("tab", "Tab moves on", "key 0xff09")
step("enter", "Enter opens what was chosen", "key 0xff0d")
step("esc", "and Esc closes it", "key 0xff1b")
step("tap", "a finger there opens a page here", f"tap {last[0] * 7 // 10} {last[1] * 15 // 100}")
if len(sys.argv) > 2:                             # and one of the ready programs, from the phone
    step("home", "Esc closes it", "key 0xff1b")
    step("programs", "P shows the programs", "type p")
    step("ready", "the second line has the ready ones", "key 0xff54", "key 0xff0d")
    step("counter", "Counter opens", "key 0xff54", "key 0xff0d"); time.sleep(5)
    do("shot /shots/counter.ppm"); last = ppm("/shots/counter.ppm")
    step("counted", "and counts", f"tap {last[0] * 74 // 100} {last[1] * 20 // 100}")
log = open(c.log, "rb").read().decode(errors="replace")
ok(c.q.poll() is None, "it still runs")
d = do("shot /shots/end.ppm"); say("     the phone got", d[2], "pictures,", int(d[3]) // (last[0] * last[1]), "times the whole screen")
phone.stdin.close(); phone.wait(20); time.sleep(1)
for l in log.splitlines():
    if "screen" in l: say("    ", l[-150:])
c.off(); say("passed" if not fails else "NOT PASSED"); sys.exit(fails > 0)
