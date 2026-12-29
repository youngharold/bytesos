# Runs in the builder, see setup-test.sh. There is a Windows with troubles on the disk of
# this computer. Somebody at its keyboard lets BytesOS look at it, and asks an AI at home
# about it. What that one gets shows what was found.
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
import http.server
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:1500]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind); e = Seen(c, kind); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20
heard = []
class Home(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        heard.append(json.loads(self.rfile.read(int(self.headers["Content-Length"])))["messages"][0]["content"])
        a = json.dumps({"choices": [{"message": {"role": "assistant", "content": "ready"}, "finish_reason": "stop"}]}).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(a))); self.end_headers(); self.wfile.write(a)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", 8080), Home).serve_forever, daemon=True).start()
c.wired = False; c.extra = (getattr(c, "extra", None) or []) + ["-netdev", "user,id=l", "-device", ("e1000" if kind == "old" else "e1000e") + ",netdev=l"]

# The old one has it in the second part of its disk, the new one has it all over the disk
at = 0 if kind != "old" else 100 << 20; n = os.path.getsize("/w/build/windows/ill.img")
with open(f"{c.d}/sata", "wb") as f, open("/w/build/windows/ill.img", "rb") as i:
    f.truncate(3 << 30); f.seek(at); shutil.copyfileobj(i, f)
    if at: f.seek(446); f.write(b"".join(struct.pack("<B3xB3xII", 0, 7 if s > 2048 else 0x27, s, m) for s, m in ((2048, 65536), (at // 512, n // 512))) + bytes(32) + b"\x55\xaa")
was = sums(f"{c.d}/sata")

def until(ok, most=60):
    end = time.time() + most
    while time.time() < end and not ok(): time.sleep(0.5)
    return ok()
def page(name, most=40): e.until(plain, name, most); time.sleep(1.5); return e.shot(name)
def back(name): p = e.until(nice, name); want(nice(p), "the start screen is back"); time.sleep(3)
c.on("bare"); r = c.report(); want(r.get("windows"), "it sees that there is a Windows", r.get("disks")); e.until(nice, "start"); time.sleep(8); e.shot("start")
t = time.time(); e.keys("c"); page("check-1"); time.sleep(8); seen = []
for i in range(1, 9):
    p = e.shot(f"check-{i}")
    if nice(p): break
    seen.append(p[2]); e.keys("\n"); time.sleep(1.5)
want(1 < len(seen) < 6, f"it shows {len(seen)} pages about it", len(seen)); back("after")
e.keys("k"); page("which"); e.keys("5\n"); time.sleep(1); e.keys("http://10.0.2.2:8080/v1\n"); time.sleep(1); e.keys("large-one\n"); time.sleep(1); e.keys("\n"); want(until(lambda: heard), "an AI at home answers"); time.sleep(3); e.keys("\n"); back("chosen")
e.keys("s"); page("ask"); e.keys("what is wrong\n"); time.sleep(1.5); seen = [e.shot("send-1")[2]]
while len(seen) < 9:
    e.keys("\n"); time.sleep(1.5); p = e.shot(f"send-{len(seen) + 1}")[2]
    if p in seen: break
    seen.append(p)
for _ in range(len(seen) - 1): e.keys("\n"); time.sleep(1)
n = len(heard); e.keys("yes\n"); want(until(lambda: len(heard) > n), "and is asked about it"); got = " ".join(heard[-1].split())
for x in ("Windows 11 Pro 23H2, build 22631.4602", "a blue screen 2 times", "DRIVER_POWER_STATE_FAILURE", "a disk had to be asked again (14 times)", 'for everybody who uses it: "Updater", "Tray[2J"', "This version got its last update on November 11, 2025", "put to sleep", "The question: what is wrong"):
    want(x in got, f"it knows: {x}", heard[-1])
time.sleep(3); e.keys("\x1b"); back("end"); l = open(c.log, "rb").read().decode(errors="replace"); want(not re.search(r"BUG:|Oops|WARNING:|segfault", l), "the kernel has no complaint", l[-900:])
c.off(); want(sums(f"{c.d}/sata") == was and sums(f"{c.d}/nvme") == c.other, "its disks are as they were")
# And home asks for the same, over the cable to the phone
c.wired, c.extra = True, (["-device", "usb-mouse"] if kind != "old" else []); c.on(True); c.report(); c.meet(); r = c.reach("windows")
want(r[0] == 0 and "Windows 11 Pro 23H2, build 22631.4602" in r[1] and "14 times" in r[1] and '"Tray[2J"' in r[1], "home gets the same", r); say(r[1])
c.off(); want(sums(f"{c.d}/sata") == was and sums(f"{c.d}/nvme") == c.other, "and its disks are still as they were")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
