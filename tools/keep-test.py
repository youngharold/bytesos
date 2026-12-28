# Runs in the builder, see keep-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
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
r = do("end", "stays"); want("it has ended" in r[1], "it ends", r); time.sleep(1)
c.off(); c.on(False); c.report(); time.sleep(5); r = do("work"); want(r[0] == 0 and r[1] == "", "and it does not come back", r)
r = do("log")[1]; want(not re.search(r"BUG:|Oops|WARNING:|hung task|segfault", r), "the kernel has no complaint", r[-900:])
c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
