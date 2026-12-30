# Runs in the builder, see pool-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
import urllib.request, urllib.error
bad, began = 0, time.time()
def want(ok, what, more=""):
    global bad; say(f"{time.time() - began:5.0f} s  " + ("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:1500]}")); bad |= not ok
def must(ok, what, more=""):
    want(ok, what, more)
    if not ok: say("NOT PASSED"); os._exit(1)
subprocess.run(["bash", "-ec", r"""mkdir -p /b; for a in ip brctl; do ln -sf "$(command -v busybox)" /b/$a; done; /b/ip link add br0 type bridge; /b/ip link set br0 up"""], check=True)
# One home for all of them, and its tool with the programs beside it
os.mkdir(f"{w}/at"); shutil.copy("/w/build/plug/reach", f"{w}/at/reach")
for n in ("llama-pc-v2", "llama-pc-v3", "part-pc-v2", "part-pc-v3"): os.symlink(f"/m/programs/{n}", f"{w}/at/{n}")
key = f"{w}/home"
def home(*do, wait=120, types=""):
    p = subprocess.run([f"{w}/at/reach", "-key", key, *do], capture_output=True, timeout=wait, input=types.encode())
    return p.returncode, p.stdout.decode(errors="replace").strip(), p.stderr.decode(errors="replace").strip()
home("name")
# Three small ones of two generations of processors, and a large one that says what the answer is.
# Each generation rounds in its own way. In a pretended model many words are nearly as good as the
# best one, and there that decides, so then all of them have the same
memory, model, plenty = int(os.environ["MEMORY"]), "/m/model.gguf", int(os.environ["PLENTY"])
if os.environ["TIMES"] != "1": model = f"{w}/model.gguf"; say("       a pretended larger model: " + run("python3", "/w/tools/larger-model.py", "/m/model.gguf", model, os.environ["TIMES"]).decode().strip())
house = {"Kitchen": Computer("kitchen", cpu="Nehalem", memory=memory), "Attic": Computer("attic", cpu="Haswell-v4" if model == "/m/model.gguf" else "Nehalem", memory=memory), "Shed": Computer("shed", cpu="Nehalem", memory=memory), "Big": Computer("big", cpu="Nehalem", memory=plenty)}
for i, c in enumerate(house.values()): c.nic = f"e1000e,mac=52:54:00:12:34:7{i}"; shutil.copy(key, f"{c.d}/home")
say(f"       a model of {os.path.getsize(model) >> 20} MB, three computers with {memory} MB of memory each, and one with {plenty}")
def on(c): c.on(False); run("/b/brctl", "addif", "br0", c.lan)
names = {}
def install(label):
    c = house[label]; c.on(True); r = c.report(400); c.meet(); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD")
    r = c.reach("install", disk["name"], f"{w}/image", wait=400); assert r[0] == 0 and len(r[1]) == 43, r
    names[label] = r[1]; time.sleep(1); c.off(); on(c); r = c.report(400); assert r.get("own_disk") == disk["name"], r
with concurrent.futures.ThreadPoolExecutor() as many: list(many.map(install, house))
with open(key + ".computers", "w") as f: [f.write(f"{n} new\n") for n in names.values()]
for label, n in names.items(): r = home("-on", n, "call", label); assert r[0] == 0, r
want(True, "four computers have BytesOS on their disks, and one home")
state = lambda c, *job: home("-on", c, "work", *job)[1]
def until(is_so, most, step=2):
    t = time.time()
    while time.time() < t + most:
        if is_so(): return time.time() - t
        time.sleep(step)
    return 0
class Way: # to the AI of one of them, through a port here
    def __init__(self, to="Kitchen"): self.to = to
    def __enter__(self): self.p = subprocess.Popen([f"{w}/at/reach", "-key", key, "-on", self.to, "open", "ai", "127.0.0.1:8091"], stderr=subprocess.PIPE); self.p.stderr.readline(); return self
    def __exit__(self, *_): self.p.kill(); self.p.wait()
    def ask(self, path, data=None, wait=1200):
        try: return json.loads(urllib.request.urlopen(urllib.request.Request("http://127.0.0.1:8091" + path, data and json.dumps(data).encode(), {"Content-Type": "application/json"}), timeout=wait).read())
        except Exception as e: return {"error": repr(e)}
question = lambda n=8: {"prompt": "The capital of France is", "n_predict": n, "temperature": 0, "cache_prompt": False}
def answer(who, to="Kitchen"):
    t = time.time()
    with Way(to) as x: r = x.ask("/completion", question())
    must("content" in r, f"{who} answers, {time.time() - t:.0f} s: The capital of France is{r.get('content')}", (r, state(to, "ai"))); return r["content"]
def ready(to="Kitchen"):
    if not state(to, "ai").startswith("ai  works and listens"): return False
    with Way(to) as x: return x.ask("/health", wait=20).get("status") == "ok"
def look(what): # at the memory of the hub's program, and at what its disk has read. Pages that were read for the sum are not on the bill of its group
    file = lambda f: home("-on", "Kitchen", "file", f)[1]
    s = {l.split()[0]: int(l.split()[1]) for l in file("/sys/fs/cgroup/work/ai/memory.stat").split("\n") if len(l.split()) == 2}
    e = dict(l.split() for l in file("/sys/fs/cgroup/work/ai/memory.events").split("\n") if len(l.split()) == 2)
    m = {l.split(":")[0]: int(l.split()[1]) >> 10 for l in file("/proc/meminfo").split("\n") if len(l.split()) > 1}
    most, own = file("/sys/fs/cgroup/work/ai/memory.max"), json.loads(home("-on", "Kitchen", "report")[1]).get("own_disk", "sda")
    n = {"own": s.get("anon", 0) >> 20, "of files": s.get("file", 0) >> 20, "files in use on the whole computer": m.get("Mapped", 0), "limit": int(most) >> 20 if most.isdigit() else 0, "major faults": s.get("pgmajfault", 0), "killed": int(e.get("oom_kill", 0)), "available": m.get("MemAvailable", 0), "read from the disk": int((file(f"/sys/block/{own}/stat").split() or [0] * 3)[2]) >> 11}
    say(f"       the hub {what}: " + ", ".join(f"{k} {v}" for k, v in n.items()) + " (MB)"); return n
# None of them can do it alone, and two are too few
size = os.path.getsize(model) >> 20
for c in ("Kitchen", "Attic", "Shed"): r = home("-on", c, "ai", model, wait=300); want(r[0] and state(c) == "", f"{c} alone: {r[2]}", r)
r = home("pool", model, "Attic", "Shed", wait=300); want(r[0] and "MB are missing" in r[2] and state("Attic") == state("Shed") == "", "two of them are too few, and nothing changes", r); say("       " + r[1].replace("\n", "\n       ") + "\n       " + r[2])
# The large one can
t = time.time(); r = home("-on", "Big", "ai", model, wait=1500); must(r[0] == 0 and until(lambda: ready("Big"), 900), f"the large one has the model alone, {time.time() - t:.0f} s", (r, state("Big", "ai"))); alone = answer("the large one", "Big"); house["Big"].off()
# Together
t = time.time(); r = home("pool", model, "Kitchen", "Attic", "Shed", wait=3000); say("       " + r[1].replace("\n", "\n       ")); must(r[0] == 0, f"three of them have it together, {time.time() - t:.0f} s", (r, state("Kitchen", "ai")[-3000:], state("Attic", "part")))
n = look("after the start"); want(n["limit"] < size, "the hub's program may have less memory than the file is long", n); small = [c for c in house if c != "Big"]
for c in small: say("       " + c + ": " + state(c))
want(all("uses it now" in state(c) for c in ("Attic", "Shed")), "both members calculate for the hub", state("Attic")); want(answer("the pool") == alone, "with the same words"); a = look("after an answer"); answer("the pool"); b = look("after another one"); want(not b["killed"] and b["read from the disk"] - a["read from the disk"] < 20, "it reads next to nothing from its disk for an answer", (a, b)); left = b["available"]; want(left > 100, "and the computer has memory left for itself", left)
# One is switched off in the middle of an answer
said = {}
def asks():
    with Way() as x: said["r"] = x.ask("/completion", question(400)); said["at"] = time.time()
a = threading.Thread(target=asks); a.start(); time.sleep(15); want(not said, "a long answer is on its way", said); house["Shed"].off(); t = time.time()
until(lambda: "asks again and again" in state("Kitchen", "ai"), 200, 1); r = state("Kitchen", "ai"); want(r.startswith("ai  waits and asks again and again: Shed "), f"a member is switched off, and the hub knows it, {time.time() - t:.0f} s", r[:900]); say("       " + r.split("\n")[0])
a.join(60); want("error" in said.get("r", {}), "the question ends with it", said); want("Shed" in json.loads(home("-on", "Kitchen", "report")[1]).get("pool_missing", ""), "its report names the one that is missing")
time.sleep(60); r = state("Kitchen", "ai"); want("asks again and again: Shed does not answer" in r and "started" not in r.split("\n")[0], "a minute later it has not started again and again", r[:900]); want("uses it now" not in state("Attic"), "the other member is free meanwhile", state("Attic"))
t = time.time(); on(house["Shed"]); must(until(ready, 2400), f"it is switched on again, and by itself the pool works, {time.time() - t:.0f} s", (state("Kitchen", "ai")[:2000], state("Shed", "part"))); say("       " + state("Kitchen", "ai").split("\n")[0])
want(answer("the pool") == alone, "with the same words")
# The hub itself loses its power
house["Kitchen"].off(); t = until(lambda: "uses it now" not in state("Attic") + state("Shed"), 200, 1); want(t, f"the hub is switched off, and both members are free, {t:.0f} s", state("Attic"))
t = time.time(); on(house["Kitchen"]); must(until(ready, 2400), f"it is switched on again, and by itself the pool works, {time.time() - t:.0f} s", (state("Kitchen", "ai")[:2000], state("Shed", "part"))); want(answer("the pool") == alone, "with the same words")
# The right to come in can be taken back, and the end of it all
r = home("pool-off", "Kitchen", "Attic", "Shed"); want(r[0] == 0 and not any(state(c) for c in small), "home ends it, and nothing is left", (r, [state(c) for c in small]))
for label, c in house.items():
    r = home("-on", label, "log")[1] if label != "Big" else ""; want(not re.search(r"BUG:|Oops|WARNING:|hung task|segfault", r), f"{label}: the kernel has no complaint", r[-900:])
    c.off(); want(sums(f"{c.d}/nvme") == c.other, f"{label}: its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
