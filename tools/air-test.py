# Runs in the builder, see setup-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from radios import *
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind, memory=1200); e = Seen(c, kind); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
c.air, c.wired = True, False; right = "the right password"
def log(): return open(c.log, "rb").read().decode(errors="replace")
def choose(password, name):                      # W, the first network of the list, its password
    e.until(nice, name); time.sleep(2); e.keys("w"); e.until(plain, name); time.sleep(8); e.shot(name + "-list"); e.keys("1\n"); time.sleep(1); e.keys(password); time.sleep(0.5); e.shot(name + "-password"); e.keys("\n")
def new():
    q = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "new"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT); q.stdin.write(b"yes\n"); q.stdin.flush(); return q
c.on("bare"); r = c.report(); want(any(n["kind"] == "Wi-Fi" for n in r["network"]) and not any(n["kind"] == "cable" for n in r["network"]), "a computer without any cable", r["network"])
choose("too short"[:5] + "\n" + "the wrong password", "wrong"); time.sleep(2); joins = e.shot("wrong-joins"); t = time.time(); p = e.until(lambda p: p[2] != joins[2], "wrong-why", 120)
want(plain(p) and p[2] != joins[2], f"a wrong password is noticed after {time.time() - t:.0f} s"); time.sleep(1); e.shot("wrong-why"); r = c.home("new", types="yes\n"); want(r[0] == 1, "with a wrong password it is in no network", r); e.keys("\n")
choose(right, "right"); end = time.time() + 60
while time.time() < end and not any(n.get("joined") for n in c.report(900)["network"]): time.sleep(1)
want(time.time() < end, "with the right one it joins"); time.sleep(3); e.shot("right-in"); e.keys("\n"); p = e.until(nice, "in"); time.sleep(4); e.shot("in")
want("our test network" not in log() and right not in log(), "the log has neither the name nor the password")
e.keys("h"); e.until(plain, "window"); time.sleep(3); e.shot("window"); q = new(); time.sleep(9); e.shot("code"); e.keys("yes\n"); x = q.communicate(timeout=120)[0].decode(); want(q.returncode == 0, "a home comes in through the air", x)
r = c.report(900); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); e.until(nice, "again"); time.sleep(3); e.keys("i"); e.until(plain, "which"); time.sleep(1)
e.keys(str(1 + [d["name"] for d in r["disks"]].index(disk["name"])) + "\n"); time.sleep(1); e.keys("\n"); time.sleep(1); e.keys("erase\n"); end = time.time() + 120
while time.time() < end and c.report(900).get("own_disk") != disk["name"]: time.sleep(1)
want(time.time() < end, "BytesOS is on its disk"); time.sleep(5); e.shot("done"); c.off(); c.on(False); c.report(); end = time.time() + 90; x = (1, "", "")
while time.time() < end and x[0]: x = c.home("new", types="yes\n"); time.sleep(1)
want(x[0] == 0, f"without the stick it is in the Wi-Fi by itself, and home finds it {time.time() - c.at:.0f} s after it was switched on", x); e.until(nice, "own"); time.sleep(2); e.shot("own")
b = open(f"{c.d}/sata", "rb").read(64 << 20); want(right.encode() not in b, "the password is not on the disk")
x = re.findall(r"BUG:|Oops|segfault|WARNING:.*|panic: .*", log()); want(not x, "the kernel has no complaint", x)
c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
