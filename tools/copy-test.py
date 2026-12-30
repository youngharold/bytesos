# See setup-test.sh: the phone puts BytesOS on a computer with nobody's help and is a drive no more.
# The computer goes on alone, and nobody touches it. Then the phone finds it in the house, switches it
# off and calls it awake.
# With AIR it has no cable but a simulated radio, and gets the Wi-Fi from the phone.
import sys, os, hashlib; sys.path.insert(0, "/w/tools"); air = os.environ.get("AIR")
if air: from radios import *
else: from computers import *
kind = sys.argv[1]; mind = os.path.exists("/mind/sums"); c = Computer(kind, memory=int(os.environ.get("MEMORY") or 2048), cpu="Nehalem") if mind else Computer(kind, memory=1500); c.monitor = True; hears = kind == "old" and not air
if air: c.air, c.wired = True, False
right = "the right password" if air == "right" else "the wrong password"; key = hashlib.pbkdf2_hmac("sha1", right.encode(), b"our test network", 4096, 32).hex()
c.nic = "rtl8139" if hears else "e1000e"          # that one of the new ones cannot listen while it is off
fails = 0
def ok(good, *text):
    global fails; fails += not good; say("ok  " if good else "FAIL", *text); return good
def house():                                       # the phone looks only where it has an address of the house
    a = lambda what, ip: fcntl.ioctl(s, what, struct.pack("16sH2x4s8x", c.lan.encode(), socket.AF_INET, socket.inet_aton(ip))); a(0x8916, "192.168.77.1"); a(0x891C, "255.255.255.0")
c.on(True); house(); r = c.report(200); say("ok   it has started after", f"{time.time() - c.at:.0f} s")
disk = next(d["name"] for d in r["disks"] if d["gb"] == 3); first = [d["id"] for d in r["disks"]]
ok([d["name"] for d in r["disks"] if d.get("fits")], "it says which disks are good for BytesOS:", [d["name"] for d in r["disks"] if d.get("fits")])
home = c.home("name")[1]; obeys = "" if os.environ.get("ALONE") else home
begin = lambda: subprocess.Popen(["/w/build/plug/cable.test", "-test.run", "RealCopy", "-test.v", "-test.timeout", "35m"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True,
    env={**os.environ, "CARD": c.card, "DRIVE": f"{w}/image", "OBEYS": obeys, "WIFI": f"our test network\n{key}\n" if air else "", "MIND": "/mind" if mind else ""})
phone = begin()
def until(word):
    while l := phone.stdout.readline():
        if l.startswith(word): return l.split()
        if not l.startswith("==="): say("     phone:", l.rstrip())
    say(open(c.log, "rb").read()[-1500:].decode(errors="replace")); raise Exception(f"the phone ended before {word}")
def do(line, word): phone.stdin.write(line + "\n"); phone.stdin.flush(); return until(word)
def look(want, most):
    end = time.time() + most
    while True:
        got = do("look", "IT")
        if got[1] == want or time.time() > end: return got
        time.sleep(1)
def key(k):
    u = socket.socket(socket.AF_UNIX); u.connect(f"{c.d}/monitor"); u.sendall(f"sendkey {k}\n".encode()); time.sleep(0.3); u.close()
def shot(n):
    u = socket.socket(socket.AF_UNIX); u.connect(f"{c.d}/monitor"); u.sendall(f"screendump /shots/{n}.ppm\n".encode()); time.sleep(1); u.close()
lines = [" ".join(until("DISK")) for d in r["disks"] if d.get("fits")]
for l in lines: say("    ", l)
ok(all(f"ends with {'ERN1' if 'nvme' in l else 'ERS1'}" in l for l in lines), "each disk says how its number ends")
ok("ERS1" not in json.dumps(r) and "ERN1" not in json.dumps(r), "and that stands in no report")
got = do("copy " + disk, "COPIED"); name = got[1]; ok(got[-2:] == ["plug", "off"], *got)
if mind:                                           # what it has promised before the yes has to come true
    got = do("minded", "AI"); mind = got[1] == "true"; ok(got[2:] == ["yes"] * mind, "its AI, promised and there:", *got)
    want = c.memory >= 2000; ok(mind == want, f"with {c.memory} MB it {'goes along' if want else 'stays'}")
if air:
    got = do("joined", "WI-FI"); ok((got[1] == "joined") == (air == "right"), "its Wi-Fi:", *got)
    if air != "right": ok("password" in " ".join(got), "it says why"); say("NOT PASSED" if fails else "PASS"); phone.kill(); c.off(); sys.exit(fails > 0)
time.sleep(5); shot("made"); ok(c.q.poll() is None, "it waits as long as the phone is there")
got = look("here", 40); ok(got[1] == "here" and got[-1] == "not-yet", "it answers in the house already, and the phone does not take that for the proof:", *got)
size = os.path.getsize(c.log); t = time.time(); c.pull("cable", "drive"); time.sleep(9); shot("goes")
alone = None
while time.time() < t + 150 and not alone:         # a disk has another ID at each start
    m = re.findall(rb"REPORT (\{.*\})\r?\n", open(c.log, "rb").read()[size:]); time.sleep(0.5)
    alone = next((x for x in map(json.loads, m) if x.get("own_disk") and not set(d["id"] for d in x["disks"]) & set(first)), None)
if not ok(alone and alone["own_disk"] == disk, f"it has started again from its own disk, {time.time() - t:.0f} s after the phone has gone"): shot("stuck")
ok(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
got = look("here", 60); ok(got[1] == "here" and int(got[2]) > 4 and got[3] == "true" and got[-1] == "proof", f"the phone finds it in the house {time.time() - t:.0f} s after it was taken off:", *got); shot("alone")
if obeys:
    p = c.home("find"); ok(name[:10] in p[1] and "new here" in p[1], "home sees that there is a new one:", p[1])
    p = c.home("add", name[:10], "Kitchen laptop"); ok(p[0] == 0, *p)
    p = c.home("-on", "Kitchen", "log"); ok(p[0] == 0 and not re.search(r"BUG:|Oops|WARNING:|hung task|segfault", p[1]), "home works on it, and its kernel has no complaint"); say("     ", *[l for l in p[1].splitlines() if "plug: BytesOS is on" in l])
    if mind:                                       # from its own disk, and nobody has begun it
        end = time.time() + 200; p = ("", "")
        while time.time() < end and "works and listens" not in p[1]: p = c.home("-on", "Kitchen", "work"); time.sleep(3)
        ok("ai  works and listens" in p[1] and "kept on its disk" in p[1], f"its AI is awake {time.time() - t:.0f} s after the phone has gone:", p[1]); shot("mind")
    if mind:                                       # the phone may ask it as well
        look("here", 30); got = do("ask What computer is this? How much memory is there?", "ITS-AI"); ok(got[1:3] == ["true", "true"] and int(got[3]) > 1 and int(got[4]) > 2 and len(got) > 9, "the phone asks its AI, and sees how it reads and then each word:", *got)
    p = c.home("find"); ok("Kitchen laptop" in p[1] and "new here" not in p[1], "and knows it now:", p[1])
else:
    p = c.home("find"); ok(p[1] == "", "nobody else finds it", *p)
look("here", 30)                                   # a small program goes there without the cable, and once only
for n in range(2): got = do("give tip.star", "GIVEN"); ok(got[1] == "true" and "in the list of its programs" in " ".join(got), "it takes a small program from the phone:", *got)
key("p"); time.sleep(5); shot("program")
def athome(*do, want="", most=30):                 # a door takes a second to change its owner
    end = time.time() + most
    while True:
        p = c.home(*do)
        if p[0] == 0 and want in p[1] or time.time() > end: return p
        time.sleep(1)
if not obeys:                                      # the phone hands it over to the home of the house
    ok(look("here", 30)[-2] != "" and do("mine", "MINE")[1] == "true", "it obeys the phone so far"); got = do("home " + home, "GAVE"); ok(got[1] == "true", "the phone hands it over:", *got)
    p = athome("find", want="new here"); ok(name[:10] in p[1], "home sees that there is a new one:", p[1])
    p = athome("add", name[:10], "Kitchen laptop"); ok(p[0] == 0, *p); p = athome("-on", "Kitchen", "log"); ok(p[0] == 0 and not re.search(r"BUG:|Oops|WARNING:|hung task|segfault", p[1]), "home works on it", p[2])
    got = look("here", 30); ok(got[1] == "here" and do("mine", "MINE")[1] == "false", "the phone still sees it, and it obeys the phone no more:", *got)
got = do("off /off", "SAYS")
if not hears:
    ok(got[1:3] == ["false", "anyway"] and c.q.poll() is None, "it asks once more when only its button could start it again:", *got); got = do("off /off?anyway=yes", "SAYS")
ok(got[1] == "true", "the phone switches it off:", *got)
try: c.q.wait(40)
except subprocess.TimeoutExpired: pass
ok(c.q.poll() == 0, "and it is off"); got = look("off", 20); ok(got[1] == "off", "the phone says so:", *got); card = got[4].split(",")[0] if len(got) > 4 else ""
if hears:                                          # now this is its network card: it has only a cable
    tap = open("/dev/net/tun", "r+b", buffering=0); fcntl.ioctl(tap, 0x400454CA, struct.pack("16sH22x", c.lan.encode(), 0x1002)); os.set_blocking(tap.fileno(), False)
    time.sleep(3); call = b"\xff" * 6 + bytes.fromhex(card.replace(":", "")) * 16; to = set(); end, again = time.time() + 12, 0
    while time.time() < end and len(to) < 2:
        if time.time() > again: do("call", "CALLED"); again = time.time() + 4   # the phone does that every few seconds too, until it answers
        try: f = tap.read(2048)
        except OSError: f = None
        if f and call in f: to.add(f[:6].hex())
        time.sleep(0.01)
    tap.close(); ok("ffffffffffff" in to and "333300000001" in to, "its card hears its number on the cable:", to)
    c.on(False); house(); got = look("here", 120); ok(got[1] == "here", "it is awake again:", *got)
def record():
    phone.stdin.write("record\n"); phone.stdin.flush()
    while (l := phone.stdout.readline()) and not l.startswith("THAT"): say("     record:", l.strip())
    phone.kill(); c.off() if c.q.poll() is None else None
if not obeys and hears:                            # it has started again, so this is what its disk says
    p = athome("-on", "Kitchen", "phone-off"); ok(p[0] == 0, "home takes the right of the phone away:", *p); time.sleep(4)
    p = athome("-on", "Kitchen", "hello"); ok(p[0] == 0, "home works on it as before", p[2]); got = do("look", "IT"); ok(got[1] == "does-not-answer", "the phone finds it no more:", *got)
record()
if mind:                                           # once more: now BytesOS is on that disk already
    c.on(True); house(); c.report(200); phone = begin(); say("    ", *until("DISK sda" if disk == "sda" else "DISK"))
    got = do("copy " + disk, "COPIED"); ok(got[1] != name and got[-2:] == ["plug", "off"], *got)
    got = do("minded", "AI"); ok(got[1:] == ["true", "yes"], "its AI, also the second time:", *got); shot("twice"); record()
say("PASS" if not fails else "NOT PASSED"); sys.exit(fails > 0)
