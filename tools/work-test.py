# Runs in the builder, see work-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
import urllib.request, urllib.error
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
c = Computer(sys.argv[1]); c.on(True); r = c.report(); c.meet(); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD")
r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0, r
r = c.reach("work"); want(r[0] == 1 and ("403" in r[2] or "404" in r[2]), "no programs before BytesOS is installed", r); time.sleep(1); c.off()
c.on(False); r = c.report(); me = r["model"][:8]; do = lambda *a, **k: c.home("-on", me, *a, **k)
def job(name, *run, mb=64, percent=50, again=False, files=None, program="worker"):
    f = f"{w}/{name.strip('./')}.json"; json.dump({"files": files or {"worker": "/w/build/plug/worker"}, "run": [program, *run], "memory_mb": mb, "percent": percent, "again": again}, open(f, "w"))
    try: return do("work", name, f)
    except subprocess.TimeoutExpired: return 124, "", "no answer in 90 seconds"
def state(name, until=lambda w: True, most=20):
    end = time.time() + most
    while True:
        r = do("work", name)
        if until(r[1]) or time.time() > end: return r[1]
        time.sleep(0.5)
r = job("good", "serve", again=True); want("it works" in r[2], "a program with its file arrives and starts", r)
if "it works" not in r[2]:
    say(r, "the last lines of the computer:", do("log")[1][-2500:]); say(open(c.log, errors="replace").read()[-1500:]); c.off(); os._exit(1)
r = state("good", lambda s: "listens" in s); want("works and listens" in r and "I listen" in r, "it listens in its folder", r)
p = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "-on", me, "open", "good", "127.0.0.1:8091"], stderr=subprocess.PIPE); p.stderr.readline()
def web(path, data=None, **h):
    try: return urllib.request.urlopen(urllib.request.Request("http://127.0.0.1:8091" + path, data, h), timeout=20).read()
    except urllib.error.HTTPError as e: return e.code
b = os.urandom(300000); want(web("/echo", b) == b, "home speaks to it through a port of its own")
t = time.time(); f = urllib.request.urlopen("http://127.0.0.1:8091/slow", timeout=20); f.readline(); first = time.time() - t; f.read(); want(first < time.time() - t - 0.9, "an answer comes piece by piece", first)
want(web("/echo", **{"Sec-Fetch-Site": "cross-site"}) == 403, "nor can a picture on a web page"); want(web("/echo", b"x", Origin="http://evil.example") == 403 and web("/echo", b"x", Host="evil.example") == 403, "a web page cannot use that port")
r = job("thief", "thief", program="worker"); r = state("thief", lambda s: "the thief is done" in s)
out = [l for l in r.splitlines() if l.startswith("OPEN")]; want("the thief is done" in r and not out, f"{r.count('shut ')} ways out are shut", out or r)
say("     " + next((l for l in r.splitlines() if l.startswith("its world")), "?"))
job("back", "old-way"); r = state("back", lambda s: "ended" in s); want("bad system call" in r and "OPEN" not in r, "the way of 32-bit programs is shut", r)
job("hungry", "hungry"); r = state("hungry", lambda s: "ended" in s, 40); want("wanted more than 64 MB" in r, "one that wants all of the memory is stopped", r)
job("many", "many", mb=300); r = state("many", lambda s: "children" in s, 40); n = int((re.findall(r"children: (\d+)", r) or [9999])[0]); want(0 < n < 256, f"one with thousands of children gets {n}", r)
want(do("report")[0] == 0, "the computer still answers"); do("end", "many")
job("loop", "loop", percent=10); time.sleep(3); a = state("loop"); t = time.time(); time.sleep(6); z = state("loop"); s = lambda x: float(re.findall(r"([\d.]+) s of", x)[0]); share = (s(z) - s(a)) / (time.time() - t) / 2
want(0.02 < share < 0.16, f"one that never rests gets {100 * share:.0f} of 10 percent", (a, z)); do("end", "loop")
job("trick", "trick"); state("trick", lambda s: "link is there" in s); r = do("work", "trick")
q = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "-on", me, "open", "trick", "127.0.0.1:8092"], stderr=subprocess.PIPE); q.stderr.readline()
try: x = urllib.request.urlopen("http://127.0.0.1:8092/", timeout=10).read()
except urllib.error.HTTPError as e: x = (e.code, e.read())
want(x[0] == 502 and b"does not listen" in x[1], "a link in place of the socket leads nowhere", x); q.kill()
for name, says, r in (("a name that leads elsewhere", "a name has small letters", job("../x", "serve")), ("a file that leads elsewhere", "a file that cannot be", job("a1", "serve", files={"../worker": "/w/build/plug/worker", "worker": "/w/build/plug/worker"})),
        ("a program that was not sent", "not one of the files", job("a2", "serve", program="sh")), ("more memory than there is", "to give", job("a3", "serve", mb=100000)), ("the same name twice", "already", job("good", "serve")),
        ("a file that is no program", "could not be locked in: exec format error", job("a4", "serve", files={"worker": "/etc/passwd"}))): want(r[0] == 1 and says in r[2], f"refused: {name}", r)
want(do("report")[0] == 0, "the computer still answers")
job("deep", "deep", again=True); time.sleep(5); r = state("deep", lambda s: "started" in s); n = int((re.findall(r"folders: (\d+)", r) or [9999])[-1]); want("started" in r and n < 20, f"one that fills its folder gets {n} and begins again", r); want("ended" in do("end", "deep")[1], "deep ends")
r = job("parts", "sleep"); want(r[0] == 0 and do("end", "parts")[0] == 0 and do("work", "parts")[0] == 1, "a job can be called parts", r)
r = job("big1", "sleep", mb=400), job("big2", "sleep", mb=400); want(r[0][0] == 0 and r[1][0] == 1 and "to give" in r[1][2], "memory is promised once", r); do("end", "big1")
r = do("work"); want(all(n in r[1] for n in ("good", "thief", "hungry", "trick")), "home sees all of them", r)
for n in ("good", "thief", "hungry", "trick", "back"): r = do("end", n); want("it has ended" in r[1], f"{n} ends", r)
r = do("work"); want(r[0] == 0 and r[1] == "", "nothing is left", r); r = json.loads(do("report")[1]); want(r["disks_locked"], "all disks are locked")
r = do("log")[1]; want(not re.search(r"BUG:|Oops|WARNING:|hung task|segfault", r), "the kernel has no complaint", r[-900:])
p.kill(); c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
