# Runs in the builder, see stick-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
c = Computer(sys.argv[1]); before = sums(f"{c.d}/sata")
c.on("stick"); r = c.report(); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); want(r["disks_locked"], "it starts from the stick, its disks are locked", r)
time.sleep(3); q = c.silent(b"BytesOS?", b"BytesOS? " + b"A" * 43); want(not q, "nobody else gets an answer", q)
r = c.home("new", key="thief"); want(r[0] and r[2].startswith("reach: 0 new computers"), "another home does not find it", r)
r = c.home("new", types="no\n"); want(r[0] and "stays a stranger" in r[2], "no means no", r)
r = c.home("new", types="yes\n"); code = re.findall(r"must show (\d{3} \d{3})", r[1]); want(r[0] == 0 and code, "its home finds it, both have a code", r)
me = r[1].split("? Type yes: ")[-1][:8]
r = c.home("-on", me, "report"); want(r[0] == 0 and r[1].startswith("{"), "home speaks to it by its name", r)
r = c.home("-on", me, "file", "/proc/cmdline"); want("plug.home=" in r[1], "it can read what the kernel knows", r)
r = c.home("-on", me, "install", disk["name"], f"{w}/image", types="no\n"); want(r[0] and "nothing was changed" in r[2] and sums(f"{c.d}/sata") == before, "without a yes nothing is installed", r)
r = c.home("-on", me, "install", disk["name"], f"{c.d}/plug.img", types=disk["name"] + "\n"); want(r[0] and "image of a stick" in r[2], "the image of a stick does not go on a disk", r)
r = c.home("-on", me, "install", disk["name"], f"{w}/image", types=disk["name"] + "\n"); want(r[0] == 0 and len(r[1]) == 43, "with one it is", r)
t = time.time(); r = (1, "")
while time.time() < t + 60 and r[1] != "BytesOS": time.sleep(1); r = c.home("-on", me, "hello")
want(r[1] == "BytesOS", f"it answers with its own key after {time.time() - t:.0f} s", r)
time.sleep(1); c.off(); c.on(False); r = c.report(); want(r.get("own_disk") == disk["name"], "without the stick it starts from its own disk", r)
r = c.home("-on", me, "hello"); want(r[1] == "BytesOS", "and its home is there", r)
r = c.home("-on", me, "log")[1]; want(not re.search(r"BUG:|Oops|WARNING:|hung task|segfault", r), "the kernel has no complaint", r[-900:])
c.off(); c.on("stick"); r = c.report(); time.sleep(3); r = c.home("new", types="yes\n"); want(r[0] == 0, "with the stick it starts from the stick again", r)
me2 = r[1].split("? Type yes: ")[-1][:8]; r = c.home("-on", me2, "file", "/proc/cmdline"); want("plug.home=" in r[1], "and not from the disk that has the same number", r)
r = c.home("-on", me, "hello", wait=30)
c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
