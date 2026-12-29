# Runs in the builder, see setup-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind = sys.argv[1]
c = Computer(kind, memory=600 if kind == "small" else 1024); e = Seen(c, kind); looks = kind != "small"   # the small one has only the page of text
plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
if kind != "secure": c.home("wifi-file", "our test network", f"{c.d}/wifi.cpio", types="the right password\n")   # it must not go onto the disk with the rest
before = sums(f"{c.d}/sata")
def lit(p, f=0.02): return sum(1 for i in range(0, len(p[2]), 300) if max(p[2][i:i + 3]) > 90) > len(p[2]) / 300 * f / 10

os.environ["TZ"] = "America/Chicago"
def clock(says): c.extra = ["-rtc", "base=" + time.strftime("%Y-%m-%dT%H:%M:%S", says)]
clock(time.gmtime(time.time() + 3 * 3600)); c.on("stick"); r = c.report(); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD")
if looks: p = e.until(nice, "start"); want(nice(p), "the start screen offers it")
time.sleep(3); e.shot("start"); e.keys("i"); p = e.until(lambda p: plain(p) and lit(p), "which"); want(plain(p) and lit(p), "I brings the question onto the page of text")
time.sleep(1); which = e.shot("which"); e.keys("i"); e.keys("o\n"); time.sleep(4)
p = e.shot("away"); want(not e.ended(1) and nice(p) == looks, "a strange answer changes nothing, and O in a question does not switch it off")
def go(word):
    time.sleep(1); e.keys("i"); e.until(plain, "which"); time.sleep(1); n = str(1 + [d["name"] for d in r["disks"]].index(disk["name"])); e.keys(n + "\n"); time.sleep(1); e.shot("name"); e.keys("Kitchen  laptop\n"); time.sleep(1); sure = e.shot("sure"); want(sure[2] != which[2] and plain(sure), "then it asks whether that disk may be erased")
    e.keys(word); time.sleep(1); e.shot("word"); e.keys("\n")
go("yes"); time.sleep(5); want(sums(f"{c.d}/sata") == before, "yes is not enough, nothing was written")
go("erase"); time.sleep(2); e.shot("busy"); t = time.time()
while time.time() < t + 180 and len(re.findall(rb'"changed_disk"', open(c.log, "rb").read())) == 0: time.sleep(1)
r = c.report(); want(r.get("own_disk") == disk["name"] and r["disks_locked"], f"BytesOS is on it after {time.time() - t:.0f} s, and all disks are locked", r)
want(len(r["disks"]) == 2, "the stick is no disk of this computer", r["disks"]); time.sleep(5); e.shot("done"); e.keys("r") if looks else e.keys("r"); time.sleep(4); c.off(); clock(time.gmtime(time.time() + 3 * 3600))
b = open(f"{c.d}/sata", "rb").read(64 << 20); want(b"set whose=" not in b and b"plug.home=" not in b.replace(b"plug.home=$", b""), "what only belongs on the stick is not on the disk")
c.on(False); r = c.report(); want(r.get("own_disk") == disk["name"], "without the stick it starts from its own disk", r)
if looks: e.until(nice, "own")
time.sleep(3); e.shot("own")
for _ in range(20):
    x = c.home("new", types="yes\n")
    if x[0] == 0: break
    time.sleep(2)
want(x[0] == 0, "the home whose name was on the stick gets to know it", x); me = x[1].split("? Type yes: ")[-1][:8]
log = lambda: open(c.log, "rb").read().decode(errors="replace")
end = time.time() + 15
while time.time() < end and "clock on the wall" not in log(): time.sleep(1)
want(re.search(r"clock on the wall is -(9h0m|8h59m).* written down: <nil>", log()), "home has said what time it is, and its own clock shows another one", log()[-600:])
c.off(); clock(time.gmtime(time.time() + 3 * 3600)); c.on(False); c.report(); end = time.time() + 40
while time.time() < end and c.home("-on", me, "hello")[1] != "BytesOS": time.sleep(1)
want(time.time() < end, "and still knows it after another start", c.home("find"))
if looks: want(nice(e.until(nice, "again")), "it shows the start screen again")
want(r.get("called") == "Kitchen laptop", "it has the name that somebody has typed", r.get("called"))
x = c.home("-on", me, "call", "Dad's  computer\x1b[2J"); want(x[0] == 0 and "Dad's computer[2J" in x[1], "home gives it another name", x)
x = c.home("-on", me := "dad's", "call", "Dad's computer"); y = c.home("find"); want(x[0] == 0 and "Dad's computer " in y[1], "and finds it by that", (x, y)); time.sleep(6); e.shot("named")
r = c.report(); want(r.get("called") == "Dad's computer", "its screen has heard the new name without a restart", r.get("called"))
c.off(); clock(time.gmtime(time.time() + 3 * 3600)); c.on(False); r = c.report(); want(r.get("called") == "Dad's computer", "it keeps the name", r.get("called"))
if looks: e.until(nice, "third")
time.sleep(3); e.shot("third"); end = time.time() + 40
while time.time() < end and c.home("-on", me, "hello")[1] != "BytesOS": time.sleep(1)
time.sleep(5); want("clock on the wall" not in log(), "it knows the time from its disk, and writes nothing again", log()[-600:])
c.home("-on", me, "report"); time.sleep(4); want("clock on the wall" not in log(), "also when home says it again", log()[-600:])
c.off(); clock(time.gmtime(1236143167)); c.on(False); c.report()   # the battery is empty: it is 2009 in there
if looks: e.until(nice, "empty")
time.sleep(3); e.shot("empty"); end = time.time() + 40
while time.time() < end and c.home("-on", me, "hello")[1] != "BytesOS": time.sleep(1)
c.home("-on", me, "report"); time.sleep(5); e.shot("told"); want(re.search(r"clock on the wall is 1\d{5}h.* written down: <nil>", log()), "with an empty battery it waits for home, and hears the time", log()[-600:])
time.sleep(3)
bad_words = subprocess.run(["grep", "-aoE", "BUG:|Oops|segfault|WARNING:.*", c.log], capture_output=True, text=True).stdout; want(not bad_words, "the kernel has no complaint", bad_words)
e.keys("o"); want(e.ended(), "O switches it off"); c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
