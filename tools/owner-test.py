# Runs in the builder, see owner-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
c = Computer(sys.argv[1]); c.monitor = True; keep = 48 << 20
def install(key):
    r = c.report(); c.meet(key); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD")
    if key == "second":
        other = next(d for d in r["disks"] if d["kind"] == "NVMe SSD")["name"]; x = c.reach("install", other, f"{w}/image", key=key)
        want(x[0] and "already" in x[2] and sums(f"{c.d}/nvme") == c.other, "its second disk cannot get another owner", x)
    r = c.reach("install", disk["name"], f"{w}/image", key=key); assert r[0] == 0, r
def shelf():                                    # the names of the jobs on its disk
    with open(f"{c.d}/sata", "rb") as f:
        f.seek(keep + (1 << 20) + 2 * (384 << 20)); b = f.read(2 << 20)
    return [n for n in (b"first", b"thief") if b'"' + n + b'":{' in b]
c.on(True); install("home"); c.off()
c.on(False); me = c.report()["model"][:8]; old = lambda *a, **k: c.home("-on", me, *a, **k)
json.dump({"files": {"worker": "/w/build/plug/worker"}, "run": ["worker", "serve"], "memory_mb": 64, "percent": 50, "again": True, "keep": True}, open(f"{w}/job.json", "w"))
r = old("work", "first", f"{w}/job.json"); want("also after" in r[2], "the first home has a job on it", r); time.sleep(1); c.off()
want(shelf() == [b"first"], "it lies on its disk", shelf())
# A cable can be loose for a moment, and some computers want the drive gone
c.on(True); c.report(); time.sleep(2); c.pull("drive", "cable"); time.sleep(6)
r = old("hello", wait=30); want(r[0] != 0, "the first home stays outside also when the phone is gone", r); c.off()
# Somebody else starts it with a phone of their own. The first home knows its address
c.on(True); c.report(); time.sleep(4)
r = old("hello", wait=30); want(r[0] != 0, "while the other phone is there, the first home stays outside", r)
stop = []
def tries():                                    # it tries again and again to put something there
    while not stop:
        for a in ("work", "thief", f"{w}/job.json"), ("update", f"{w}/kernel", f"{w}/system"):
            try: r = old(*a, wait=30); got.append((a[0], r)) if r[0] == 0 else None
            except subprocess.TimeoutExpired: pass
got = []; x = __import__("threading").Thread(target=tries, daemon=True); x.start()
install("second"); t = time.time()
new = lambda *a, **k: c.home("-on", me, *a, key="second", **k)
while time.time() < t + 40 and new("hello", wait=30)[1] != "BytesOS": time.sleep(1)
r = new("hello"); want(r[1] == "BytesOS", f"the new home finds it at once, {time.time() - t:.0f} s after the installation", r)
r = new("work", "mine", f"{w}/job.json"); want("also after" not in r[2], "but nothing is kept before the next start", r)
time.sleep(5); stop.append(1); x.join(70)
want(not got, "and the first home could do nothing", got[:2])
c.off(); want(shelf() == [], "no job of the first one is on the disk", shelf())
c.on(False); c.report(); time.sleep(5); r = new("work"); want(r[0] == 0 and r[1] == "", "nothing runs after the next start", r)
r = new("work", "first", f"{w}/job.json"); want("also after" in r[2], "the new home can keep its own", r)
r = old("hello", wait=30); want(r[0] != 0, "the first home does not come in any more", r)
r = new("log")[1]; want(not re.search(r"BUG:|Oops|WARNING:|hung task|segfault", r), "the kernel has no complaint", r[-900:])
c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
