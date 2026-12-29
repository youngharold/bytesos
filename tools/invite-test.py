# Runs in the builder, see setup-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind); e = Seen(c, kind); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
before = sums(f"{c.d}/sata")
class New:                                       # somebody at another computer types: reach new
    def __init__(self, key):
        self.q = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/{key}", "new"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.STDOUT); self.said = b""; os.set_blocking(self.q.stdout.fileno(), False)
    def hears(self, what, most=60):
        end = time.time() + most
        while time.time() < end and not re.search(what, self.said) and self.q.poll() is None: self.said += self.q.stdout.read() or b""; time.sleep(0.2)
        self.said += self.q.stdout.read() or b""; return re.search(what, self.said)
    def says(self, what): self.q.stdin.write(what + b"\n"); self.q.stdin.flush()
    def ended(self): self.q.wait(200); self.said += self.q.stdout.read() or b""; return self.q.returncode, self.said.decode()
def window(name):                                # H, until the page of text asks
    p = e.until(nice, name); want(nice(p), "it shows the start screen"); time.sleep(2); e.keys("h"); p = e.until(plain, name); want(plain(p), "H opens the window for a home"); time.sleep(3); return e.shot(name)

c.on("bare"); r = c.report(); question = b"BytesOS? " + b"A" * 43
want(not c.silent(question, b"hello"), "an unnamed stick: it answers nobody by itself", c.silent(question))
open1 = window("window"); want(c.silent(question) != "", "but it answers in the window")
t = New("thief"); want(t.hears(rb"must show (\d{3} \d{3})"), "a stranger comes first", t.said); time.sleep(1.5); p = e.shot("stranger"); want(p[2] != open1[2], "the computer asks about it")
t.says(b"yes"); want(t.hears(rb"type yes at that computer"), "its yes alone is not enough", t.said); time.sleep(2); e.keys("no\n"); x = t.ended(); want(x[0] == 1 and "does not let us in" in x[1], "after a no it is outside", x)
time.sleep(2); t = New("thief"); x = t.ended(); want(x[0] == 1, "and it does not get a second try", x)
h = New("home"); a = h.hears(rb"must show (\d{3} \d{3})"); want(a, "then home comes", h.said); h.q.kill(); time.sleep(1); e.keys("\n"); time.sleep(1)
h = New("home"); b = h.hears(rb"must show (\d{3} \d{3})"); want(a and b and a[1] != b[1], "it was broken off, and home may begin again. An empty Enter is no answer", h.said); time.sleep(1.5); e.shot("home"); e.keys("yes\n"); time.sleep(1); h.says(b"yes"); x = h.ended(); want(x[0] == 0, "with a yes on both sides it is in", x); me = x[1].split("reach -on ")[0][-1:] and "qemu"
want(c.home("-on", me, "hello")[1] == "BytesOS" and c.home("-on", me, "report")[0] == 0, "it can look at the computer", c.home("-on", me, "hello"))
want(not c.silent(question), "and nobody else hears anything now"); p = e.until(nice, "in"); want(nice(p), "the start screen is back")
x = c.home("-on", me, "system", f"{w}/kernel", f"{w}/system", wait=120); want(x[0] == 0, "home starts another BytesOS in its memory", x); time.sleep(8); end = time.time() + 120
while time.time() < end and c.home("-on", me, "hello")[1] != "BytesOS": time.sleep(1)
want(time.time() < end and c.silent(question) == "", "home still reaches it, and nobody else")
c.off(); want(sums(f"{c.d}/sata") == before, "no disk was changed")

# Now without anybody else: BytesOS goes onto a disk, and a home comes later
c.on("bare"); r = c.report(); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); e.until(nice, "again"); time.sleep(2); e.keys("i"); e.until(plain, "which"); time.sleep(1)
e.keys(str(1 + [d["name"] for d in r["disks"]].index(disk["name"])) + "\n"); time.sleep(1); e.keys("\n"); time.sleep(1); e.keys("erase\n"); end = time.time() + 120
while time.time() < end and c.report().get("own_disk") != disk["name"]: time.sleep(1)
want(c.report().get("own_disk") == disk["name"], "BytesOS is on its disk"); time.sleep(6); e.shot("done"); c.off()
c.on(False); r = c.report(); want(r.get("own_disk") == disk["name"], "it starts from it", r); time.sleep(3)
want(not c.silent(question, b"hello") and c.home("-on", me, "hello")[0] == 1, "nobody reaches it, also not who was here before")
window("alone"); h = New("home"); want(h.hears(rb"must show (\d{3} \d{3})"), "home finds it in the window", h.said); h.says(b"yes"); h.hears(rb"type yes at that"); time.sleep(1); e.keys("yes\n"); x = h.ended(); want(x[0] == 0, "and is let in", x)
name = open(f"{c.d}/home.computers").read().split()[0]; want(c.home("-on", name, "hello")[1] == "BytesOS", "home reaches it at once", c.home("-on", name, "hello"))
c.off(); c.on(False); c.report(); end = time.time() + 40
while time.time() < end and c.home("-on", name, "hello")[1] != "BytesOS": time.sleep(1)
want(time.time() < end, "and after another start"); p = e.until(nice, "own"); time.sleep(2); e.keys("h"); time.sleep(2); p = e.shot("own"); want(nice(p) and not c.silent(question), "there is no window any more: it has a home")

# The stick once more: BytesOS goes onto the same disk again, and a new home comes without another start
c.off(); c.on("bare"); c.report(); p = e.until(nice, "third"); time.sleep(3); e.keys("i"); e.until(plain, "same"); time.sleep(1); e.shot("same"); old = open(f"{c.d}/home.computers").read()
e.keys("\n"); time.sleep(1); e.keys("erase\n"); time.sleep(20); want(nice(e.until(nice, "put")), "with BytesOS on a disk there is no choice, it goes there again"); window("anew"); os.remove(f"{c.d}/home.computers")
h = New("home"); want(h.hears(rb"must show (\d{3} \d{3})"), "without another start home may come in", h.said); h.says(b"yes"); h.hears(rb"type yes at that"); time.sleep(1); e.keys("yes\n"); x = h.ended(); want(x[0] == 0, "and it does", x)
now = open(f"{c.d}/home.computers").read(); want(now.split()[0] != name, "it is another installation", now); name = now.split()[0]; c.off(); c.on(False); c.report(); end = time.time() + 60
while time.time() < end and c.home("-on", name, "hello")[1] != "BytesOS": time.sleep(1)
want(time.time() < end, "home reaches it after another start as well")
log = subprocess.run(["grep", "-aoE", "BUG:|Oops|segfault|WARNING:.*|panic: .*", c.log], capture_output=True, text=True).stdout; want(not log, "the kernel has no complaint", log)
c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
