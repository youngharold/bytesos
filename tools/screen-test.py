# Runs in the builder, see screen-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind, model = sys.argv[1], len(sys.argv) > 2
c = Computer(kind, **({"cpu": "Nehalem", "memory": 2048} if model else {})); e = Seen(c, kind)
tell, shot, colours, until, keys, mouse, press, ended = e.tell, e.shot, e.colours, e.until, e.keys, e.mouse, e.press, e.ended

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
