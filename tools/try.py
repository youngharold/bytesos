# Runs in the builder, see try.sh: a virtual computer, and a page with its screen
import http.server, ipaddress, json, os, socket, subprocess, tempfile, threading, time
d = tempfile.mkdtemp(); lock = threading.Lock(); on = None; page = lambda: open("/tools/try.html", "rb").read()

class Machine:
    def __init__(self, stick):
        a = f"qemu-system-x86_64 -name old -machine q35 -smp 2 -m {os.environ['MEMORY']} -rtc base={time.strftime('%Y-%m-%dT%H:%M:%S', time.gmtime(time.time() + int(os.environ.get('EAST') or 0)))} -display none -vga std -nic user,model=e1000e,restrict={'off' if os.environ['ONLINE'] else 'on'} -device qemu-xhci -device usb-kbd -device usb-mouse".split()
        a += ["-accel", "kvm", "-cpu", "host"] if os.access("/dev/kvm", os.W_OK) else ["-accel", "tcg,thread=multi", "-cpu", "Nehalem"]
        a += "-drive if=none,id=d,format=raw,file=/disk.img -device ide-hd,drive=d,bootindex=2".split()
        if stick:                                # what is written to the stick is forgotten
            a += "-drive if=none,id=s,format=raw,file=/stick.img,snapshot=on -device usb-storage,drive=s,bootindex=1,removable=on".split()
        if os.path.exists("/usb.img"): a += "-drive if=none,id=u,format=raw,file=/usb.img -device usb-storage,drive=u,removable=on".split()
        if os.path.exists(f"{d}/q"): os.remove(f"{d}/q")
        self.stick, self.q = stick, subprocess.Popen(a + ["-qmp", f"unix:{d}/q,server,nowait"])
        self.s = None
        try: self.link(20)
        except BaseException: self.off(); raise    # else it goes on and holds the disk
    def link(self, most):
        end = time.time() + most
        while True:
            self.s = socket.socket(socket.AF_UNIX); self.s.settimeout(10)
            try:
                self.s.connect(f"{d}/q"); self.f = self.s.makefile("r"); self.f.readline(); self.say("qmp_capabilities"); return
            except OSError:
                self.s.close(); self.s = None
                if time.time() > end or self.q.poll() is not None: raise
                time.sleep(0.1)
    def do(self, what, **how):
        if self.s is None: self.link(2)
        try: return self.say(what, **how)
        except OSError: self.s.close(); self.s = None; raise    # a late answer must not be taken for the next one
    def say(self, what, **how):
        self.s.sendall(json.dumps({"execute": what, "arguments": how}).encode() + b"\n")
        while True:
            l = self.f.readline()
            if not l: raise OSError("it is off")
            a = json.loads(l)
            if "error" in a: raise ValueError(a["error"]["desc"])
            if "return" in a: return a["return"]
    def picture(self):
        self.do("screendump", filename=f"{d}/p.png", format="png"); return open(f"{d}/p.png", "rb").read()
    def off(self):
        self.q.kill(); self.q.wait()
        if self.s: self.s.close()

def runs(): return on is not None and on.q.poll() is None
def switch(to):
    global on
    if on is not None: on.off()
    on = None; on = Machine(to == "stick") if to != "off" else None

def ours(host):                                  # a name of somebody else that leads here does not count
    h = host.rsplit(":", 1)[0].strip("[]").lower()
    if h == "localhost" or h.endswith(".local"): return True
    try: ipaddress.ip_address(h); return True
    except ValueError: return False

class Page(http.server.BaseHTTPRequestHandler):
    timeout = 20
    def log_message(self, *a): pass
    def give(self, code, kind="text/plain", body=b""):
        self.send_response(code); self.send_header("Content-Type", kind); self.send_header("Content-Length", str(len(body))); self.send_header("Cache-Control", "no-store"); self.send_header("X-Frame-Options", "DENY"); self.end_headers(); self.wfile.write(body)
    def do_GET(self):
        if not ours(self.headers.get("Host", "")): return self.give(403)
        if self.path == "/": return self.give(200, "text/html; charset=utf-8", page())
        if self.path.split("?")[0] != "/screen": return self.give(404)
        with lock:
            try: p = on.picture() if runs() else None
            except (OSError, ValueError): p = None
        self.give(200, "image/png", p) if p else self.give(204)
    def do_POST(self):                           # the header keeps the pages of others out
        n = int(self.headers.get("Content-Length") or 0)
        if self.headers.get("X-Try") != "1" or not ours(self.headers.get("Host", "")) or not 0 < n <= 1 << 16: return self.give(403)
        try: j = json.loads(self.rfile.read(n))
        except ValueError: return self.give(400)
        with lock:
            try:
                if self.path == "/switch" and j in ("stick", "disk", "off"): switch(j)
                elif self.path == "/events" and isinstance(j, list) and len(j) <= 200:
                    if runs(): on.do("input-send-event", events=j)
                else: return self.give(404)
            except (OSError, ValueError) as e: return self.give(409, body=str(e).encode())
        self.give(204)

switch("stick")
http.server.ThreadingHTTPServer(("", 4180), Page).serve_forever()
