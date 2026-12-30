# Runs in the builder, see wake-test.sh. The card of the new one cannot listen in QEMU
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind); listens = kind == "old"; c.nic = "rtl8139" if listens else "e1000e"; c.on(True); r = c.report(); c.meet(); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD")
r = c.reach("off"); want(r[0] != 0 and c.q.poll() is None, "a computer that is only visiting does not go off", r)
r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0, r
c.off(); c.on(False); r = c.report(); me = r["model"][:8]
r = c.home("-on", me, "hello"); want(r[1] == "BytesOS", "home reaches it", r)
r = c.home("wake", me); want("awake already" in r[1], "home does not call one that is awake", r)
r = c.home("off"); want(r[0] != 0 and c.q.poll() is None, "home has to say which one", r)
r = c.home("-on", me, "off")
if not listens: want(r[0] != 0 and "only its button" in r[2] and c.q.poll() is None, "it does not go off when nothing could wake it", r); r = c.home("-on", me, "off", "anyway")
want(r[0] == 0 and "It is off." in r[1] and ("reach wake" in r[1]) == listens, "home switches it off, and says who can start it again", r)
try: c.q.wait(40)
except subprocess.TimeoutExpired: pass
want(c.q.poll() == 0, "and it is off", c.q.poll()); said = open(c.log, errors="replace").read()
heard = [l for l in said.splitlines() if "while this computer is off" in l]; say("     " + " / ".join(heard)); want(heard and all(("eth0 listens" in l) == listens for l in heard), "its network card listens now" if listens else "its network card says that it cannot listen", said[-600:])
# Now this is its network card: it has no computer, only a cable
t = open("/dev/net/tun", "r+b", buffering=0); fcntl.ioctl(t, 0x400454CA, struct.pack("16sH22x", c.lan.encode(), 0x1002))
a = lambda what, ip: fcntl.ioctl(s, what, struct.pack("16sH2x4s8x", c.lan.encode(), socket.AF_INET, socket.inet_aton(ip))); a(0x8916, "192.0.2.1"); a(0x891C, "255.255.255.0")
call = b"\xff" * 6 + bytes.fromhex("525400123456") * 16; calls = {}; started = []
def listen():
    os.set_blocking(t.fileno(), False); end = time.time() + 60; first = None
    while time.time() < end and not (first and time.time() > first + 4):
        try: f = t.read(2048)
        except OSError: f = None
        if not f: time.sleep(0.02); continue
        if call in f: calls[f[:6].hex()] = calls.get(f[:6].hex(), 0) + 1; first = first or time.time()
    t.close()
    if first: started.append(time.time()); c.on(False)
l = threading.Thread(target=listen); l.start(); time.sleep(3)
r = c.home("wake", me, wait=240); l.join()
want(calls.get("ffffffffffff"), "its card hears its number on the cable, for everybody", calls); want("333300000001" in calls, "also without an old address", calls)
want(r[0] == 0 and "is awake." in r[1], f"home calls it and it comes, {time.time() - started[0]:.0f} s after it was heard" if started else "home calls it", r)
L = re.findall(r"\[ *[0-9.]+\].*", open(c.log, errors="replace").read()); K = [l for l in L if re.search(r"plug:|eth|Kernel command|Run /init|link", l)]
print("STATE", "runs" if c.q.poll() is None else c.q.poll(), len(L), "lines"); print("\n".join(l[:170] for l in (K[-45:] if bad else K[-12:])))
if bad: print("LAST", "\n".join(L[-6:])[:1500], "RAW", repr(open(c.log, "rb").read()[-500:]))
r = c.home("-on", me, "log")[1]; want(not re.search(r"BUG:|Oops|WARNING:|hung task|segfault", r), "the kernel has no complaint", r[-900:])
f = open(f"{c.d}/home.cards").read().split("\n"); want(len([x for x in f if x]) == 1, "home knows one card of it", f)
c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
