# Runs in the builder, see keep-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
import urllib.request
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
c = Computer(sys.argv[1]); c.on(True); r = c.report(); c.meet(); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD")
r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0, r
c.off(); c.on(False); r = c.report(); me = r["model"][:8]; do = lambda *a, **k: c.home("-on", me, *a, **k)
def state(until, most=40):
    end = time.time() + most
    while True:
        r = do("work")
        if until(r[1]) or time.time() > end: return r[1]
        time.sleep(1)
big = f"{w}/big"; open(big, "wb").write(random.randbytes(60 << 20))
job = {"files": {"worker": "/w/build/plug/worker", "big": big}, "run": ["worker", "serve"], "memory_mb": 64, "percent": 50, "again": True}
for name, keep in ("stays", True), ("goes", False):
    json.dump({**job, "keep": keep}, open(f"{w}/{name}.json", "w")); r = do("work", name, f"{w}/{name}.json")
    want(("also after the computer starts again" in r[2]) == keep and "it works" in r[2], f"{name}: it works", r)
r = json.loads(do("report")[1]); want(r["disks_locked"], "all disks are locked again")
time.sleep(1); c.off(); c.on(False); c.report(); t = time.time(); r = state(lambda s: "listens" in s)
want("stays" in r and "listens" in r and "goes" not in r, f"after a power cut the kept one works again, {time.time() - t:.0f} s after the first report", r)
r = json.loads(do("report")[1]); want(r["disks_locked"], "all disks are locked")
# Its large file stays on the disk now. It is the right one, and all that the program sees of the disk
p = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "-on", me, "open", "stays", "127.0.0.1:8091"], stderr=subprocess.PIPE); p.stderr.readline()
r = urllib.request.urlopen("http://127.0.0.1:8091/sum", timeout=60).read().decode(); p.kill(); want(r == sums(big) + " <nil>", "it reads its large file from the disk", r)
json.dump({**job, "run": ["worker", "thief"], "files_mb": 10, "again": False}, open(f"{w}/thief.json", "w")); r = do("work", "thief", f"{w}/thief.json"); want("MB in" not in r[2], "another program can have it without sending it again", r)
state(lambda s: "thief" in s and "ended" in s); r = do("work", "thief")[1]; out = [l for l in r.splitlines() if l.startswith("OPEN")]; want("the large file: e0f5e1e2 f" in r, "it is there to read, and for nothing else: no writing, no programs, no devices", r[-600:]); want("the thief is done" in r and not out, f"and {r.count('shut ')} ways out are shut there", out or r)
r = json.loads(do("report")[1]); want(r["disks_locked"], "all disks are locked"); do("end", "thief")
r = do("end", "stays"); want("it has ended" in r[1], "it ends", r); time.sleep(1)
c.off(); c.on(False); c.report(); time.sleep(5); r = do("work"); want(r[0] == 0 and r[1] == "", "and it does not come back", r)
r = do("log")[1]; want(not re.search(r"BUG:|Oops|WARNING:|hung task|segfault", r), "the kernel has no complaint", r[-900:])
c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
