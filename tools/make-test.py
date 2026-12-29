# Runs in the builder, see setup-test.sh. Somebody wants a small program, and a stronger AI at
# home, which is pretended here, writes it. Its first tries are bad ones: a wrong word, one that
# eats all memory, and one that never ends.
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
import http.server
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
kind = sys.argv[1]; c = Computer(kind); e = Seen(c, kind); plain, nice = lambda p: e.colours(p) <= 20, lambda p: e.colours(p) > 20

good = '''# Counter
def start():
    return {"n": 1}

def show(s):
    return [title("Counter"), bar(s["n"] / 10), text("Press m for more, z for less"), grid(2, [("m", "more"), ("z", "less")])]

def tap(s, id, said):
    s["n"] += 1 if id == "more" else -1
'''
answers = ["Of course!\n```python\n" + good.replace("title(", "headline(") + "```", "```python\n" + good.replace('{"n": 1}', '{"n": len("a" * 400000000)}') + "```",
    "```python\n" + good.replace("def show(s):\n", "def show(s):\n    while True:\n        s = s\n") + "```", "Now it works:\n```python\n" + good + "```\nHave fun!",
    "```python\n" + good.replace("/ 10", "/ 5") + "```"]
heard = []
class Home(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        t = json.loads(self.rfile.read(int(self.headers["Content-Length"])))["messages"][0]["content"]; heard.append(t)
        a = json.dumps({"choices": [{"message": {"role": "assistant", "content": "ready" if "test of the connection" in t else answers.pop(0)}, "finish_reason": "stop"}]}).encode()
        self.send_response(200); self.send_header("Content-Type", "application/json"); self.send_header("Content-Length", str(len(a))); self.end_headers(); self.wfile.write(a)
    def log_message(self, *a): pass
threading.Thread(target=http.server.ThreadingHTTPServer(("127.0.0.1", 8080), Home).serve_forever, daemon=True).start()
c.wired = False; c.extra = (getattr(c, "extra", None) or []) + ["-netdev", "user,id=l", "-device", ("e1000" if kind == "old" else "e1000e") + ",netdev=l"]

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
def shows(part, name, what, most=60):
    p = e.until(lambda p: nice(p) and bar(p) is not None and abs(bar(p) - part) < 0.03, name, most); b = bar(p) if nice(p) else "a page of text"
    want(b not in (None, "a page of text") and abs(b - part) < 0.03, what, b)
def until(ok, most=60):
    end = time.time() + most
    while time.time() < end and not ok(): time.sleep(0.5)
    return ok()
def page(name, most=40): p = e.until(plain, name, most); time.sleep(1.5); return e.shot(name)
def back(name): p = e.until(nice, name); want(nice(p), "the start screen is there"); time.sleep(3)
def about():                                     # the three dots
    e.press(int(e.wide * 0.957), int(e.wide * 0.055)); time.sleep(2); e.keys("\n"); time.sleep(1)    # the first key only shows where it is

c.on("bare"); r = c.report(); e.until(nice, "start"); time.sleep(8); e.shot("start")
e.keys("p"); time.sleep(2); e.shot("programs"); e.keys("\n"); time.sleep(2); e.keys("a counter with a bar"); time.sleep(1); e.shot("words"); e.keys("\n")
want(plain(page("needs")), "it says that this takes a stronger AI"); e.keys("\n"); page("which"); e.keys("5\n"); time.sleep(1); e.keys("http://10.0.2.2:8080/v1\n"); time.sleep(1); e.keys("large-one\n"); time.sleep(1); e.keys("\n")
want(until(lambda: heard, 60), "one at home is chosen"); time.sleep(3); e.keys("\n"); time.sleep(2); page("may"); time.sleep(4)
want(len(heard) == 1, "nothing goes out before a yes", heard[1:]); e.keys("all\n"); time.sleep(1.5); e.shot("all-1"); e.keys("\n"); time.sleep(1.5); e.shot("all-2"); want(len(heard) == 1, "also not while somebody reads all of it"); e.keys("\x1b"); back("not-made")
want(len(heard) == 1, "after Esc nothing has gone out")
e.keys("p"); time.sleep(2); e.keys("\n"); time.sleep(2); e.keys("a counter with a bar\n"); page("may-2"); e.keys("yes\n")
want(until(lambda: len(heard) == 5, 400), "it asks four times", len(heard)); time.sleep(1)
need = ["a counter with a bar", "headline", "memory", "never ends"]
for i, n in enumerate(need): want(len(heard) > i + 1 and n in heard[i + 1] and "Starlark" in heard[i + 1], f"letter {i + 1} says what is needed: {n}", heard[i + 1][:600] if len(heard) > i + 1 else "")
want(not any(x in h for h in heard[1:] for x in ("Processor", "52:54", "10.0.2")), "and nothing about this computer")
shows(0.1, "made", "the fourth one works, and opens by itself", 120)
for k in "mmm": e.keys(k); time.sleep(1.5)
shows(0.4, "used", "its keys work")
time.sleep(1); e.keys("\x1b"); time.sleep(1); e.shot("list"); e.tell("sendkey down"); time.sleep(1); e.keys("\n"); shows(0.4, "again", "opened once more it is as it was")
about(); e.shot("about"); e.keys("\n"); time.sleep(2); e.keys("a longer bar"); time.sleep(1); e.shot("change"); e.keys("\n"); page("may-3"); e.keys("yes\n"); want(until(lambda: len(heard) == 6, 60) and "a longer bar" in heard[-1] and "# Counter" in heard[-1], "the AI gets the program and what should be different", heard[-1][:500])
shows(0.8, "changed", "it is another one now, and has not forgotten where it was", 90)
about(); e.tell("sendkey down"); time.sleep(1); e.keys("\n"); time.sleep(2); e.shot("anew"); e.keys("\n"); time.sleep(2); e.keys("\x1b"); shows(0.8, "not-anew", "an Enter too many wipes nothing")

# With BytesOS on the disk of this computer it stays
disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); e.keys("\x1b"); time.sleep(1); e.keys("\x1b"); time.sleep(1)
e.keys("i"); page("disk"); e.keys(str(1 + [d["name"] for d in r["disks"]].index(disk["name"])) + "\n"); time.sleep(1); e.keys("\n"); time.sleep(1); e.keys("erase\n"); want(until(lambda: c.report(1800).get("own_disk") == disk["name"], 150), "BytesOS is on its disk"); time.sleep(6); back("done"); c.off()
def first(): e.keys("p"); time.sleep(2); e.shot("list-2"); e.tell("sendkey down"); time.sleep(1); e.keys("\n")
c.on(False); r = c.report(); want(r.get("own_disk") == disk["name"], "it starts from it", r); back("own"); time.sleep(5); first(); shows(0.8, "kept", "the program came along, with what it remembers")
e.keys("m"); shows(1.0, "more", "one more"); time.sleep(10); c.off()
c.on(False); c.report(); back("own-2"); time.sleep(5); first(); shows(1.0, "power", "after a power cut it is still as it was")
want(all(d.get("locked") for d in c.report()["disks"]), "all disks are locked", c.report()["disks"])
want(b"# Counter" in open(f"{c.d}/sata", "rb").read(), "it lies on the disk"); about(); e.tell("sendkey down", "sendkey down", pause=0.5); time.sleep(1); e.shot("about-2"); e.keys("\n"); time.sleep(2); e.shot("away"); e.tell("sendkey left"); time.sleep(1); e.keys("\n"); time.sleep(8); e.shot("gone")
want(b"# Counter" not in open(f"{c.d}/sata", "rb").read(), "taken away, it is not on the disk any more")
logs = subprocess.run(["grep", "-ahoE", "BUG:|Oops|segfault|WARNING:.*|panic: .*", *[f"{c.d}/log{i}" for i in range(1, c.n + 1)]], capture_output=True, text=True).stdout; want(not logs, "the kernel has no complaint", logs); c.off()
want(len(heard) == 6, "nobody has asked the AI anything else", len(heard)); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
