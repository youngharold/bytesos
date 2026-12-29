# To look at the screen of a virtual computer, and to use its keyboard and its mouse
from computers import *

# Tablets whose screen is built in on its side. The kernel knows them by their names, and
# turns its letters by so many quarters clockwise
tablets = {"right": ("T101HA", 1), "left": ("T100HAN", 3), "tall": ("No tablet that anybody knows", 0)}
turns = {k: t[1] for k, t in tablets.items()}
def held(w, h, p, turn):                                          # the picture as whoever holds it right sees it
    if not turn: return w, h, p
    if turn == 2: return w, h, b"".join(p[i:i + 3] for i in range(len(p) - 3, -1, -3))
    rows = [p[y * w * 3:(y + 1) * w * 3] for y in range(h)]
    pick = lambda x: b"".join(r[x * 3:x * 3 + 3] for r in (rows if turn == 1 else rows[::-1]))
    return h, w, b"".join(map(pick, range(w - 1, -1, -1) if turn == 1 else range(w)))

class Seen:
    def __init__(self, c, kind):
        self.c, self.kind = c, kind; c.monitor = True; self.turn = turns.get(kind, 0)
        if kind != "old": c.extra = ["-device", "usb-mouse"]      # the old one has a mouse with a round plug
    def tell(self, *lines, pause=0.03):
        while not os.path.exists(f"{self.c.d}/monitor"): time.sleep(0.2)
        u = socket.socket(socket.AF_UNIX); u.connect(f"{self.c.d}/monitor")
        for l in lines: u.sendall(l.encode() + b"\n"); time.sleep(pause)
        time.sleep(0.1); u.close()
    def shot(self, name):
        f = f"/shots/{self.kind}-{name}.ppm"
        if os.path.exists(f): os.remove(f)
        self.tell(f"screendump {f}"); n = -1
        while n < 0 or os.path.getsize(f) != n: n = os.path.getsize(f) if os.path.exists(f) else -1; time.sleep(0.3)
        b = open(f, "rb").read(); m = re.match(rb"P6\s+(\d+) (\d+)\s+255\s", b); p = held(int(m[1]), int(m[2]), b[m.end():], self.turn); self.wide = p[0]
        if self.turn: open(f, "wb").write(b"P6\n%d %d\n255\n" % p[:2] + p[2])
        return p
    def colours(self, p):                                         # the start screen has soft letters. A page of text has only a few colours
        return len({p[2][i:i + 3] for i in range(0, len(p[2]), 3)})
    def until(self, ok, name, most=40):
        t = time.time()
        while True:
            p = self.shot(name)
            if ok(p) or time.time() > t + most: return p
            time.sleep(1)
    def keys(self, text):
        names = {" ": "spc", "?": "shift-slash", ".": "dot", "\n": "ret", "\b": "backspace", "\x1b": "esc", ":": "shift-semicolon", "/": "slash", "-": "minus"}
        self.tell(*["sendkey " + names.get(k, "shift-" + k.lower() if k.isupper() else k) for k in text], pause=0.15)
    def mouse(self, x, y):                                        # slow moves all go equally far, see far() in start/glass.go
        step = (10 * max(self.wide, 800) + 1300) // 2600
        self.tell(*["mouse_move -120 -120"] * 25, *["mouse_move 5 0"] * (x // step), *["mouse_move 0 5"] * (y // step), pause=0.05)
    def press(self, x, y): self.mouse(x, y); self.tell("mouse_button 1", "mouse_button 0", pause=0.2)
    def ended(self, most=20):
        try: self.c.q.wait(most); return True
        except subprocess.TimeoutExpired: return False

class Finger:                                    # on the screen of a computer that has not been switched on yet
    def __init__(self, c):
        self.c, self.turn = c, turns.get(c.kind, 0); c.extra = ["-device", "virtio-multitouch-pci", "-qmp", f"unix:{c.d}/qmp,server,nowait"]
        if c.kind in tablets: c.extra += ["-global", "VGA.xres=800", "-global", "VGA.yres=1280", "-smbios", "type=1,manufacturer=ASUSTeK COMPUTER INC.,product=" + tablets[c.kind][0]]
    def qmp(self, *all):
        u = socket.socket(socket.AF_UNIX); u.connect(f"{self.c.d}/qmp"); f = u.makefile("rw")
        f.readline()
        for x in ({"execute": "qmp_capabilities"}, *all):
            f.write(json.dumps(x) + "\n"); f.flush()
            while True:
                a = json.loads(f.readline())
                if "event" not in a: break
            assert "error" not in a, a
            time.sleep(0.15)
        u.close()
    def mtt(self, kind, slot, axis="x", value=0): return {"type": "mtt", "data": {"type": kind, "slot": slot, "tracking-id": -1 if kind == "end" else slot + 5, "axis": axis, "value": value}}
    def send(self, *ev): return {"execute": "input-send-event", "arguments": {"events": list(ev)}}
    def at(self, slot, x, y):                    # of the picture, as somebody sees it
        x, y = ((x, y), (1 - y, x), (1 - x, 1 - y), (y, 1 - x))[self.turn]
        return (self.mtt("begin", slot), self.mtt("data", slot, "x", int(x * 32767)), self.mtt("data", slot, "y", int(y * 32767)))
    def tap(self, x, y): self.qmp(self.send(*self.at(0, x, y)), self.send(self.mtt("end", 0)))

def bar(p):                                      # how far the bar of the program is, or None
    near = lambda i, k: all(abs(a - b) < 14 for a, b in zip(p[2][i:i + 3], k)); w, h = p[0], p[1]
    for y in range(h // 8, h, 3):
        row = [2 if near(i, (167, 139, 250)) else 1 if near(i, (38, 38, 47)) else 0 for i in range(y * w * 3, (y + 1) * w * 3, 3)]
        a = next((x for x in range(w) if row[x] == 2), None)
        if a is None: continue
        b = a
        while b < w and row[b] == 2: b += 1
        d = b = b + (b < w and row[b] == 0)               # one point there is a mixture
        while d < w and row[d] == 1: d += 1
        if d - a > w // 4 and all(r in (1, 2) for r in row[b:d]) and (d - b > 20 or b - a > w // 4 and y > h // 8): return (b - a) / (d - a)
