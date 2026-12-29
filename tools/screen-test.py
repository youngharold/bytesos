# Runs in the builder, see screen-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind, model = sys.argv[1], len(sys.argv) > 2
c = Computer(kind, **({"cpu": "Nehalem", "memory": 2048} if model else {})); c.monitor = True
if kind != "old": c.extra = ["-device", "usb-mouse"]      # the old one has a mouse with a round plug
def tell(*lines, pause=0.03):
    while not os.path.exists(f"{c.d}/monitor"): time.sleep(0.2)
    u = socket.socket(socket.AF_UNIX); u.connect(f"{c.d}/monitor")
    for l in lines: u.sendall(l.encode() + b"\n"); time.sleep(pause)
    time.sleep(0.1); u.close()
def shot(name):
    f = f"/shots/{kind}-{name}.ppm"
    if os.path.exists(f): os.remove(f)
    tell(f"screendump {f}"); n = -1
    while n < 0 or os.path.getsize(f) != n: n = os.path.getsize(f) if os.path.exists(f) else -1; time.sleep(0.3)
    b = open(f, "rb").read(); m = re.match(rb"P6\s+(\d+) (\d+)\s+255\s", b); return int(m[1]), int(m[2]), b[m.end():]
# The start screen has soft letters. A page of text has only a few colours
colours = lambda p: len({p[2][i:i + 3] for i in range(0, len(p[2]), 3)})
def until(ok, name, most=40):
    t = time.time()
    while True:
        p = shot(name)
        if ok(p) or time.time() > t + most: return p
        time.sleep(1)
def keys(text):
    names = {" ": "spc", "?": "shift-slash", ".": "dot", "\n": "ret", "\b": "backspace", "\x1b": "esc"}
    tell(*["sendkey " + names.get(k, k) for k in text], pause=0.15)
def mouse(x, y):                                          # slow moves all go equally far, see far() in start/glass.go
    step = (10 * max(ready[0], 800) + 1300) // 2600
    tell(*["mouse_move -120 -120"] * 25, *["mouse_move 5 0"] * (x // step), *["mouse_move 0 5"] * (y // step), pause=0.05)
def press(x, y): mouse(x, y); tell("mouse_button 1", "mouse_button 0", pause=0.2)
def ended(most=20):
    try: c.q.wait(most); return True
    except subprocess.TimeoutExpired: return False

c.on("stick"); p = until(lambda p: colours(p) > 20, "looking", 90); want(colours(p) > 20, "it has the start screen while it looks at itself", p[:2])
r = c.report(); time.sleep(3); ready = shot("ready"); want(ready[:2] == p[:2] and ready[0] >= 640 and ready[2] != p[2], "and then it shows what it has found", ready[:2])
tell("sendkey down"); keys("\n"); time.sleep(1); a = shot("computer"); want(a[2] != ready[2], "the keyboard opens a page")
keys("\x1b"); mouse(200, 300); time.sleep(0.5); m = shot("mouse"); n = sum(m[2][i:i + 3] != ready[2][i:i + 3] for i in range(0, len(m[2]), 3)); want(20 < n < 2000, "the mouse has an arrow, and nothing else is different", n)
q = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "new"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL); said = b""
while not re.search(rb"must show \d{3} \d{3}", said):
    b = q.stdout.read1(); said += b
    if not b: break
time.sleep(2); code = shot("code"); want(code[2] != ready[2] and b"must show" in said, "the code comes to the screen by itself", said)
rest = q.communicate(b"yes\n")[0]; me = (said + rest).decode().split("? Type yes: ")[-1][:8]; want(q.returncode == 0, "home comes in", (said, rest))
if model:
    disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); r = c.home("-on", me, "install", disk["name"], f"{w}/image", types=disk["name"] + "\n"); want(r[0] == 0, "BytesOS goes onto its disk", r)
    time.sleep(1); c.off(); c.on(False); r = c.report(); until(lambda p: colours(p) > 20, "own", 60)
    shutil.copy("/w/build/plug/reach", f"{w}/reach"); [os.symlink(f"/m/programs/{n}", f"{w}/{n}") for n in ("llama-pc-v2", "llama-pc-v3")]
    time.sleep(3); p = subprocess.run([f"{w}/reach", "-key", f"{c.d}/home", "-on", me, "ai", "/m/model.gguf"], capture_output=True, timeout=900); want(p.returncode == 0, "it gets a model", p.stderr)
    t = time.time()
    while "listens" not in c.home("-on", me, "work", "ai")[1] and time.time() < t + 400: time.sleep(2)
    time.sleep(20); shot("ask-home"); keys("a"); time.sleep(1); shot("ask"); keys("how much memory?"); time.sleep(1); shot("typed"); keys("\n"); time.sleep(2); before = shot("thinking")
    # While it thinks, a number changes every second. An answer stays as it is
    t = time.time(); now = before
    while time.time() < t + 420:
        time.sleep(7); was, now = now, shot("answer")
        if was[2] == now[2]: break
    want(was[2] == now[2], f"it has answered after about {time.time() - t:.0f} s")
    keys("so"); want(not ended(5), "a word under the answer does not switch it off")
    r = c.home("-on", me, "log")[1]; want("the start screen:" not in r, "the start screen has never failed", r[-900:]); keys("\x1b\x1b"); time.sleep(2)
    keys("o"); want(ended(), "O switches it off")
else:
    r = c.home("-on", me, "log")[1]; want("the start screen:" not in r and not re.search(r"BUG:|Oops|WARNING:|segfault", r), "the start screen has never failed, and the kernel has no complaint", r[-900:])
    time.sleep(1); W, H = ready[:2]; press(W * 3 // 4, H // 2 + 300 * W // 2560); time.sleep(1); shot("off"); want(not ended(3), "one press does not switch it off")
    press(W // 2, 387 * W // 2560); want(ended(), "a second one does")
c.off(); say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
