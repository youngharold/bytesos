# Runs in the builder, see setup-test.sh. This computer has a way into a pretended
# internet: QEMU's own router, behind it a name server, a clock and two companies,
# which all run here.
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
import http.server, ssl
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind); e = Seen(c, kind); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20

# The companies: one at home without a key, and one that says it is openrouter.ai
heard = []
class Company(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        b = json.loads(self.rfile.read(int(self.headers["Content-Length"]))); heard.append((self.server.name, self.path, dict(self.headers), b))
        a = "ready" if "test of the connection" in b["messages"][0]["content"] else "The fan is full of dust. \x1b[2J**Clean** it \u2013 first switch it off. " + "Then look at the disk, which is old. " * 60
        a = json.dumps({"choices": [{"message": {"role": "assistant", "content": a}, "finish_reason": "stop"}]}).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(a))); self.end_headers(); self.wfile.write(a)
    def log_message(self, *a): pass
def company(name, port, wrap=None):
    s = http.server.ThreadingHTTPServer(("127.0.0.1", port), Company); s.name = name
    if wrap: s.socket = wrap.wrap_socket(s.socket, server_side=True)
    threading.Thread(target=s.serve_forever, daemon=True).start()
os.chdir(w); ssl_ = lambda *a: run("openssl", *a)
ssl_("req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", "ca.key", "-out", "ca.pem", "-days", "3000", "-subj", "/CN=Test")
ssl_("req", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:P-256", "-nodes", "-keyout", "it.key", "-out", "it.csr", "-subj", "/CN=openrouter.ai")
open("it.ext", "w").write("subjectAltName=DNS:openrouter.ai\n"); ssl_("x509", "-req", "-in", "it.csr", "-CA", "ca.pem", "-CAkey", "ca.key", "-CAcreateserial", "-days", "2000", "-extfile", "it.ext", "-out", "it.pem")
x = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); x.load_cert_chain("it.pem", "it.key"); company("home", 8080); company("openrouter", 443, x)

asked, clocks = [], []
def names():                                     # every name is this computer
    u = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); u.bind(("127.0.0.1", 53))
    while True:
        q, who = u.recvfrom(1500); n, i = [], 12
        while q[i]: n.append(q[i + 1:i + 1 + q[i]].decode()); i += 1 + q[i]
        t = struct.unpack(">H", q[i + 1:i + 3])[0]; asked.append((".".join(n), t)); a = q[12:i + 5]
        u.sendto(q[:2] + b"\x81\x80" + struct.pack(">4H", 1, t == 1, 0, 0) + a + (b"\xc0\x0c\0\1\0\1\0\0\0\x3c\0\4\x0a\0\2\2" if t == 1 else b""), who)
def clock():
    u = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); u.bind(("127.0.0.1", 123))
    while True:
        q, who = u.recvfrom(1500); t = time.time() + 2208988800; clocks.append(who); f = struct.pack(">II", int(t), int(t % 1 * 2**32)); u.sendto(b"\x24\x02\0\0" + bytes(12) + f + q[40:48] + f + f, who)
open("/etc/resolv.conf", "w").write("nameserver 127.0.0.1\n"); [threading.Thread(target=f, daemon=True).start() for f in (names, clock)]

# Its drive knows the authority of this test as well
os.makedirs("more/etc/ssl/certs"); open("more/etc/ssl/certs/ca-certificates.crt", "w").write(open("/etc/ssl/certs/ca-certificates.crt").read() + open("ca.pem").read())
open("test.cpio", "wb").write(subprocess.run("find . -mindepth 1 | cpio -o -H newc -R 0:0 --quiet", shell=True, cwd="more", check=True, capture_output=True).stdout)
def knows(f): run("mcopy", "-o", "-i", f"{f}@@1M", "test.cpio", "::/wifi.cpio")     # what the start menu takes along beside the system
knows(f"{w}/plug.img")
c.wired = False; before = len(c.extra) if getattr(c, "extra", None) else 0; c.extra = (getattr(c, "extra", None) or []) + ["-netdev", "user,id=l", "-device", ("e1000" if kind == "old" else "e1000e") + ",netdev=l", "-object", f"filter-dump,id=f,netdev=l,file={c.d}/lan.pcap"]
if kind == "old": c.extra += ["-rtc", "base=2009-01-01T00:00:00"]      # its battery is empty
def sent():                                      # what the computer itself has sent with an address of the internet
    b, i, n = open(f"{c.d}/lan.pcap", "rb").read(), 24, []
    while i + 16 <= len(b):
        k = struct.unpack("<I", b[i + 8:i + 12])[0]; p = b[i + 16:i + 16 + k]; i += 16 + k
        if p[6:9] == b"\x52\x54\x00" and p[12:14] in (b"\x08\x00", b"\x08\x06"): n.append(p)
    return n
def until(ok, most=60):
    end = time.time() + most
    while time.time() < end and not ok(): time.sleep(0.5)
    return ok()
def page(name, most=40): p = e.until(plain, name, most); time.sleep(1.5); return e.shot(name)
def back(name): p = e.until(nice, name); want(nice(p), "the start screen is back"); time.sleep(3)
text = lambda n=-1: heard[n][3]["messages"][0]["content"]
def ask(question, first, last="yes\n"):           # S, and read all that would go
    n = len(heard); e.keys("s"); page(first + "-q"); e.keys(question + "\n"); time.sleep(1.5); seen = [e.shot(first + "-1")]
    for i in range(2, 9):
        e.keys("\n"); time.sleep(1.5); p = e.shot(f"{first}-{i}")
        if p[2] in [s[2] for s in seen]: break           # behind the last page it begins again
        seen.append(p)
    want(len(heard) == n and len(seen) > 1, f"it shows {len(seen)} pages, and nothing has gone out", heard[n:])
    for _ in range(len(seen) - 1): e.keys("\n"); time.sleep(1)
    e.keys(last); return n

c.on("bare"); r = c.report(); e.until(nice, "start"); time.sleep(8); want(not sent(), "by itself it does not speak to the internet at all", sent()[:2])
e.keys("k"); page("which"); e.keys("5\n"); time.sleep(1); e.shot("address"); e.keys("http://example.org/v1\n"); time.sleep(1); e.shot("not-safe"); want(not sent(), "an address without a lock is not asked")
e.keys("http://10.0.2.2:8080/v1\n"); time.sleep(1); e.shot("model"); e.keys("large-one\n"); time.sleep(1); e.shot("key"); e.keys("\n"); want(until(lambda: heard, 60), "one at home without a key gets a test question"); time.sleep(3); e.shot("works")
want(heard and heard[0][0] == "home" and heard[0][1] == "/v1/chat/completions" and "Authorization" not in heard[0][2] and heard[0][3]["model"] == "large-one" and "ready" in text(0), "in the right words", heard)
e.keys("\n"); back("chosen"); n = ask("why is it so slow", "home", "\x1b"); time.sleep(4); want(len(heard) == n, "after Esc nothing has gone out"); back("not-sent")
ask("why is it so slow", "again"); want(until(lambda: len(heard) > n), "after a yes it goes out"); time.sleep(4); e.shot("answer"); want("why is it so slow" in text() and "Memory" in text() and "Processor" in text(), "with what the computer says about itself", text())
said = text(); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); want("S1" not in said and "52:54" not in said.lower() and "10.0.2" not in said, "without numbers that only this computer has", said)
for i in range(8):
    e.keys("\n"); time.sleep(1.2); p = e.shot(f"answer-{i + 2}")
    if nice(p): break
want(nice(p), "the answer has some pages, and then the start screen comes back"); time.sleep(3)

# A company with a key, over a line that is locked
secret = "sk-or-v1-" + "0123456789abcdef" * 4; n = len(heard); e.keys("k"); page("which-2"); e.keys("1\n"); time.sleep(1); e.keys(secret + "\n"); ok = until(lambda: len(heard) > n, 90); time.sleep(3); e.shot("works-2")
want(ok and heard[-1][0] == "openrouter" and heard[-1][2].get("Authorization") == "Bearer " + secret and heard[-1][2]["Host"] == "openrouter.ai", "OpenRouter gets a test question, with the key", heard[n:] or (asked, clocks))
want(bool(clocks) == (kind == "old"), "it asks for the time only when its clock is wrong", clocks); want({a[0] for a in asked} == {"openrouter.ai"}, "it asks for one name only", asked); e.keys("\n"); back("chosen-2")

# With BytesOS on its disk it keeps the choice
e.keys("i"); page("disk"); e.keys(str(1 + [d["name"] for d in r["disks"]].index(disk["name"])) + "\n"); time.sleep(1); e.keys("\n"); time.sleep(1); e.keys("erase\n"); want(until(lambda: c.report(1800).get("own_disk") == disk["name"], 150), "BytesOS is on its disk"); time.sleep(6); back("done"); c.off()
want(secret.encode() in open(f"{c.d}/sata", "rb").read(200 << 20), "the key went along"); knows(f"{c.d}/sata"); c.on(False); r = c.report(); want(r.get("own_disk") == disk["name"], "it starts from it", r); back("own")
n = ask("what now", "disk", "short\n"); time.sleep(1.5); e.shot("disk-short")
for _ in range(4):
    e.keys("yes\n")
    if until(lambda: len(heard) > n, 25): break
want(len(heard) == n + 1 and "what now" in text() and "Memory" not in text() and heard[-1][2].get("Authorization") == "Bearer " + secret, "now it asks without the facts, with the same key", heard[n:]); time.sleep(3); e.shot("disk-answer"); e.keys("\x1b"); back("after")
c.off(); c.on("bare"); c.report(); e.until(nice, "guest"); time.sleep(12); want(not sent(), "a stick in the same computer does not use the choice on the disk", sent()[:2]); e.keys("s"); time.sleep(2); want(nice(e.shot("guest")), "and cannot ask with it"); c.off()
knows(f"{c.d}/sata"); c.on(False); c.report(); back("home-again"); want(until(sent, 30), "started from the disk it has its address again")
e.keys("k"); page("which-3"); e.keys("0\n"); time.sleep(3); e.shot("forgotten"); e.keys("\n"); back("none"); n = len(sent()); time.sleep(8); want(len(sent()) == n, "after 0 it does not speak to the internet any more", sent()[n:][:2])
log = subprocess.run(["grep", "-aoE", "the way out stays shut|BUG:|Oops|segfault|WARNING:.*|panic: .*", c.log], capture_output=True, text=True).stdout; want(not log, "the kernel has no complaint", log); c.off()
want(secret.encode() not in open(f"{c.d}/sata", "rb").read(), "and the key is not on the disk any more"); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
