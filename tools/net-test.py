# Runs in the builder, see net-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from seen import *
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
# A house: a router of its own that knows nothing about us, one long cable, and home
router = subprocess.Popen(["bash", "-c", r"""set -e; mkdir -p /b; for a in ip udhcpd brctl; do ln -sf "$(command -v busybox)" /b/$a; done; export PATH=$PATH:/b
ip link add br0 type bridge; ip link set br0 up; ip addr add 192.0.2.9/24 dev br0
printf 'start 192.0.2.20\nend 192.0.2.30\nmax_leases 11\ninterface veth0\nsiaddr 192.0.2.1\noption subnet 255.255.255.0\noption router 192.0.2.1\noption dns 192.0.2.1\noption lease 600\nlease_file /tmp/leases\n' >/tmp/conf; touch /tmp/leases
unshare -n bash -c 'until ip link set veth0 up 2>/dev/null; do sleep 0.1; done; ip addr add 192.0.2.1/24 dev veth0; echo ready; exec udhcpd -f /tmp/conf' & r=$!   # like most routers it names itself as the one with the files, which it is not
ip link add lan0 type veth peer name veth0; sleep 0.5; ip link set veth0 netns $r; ip link set lan0 up; brctl addif br0 lan0; wait $r"""], stdout=open(f"{w}/router", "w"), stderr=subprocess.STDOUT)
for _ in range(50):
    if "ready" in open(f"{w}/router").read(): break
    time.sleep(0.2)
else: say("FAIL the router does not work:", open(f"{w}/router").read()); os._exit(1)
shutil.copy(f"{w}/image", f"{w}/net.img"); cfg = run("mtype", "-i", f"{w}/net.img@@1M", "::/net/grub.cfg").decode()
still = {"back-old": 1, "back-new": 2}.get(sys.argv[1], 0) # so many ways come to nothing
if still: cfg = re.sub(r"(linux /kernel .*)", r"\1 plug.hang=start", cfg)
if still > 1: cfg = cfg.replace("plug.way=2 ", "plug.way=2 plug.hang=ahci ")
open(f"{w}/net.cfg", "w").write(re.sub(r"(linux /kernel .*)", r"\1 plug.report=ttyS0 plug.prove", cfg)); run("mcopy", "-o", "-i", f"{w}/net.img@@1M", f"{w}/net.cfg", "::/net/grub.cfg"); run("mcopy", "-o", "-i", f"{w}/plug.img@@1M", f"{w}/net.cfg", "::/net/grub.cfg")
if not os.path.isdir("/shots"): os.mkdir("/shots")
def made(kind, memory=1024):   # two different start programs: iPXE, and that of UEFI itself
    c = Computer(kind, memory=memory); c.nic = c.plain = {"old": "rtl8139,mac=52:54:00:12:34:61"}.get(kind, "virtio-net-pci,mac=52:54:00:12:34:62,romfile=")
    e = Seen(c, kind); c.extra = [] if kind == "old" else ["-device", "virtio-rng-pci"]; return c, e
LAN = "br1" if sys.argv[1].startswith("direct-") else "br0"; run("/b/ip", "link", "add", "br1", "type", "bridge"); run("/b/ip", "link", "set", "br1", "up") # and one cable that goes nowhere else
def plugged(c, first): # onto the cable of the house
    c.nic = c.plain + (",bootindex=1" if first else ""); c.on(False); run("/b/brctl", "addif", LAN, c.lan); c.lan = LAN
def signal(c, on): # as when the computer at the other end of the cable is off
    u = socket.socket(socket.AF_UNIX); u.connect(f"{c.d}/monitor"); u.sendall(f"set_link l {'on' if on else 'off'}\n".encode()); time.sleep(0.5); u.close()
def installed(c, e, r, disk, name="", more=False): # at its own screen, as a person does it
    p = e.until(lambda p: e.colours(p) > 20, "start"); time.sleep(3); e.shot("start"); e.keys("i"); time.sleep(2); e.shot("which")
    e.keys(str(1 + [d["name"] for d in r["disks"]].index(disk["name"])) + "\n"); time.sleep(1); e.keys(name + "\n"); time.sleep(1); e.shot("sure"); e.keys("erase\n"); time.sleep(0.5); e.shot("busy"); t = time.time()
    while time.time() < t + 180 and b'"changed_disk"' not in open(c.log, "rb").read(): time.sleep(1)
    r = c.report(9999); time.sleep(2); e.shot("done"); want(r.get("own_disk") == disk["name"] and (more or r["disks_locked"]), f"it has fetched BytesOS and put it on its disk at its own screen, {time.time() - t:.0f} s", r)
def met(at, c): # the home whose name it was given gets to know it, and once more after an installation: then it has a key of its own
    for _ in range(10):
        x = at.home("new", types="yes\n")
        if x[0] == 0: break
        time.sleep(2)
    want(x[0] == 0, "it belongs to the home that it should", x); return x[1].split("? Type yes: ")[-1][:8]
def ends(c): # all is well at the end
    q = subprocess.run(["grep", "-aoE", "BUG:|Oops|segfault|WARNING:.*|hung task", c.log], capture_output=True, text=True).stdout; want(not q, "the kernel has no complaint", q)
    c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
sata = lambda r: next(d for d in r["disks"] if d["kind"] != "NVMe SSD")
what = sys.argv[1]; kind = what.removeprefix("next-").removeprefix("alone-").removeprefix("direct-").removeprefix("ai-").removeprefix("back-")
if what == kind:             # home starts it
    c, e = made(kind); before = sums(f"{c.d}/sata"); log = open(f"{w}/start", "w+"); said = lambda: open(f"{w}/start").read()
    home = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "start", f"{w}/net.img"], stdout=log, stderr=subprocess.STDOUT); time.sleep(1)
    plugged(c, True)
    try: r = c.report(240)
    except Exception as x: say("FAIL", str(x)[:900], "HOME:", said(), "ROUTER:", open(f"{w}/router").read()[-600:]); say("NOT PASSED"); os._exit(1)
    want(r["disks_locked"] and not r.get("own_disk"), f"it starts over its network cable, {time.time() - c.at:.0f} s, its disks are locked", r); disk = sata(r); time.sleep(3)
    say("     " + said().strip().replace("\n", "\n     ")); want(home.poll() is None and "It has everything" in said() and "reach new" in said(), "home knows that", said()); want(sums(f"{c.d}/sata") == before, "nothing on its disk is changed")
    q = c.silent(b"BytesOS?", b"BytesOS? " + b"A" * 43); want(not q, "nobody else gets an answer", q)
    r2 = c.home("new", key="thief"); want(r2[0] and r2[2].startswith("reach: 0 new computers"), "another home does not find it", r2)
    r2 = c.home("new", types="yes\n"); want(r2[0] == 0 and re.findall(r"must show (\d{3} \d{3})", r2[1]), "its home finds it, both have a code", r2); me = r2[1].split("? Type yes: ")[-1][:8]
    if kind == "old":
        r = c.home("-on", me, "install", disk["name"], f"{w}/image", types=disk["name"] + "\n"); want(r[0] == 0 and len(r[1]) == 43, "home installs BytesOS there", r); time.sleep(2)
    else: installed(c, e, r, disk); want("fetched BytesOS" in said(), "home knows that too", said())
    home.kill()
    c.off(); plugged(c, kind == "old"); r = c.report(200)   # UEFI tries its network for minutes
    want(r.get("own_disk") == disk["name"], ("it asks its network first, nobody answers, and " if kind == "old" else "") + "it starts from its own disk", r)
    if kind != "old": me = met(c, c)
    r = c.home("-on", me, "hello"); want(r[1] == "BytesOS", "and its home is there", r); ends(c)
elif what.startswith("back-"): # it stands still, somebody switches it off and on, and it goes another way
    c, e = made(kind); log = open(f"{w}/start", "w+"); said = lambda: open(f"{w}/start").read()
    home = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "start", f"{w}/net.img"], stdout=log, stderr=subprocess.STDOUT); time.sleep(1)
    def until(words, most):
        t = time.time()
        while time.time() < t + most and words not in said(): time.sleep(1)
        return words in said()
    def shows(): return b"disks_locked" in open(c.log, "rb").read()
    plugged(c, True); want(until("It has everything", 200), "it takes everything", said()); time.sleep(40); want(not shows(), "and stands still"); e.shot("still")
    for n in range(2, still + 2):
        words = {2: "in a careful way", 3: "with as little as possible"}[n]; c.off(); plugged(c, True); want(until(words, 200), f"switched off and on, it starts {words}", said())
        if n <= still: time.sleep(60); want(not shows(), "and stands still"); e.shot(f"still-{n}")
    r = c.report(300); want(r.get("way") == still + 1 and r["disks_locked"], f"there it starts, {time.time() - c.at:.0f} s", r); want(until("BytesOS runs there", 60), "it says so to its home", said()); time.sleep(3); e.shot("start")
    was = said(); c.off(); plugged(c, True); time.sleep(90); want(said() == was and not shows(), "at its next start it asks again, and nobody answers", said()[len(was):]); say("     " + was.strip().replace("\n", "\n     ")); home.kill(); ends(c)
elif what.startswith("ai-"): # home starts one from a stick with an AI, and that one starts the next. The AI comes along both times
    nice = lambda e: lambda p: e.colours(p) > 20
    def thinks(at, who, name, e, more="", most=400):
        end = time.time() + most; x = t = ""; t = time.time()
        while time.time() < end and not ("ai  works and listens" in x and more in x): x = at.home("-on", who, "work")[1]; time.sleep(2)
        want("ai  works and listens" in x and more in x, f"{name}, {time.time() - t:.0f} s", x); time.sleep(3); e.shot("thinks")
    def wakes(c, e, name): # nobody at home can see the jobs of a computer that is only visited. So look at its screen, and ask it something
        t = time.time(); e.keys("a"); time.sleep(3); e.shot("comes"); there = lambda: b"the list of wishes already" in open(c.log, "rb").read()
        while time.time() < t + 300 and not there(): time.sleep(5); e.keys("a")       # as soon as it is there, A opens the page for questions
        want(there(), f"{name}, {time.time() - t:.0f} s"); time.sleep(2); page = e.shot("asks"); e.keys("how much memory?\n"); time.sleep(4); now = e.shot("thinks"); end = time.time() + 240
        while time.time() < end: # until the picture stays as it is
            time.sleep(8); was, now = now, e.shot("answer")
            if was[2] == now[2]: break
        want(was[2] == now[2] and now[2] != page[2], f"it has answered, {time.time() - t:.0f} s"); e.keys("\x1b"); time.sleep(1); e.keys("\x1b"); time.sleep(1)
    a, ae = made({"old": "new", "new": "old"}[kind], 2048); a.cpu = "Haswell-v4"; log = open(f"{w}/start", "w+"); said = lambda: open(f"{w}/start").read()
    home = subprocess.Popen(["/w/build/plug/reach", "-key", f"{a.d}/home", "start", f"{w}/net.img"], stdout=log, stderr=subprocess.STDOUT); time.sleep(2); plugged(a, True)
    try: r = a.report(300)
    except Exception as x: ae.shot("failed"); say("FAIL", str(x)[:900], "HOME:", said()); say("NOT PASSED"); os._exit(1)
    disk = sata(r); ae.until(nice(ae), "start"); time.sleep(3); ae.shot("sleeps"); wakes(a, ae, "home starts one, and there its AI wakes"); want("fetched the AI model" in said(), "home knows that", said())
    installed(a, ae, r, disk, "First one", True); t = time.time(); p = ae.until(nice(ae), "kept", 280); want(ae.colours(p) > 20, f"its AI goes onto the disk, {time.time() - t:.0f} s"); time.sleep(3); want(a.report(9999)["disks_locked"], "then the disks are locked again"); home.kill(); a.off()
    plugged(a, False); r = a.report(200); want(r.get("own_disk") == disk["name"], "it starts from its disk", r); me = met(a, a); thinks(a, me, "with its AI", ae, "kept on its disk")
    b, e = made(kind, 2048); b.cpu = "Nehalem"; before = sums(f"{b.d}/sata"); ae.until(nice(ae), "giver-start"); time.sleep(3); ae.keys("n"); time.sleep(20); ae.shot("giver-waits"); plugged(b, True)
    try: r = b.report(300)
    except Exception as x: ae.shot("giver-failed"); say("FAIL", str(x)[:900]); say("NOT PASSED"); os._exit(1)
    want(r["disks_locked"], "it starts the next one, with an older processor", r); e.until(nice(e), "start"); time.sleep(3); wakes(b, e, "and there the AI wakes as well")
    ae.shot("giver-end"); want(sums(f"{b.d}/sata") == before, "nothing on its disk is changed"); x = a.home("-on", me, "log")[1]; want("fetched the AI model" in x and "that this helper" not in x, "the first one knows that", x[-900:]); ends(b); ends(a)
elif what.startswith(("alone-", "direct-")): # another computer does, and nobody of them has a home
    a, ae = made({"old": "new", "new": "old"}[kind]); a.on("bare"); r = a.report(); disk = sata(r); installed(a, ae, r, disk, "First one"); a.off(); plugged(a, False); r = a.report(); want(r.get("own_disk") == disk["name"], "one computer has BytesOS, and no home", r)
    b, e = made(kind); before = sums(f"{b.d}/sata")
    def gives(name):
        ae.until(lambda p: ae.colours(p) > 20, "giver-start"); time.sleep(3); straight = lambda: open(a.log, "rb").read().count(b"without a router"); n = straight()
        if what == "direct-old": signal(a, False)
        ae.keys("n"); time.sleep(15); ae.shot(f"giver-{name}"); t = time.time()
        while LAN == "br1" and time.time() < t + 60 and straight() == n: time.sleep(3); ae.shot("giver-straight"); ae.keys("1\n")
        if LAN == "br1": want(straight() > n, f"it asks whether the cable goes straight to the other one, {time.time() - t + 15:.0f} s"); time.sleep(8); ae.shot(f"giver-{name}"); signal(a, True)
    gives("waits"); plugged(b, True)
    try: r = b.report(240)
    except Exception as x: ae.shot("giver-failed"); say("FAIL", str(x)[:900]); say("NOT PASSED"); os._exit(1)
    disk = sata(r); want(r["disks_locked"] and not r.get("own_disk") and sums(f"{b.d}/sata") == before, "it starts the next one, whose disks are locked and as they were", r); installed(b, e, r, disk, "Next one"); q = b.silent(b"BytesOS?", b"BytesOS? " + b"A" * 43); want(not q, "it is nobody's, so nobody gets an answer", q)
    b.off(); ae.keys("\x1b"); time.sleep(3); after = sums(f"{b.d}/sata"); gives("again"); plugged(b, True); r = b.report(240); time.sleep(3); e.until(lambda p: e.colours(p) > 20, "over"); time.sleep(3); e.shot("over")
    want(r["disks_locked"] and sums(f"{b.d}/sata") == after, "started once more over the cable, it leaves the BytesOS on its disk alone", r); ends(b); plugged(b, False); r = b.report(200); want(r.get("own_disk") == disk["name"], "which starts by itself", r); ends(b); ends(a)
else:                        # another computer does
    a, ae = made({"old": "new", "new": "old"}[kind]); a.on("stick"); r = a.report(); disk = sata(r); run("/b/brctl", "addif", "br0", a.lan); a.lan = "br0"
    me = met(a, a); x = a.home("-on", me, "install", disk["name"], f"{w}/net.img", types=disk["name"] + "\n"); want(x[0] == 0, "one computer has BytesOS on its disk", x); time.sleep(1); a.off()
    plugged(a, False); r = a.report(); want(r.get("own_disk") == disk["name"], "and starts from there", r); ae.until(lambda p: ae.colours(p) > 20, "giver-start"); time.sleep(3); ae.shot("giver-start")
    others = sums(f"{a.d}/nvme"); ae.keys("n"); time.sleep(1); ae.shot("giver-asks"); log = lambda: a.home("-on", me, "log")[1]; t = time.time()
    while time.time() < t + 60 and "the way out goes through" not in log(): time.sleep(1)
    want("the way out goes through" in log(), f"it asks the router for an address, {time.time() - t:.0f} s", log()[-900:]); time.sleep(6); ae.shot("giver-waits")
    b, e = made(kind); before = sums(f"{b.d}/sata"); plugged(b, True)
    try: r = b.report(240)
    except Exception as x: ae.shot("giver-failed"); say("FAIL", str(x)[:900], "GIVER:", log()[-1500:]); say("NOT PASSED"); os._exit(1)
    disk = sata(r); want(r["disks_locked"] and not r.get("own_disk"), f"it starts the next one over the network cable, {time.time() - b.at:.0f} s, whose disks are locked", r); time.sleep(2); ae.shot("giver-done"); want("It gets BytesOS" in log(), "its log knows who has asked", log()[-600:]); want(sums(f"{b.d}/sata") == before, "nothing on the disk of the next one is changed")
    installed(b, e, r, disk, "Next one"); time.sleep(2); ae.shot("giver-end"); ae.keys("\x1b"); time.sleep(2); p = ae.until(lambda p: ae.colours(p) > 20, "giver-again"); want(ae.colours(p) > 20, "Esc ends that, and the first one shows its start screen again")
    b.off(); plugged(b, False); r = b.report(200); want(r.get("own_disk") == disk["name"], "the next one starts from its own disk, with nobody's help", r)
    two = met(a, b); x = a.home("-on", two, "hello"); want(two != me and x[1] == "BytesOS", "which can work on both", (me, two, x)); want(a.home("-on", me, "hello")[1] == "BytesOS", "both")
    x = a.home("-on", me, "log")[1]; want("panic:" not in x.replace("Kernel panic", "panic:") and "that this helper" not in x, "nothing went wrong in the first one", x[-900:]); ends(b); ends(a)
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
