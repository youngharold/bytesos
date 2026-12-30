# Runs in the builder, see install-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *

def test(kind):
    c = Computer(kind); out = []
    c.on(True); r = c.report(); assert r["disks_locked"] and not r.get("own_disk"), r; goes(r); c.meet()
    disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); assert disk["gb"] == 3, disk
    bad = c.reach("install", "sdz", f"{w}/image"); assert bad[0], "installs on a disk that is not there"
    # Cut the power somewhere in the middle of writing: the first sector is empty then
    p = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "-at", f"[{c.ip}%{c.card}]:4244", "install", disk["name"], f"{w}/image"], stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    p.stdin.write((disk["name"] + "\n").encode()); p.stdin.close()
    end = time.time() + 60; empty = lambda: not any(open(f"{c.d}/sata", "rb").read(512))
    while time.time() < end and not empty(): time.sleep(0.01)
    time.sleep(random.uniform(0, 0.3)); c.off(); p.wait()
    out.append("power cut " + ("in the middle" if empty() else "too late, it was ready already"))
    # Once more until it is ready, and then again: the same computer gets a second name
    c.on(True); c.report(); c.meet(); r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0, r; c.off()
    c.on(True); c.report(); c.meet(); t = time.time()
    r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0 and len(r[1]) == 43, r
    out.append(f"finished by the plug in {time.time() - t:.0f} s"); time.sleep(1); c.off()
    assert sums(f"{c.d}/nvme") == c.other, "THE OTHER DISK HAS CHANGED"
    c.on(False); r = c.report(); t = time.time() - c.at; c.chatter()  # from here on, also while a new system takes over
    assert r.get("own_disk") == disk["name"] and r["disks_locked"], r; goes(r)
    assert r["start"] == {"old": "BIOS", "new": "UEFI", "secure": "UEFI, Secure Boot"}[kind], r["start"]
    assert sums(f"{c.d}/nvme") == c.other, "THE OTHER DISK HAS CHANGED"
    out.append(f"starts from its own disk without the plug, report after {t:.0f} s, all disks locked again")
    # Its own network: home finds it by its name, and nobody else hears anything
    me = r["model"][:8]; r = c.home("-on", me, "hello"); assert r[1] == "BytesOS", r
    if kind != "old":                           # the BIOS has taken the line that BytesOS wrote into its list
        r = c.home("-on", me, "log"); assert "by the line that BytesOS wrote" in r[1], "\n".join(l for l in r[1].splitlines() if "plug:" in l)
    at = re.search(r"\[(fe80\S+)%" + c.lan + r"\]:4244", c.home("find")[1]); assert at, c.home("find")
    q = c.silent(b"BytesOS?", b"BytesOS? " + b"A" * 43); assert not q, q
    thief = c.home("-on", me, "hello", key="home"); assert thief[0] == 0
    shutil.copy(f"{c.d}/home.computers", f"{c.d}/thief.computers")
    names = [l.split()[0] for l in open(f"{c.d}/home.computers")]; assert len(names) > 1; name = names[-1]
    p = c.home("-at", f"[{at[1]}%{c.lan}]:4244", "-phone", names[0], "hello"); assert p[0], "its old name still counts"
    p = c.home("-at", f"[{at[1]}%{c.lan}]:4244", "-phone", name, "hello", key="thief"); assert p[0], ("A STRANGER COMES IN", p)
    for port in (4242, 22, 80):
        x = socket.socket(socket.AF_INET6); x.settimeout(2)
        try: x.connect((at[1], port, 0, socket.if_nametoindex(c.lan))); raise Exception(f"PORT {port} IS OPEN")
        except (ConnectionRefusedError, socket.timeout): pass
    p = c.home("-on", me, "install", "nvme0n1", f"{w}/image", types="nvme0n1\n"); assert p[0] and "only through the phone" in p[2], p
    # Another BytesOS in its memory, over the network, and it is still the same one
    up = lambda: float(c.home("-on", me, "file", "/proc/uptime", wait=120)[1].split()[0])
    start = lambda: json.loads(c.home("-on", me, "report", wait=120)[1])["disks"][0]["id"]  # another one at every start
    before, first = up(), start(); assert first; t = time.time(); r = c.home("-on", me, "system", f"{w}/kernel", f"{w}/system", wait=120); assert r[0] == 0, r
    time.sleep(3)
    while True:
        try:
            if start() != first: break
        except (IndexError, ValueError): pass
        assert time.time() < t + 150, "the new system does not come back"
    out.append(f"home works on it over the network, a new system in its memory answers after {time.time() - t:.0f} s (it runs for {up():.0f} s, the one before had run for {before:.0f} s)")
    # Three more starts, and each time somebody just pulls the power at some moment
    for i in range(3):
        c.off(); c.on(False); time.sleep(random.uniform(0, 14)); c.off(); c.on(False); r = c.report(); assert r.get("own_disk") and r["disks_locked"], r
        r = c.home("-on", me, "hello"); assert r[1] == "BytesOS", r
    out.append("three more starts without the phone, after three power cuts")
    # A new system for good, in the first spare place
    def place(want, most=200):                  # which one runs, when it answers again
        end = time.time() + most; got = "nobody"
        while time.time() < end:
            r = c.home("-on", me, "report", wait=120)
            if r[0] == 0 and r[1].startswith("{"):
                got = json.loads(r[1]).get("place", "")
                if got == want: goes(json.loads(r[1])); return
            time.sleep(2)
        raise Exception(f"place {want!r} does not run, but {got!r}")
    t = time.time(); r = c.home("-on", me, "update", f"{w}/kernel", f"{w}/system", wait=400); assert r[1] == "it runs the new one", r
    place("1"); out.append(f"an update runs after {time.time() - t:.0f} s")
    time.sleep(3); c.off(); c.on(False); place("1")
    # One that does not start: the one before comes back by itself
    t = time.time(); r = c.home("-on", me, "system", f"{w}/kernel", f"{w}/broken", wait=120)
    time.sleep(10); place("1", 240); out.append(f"a broken system in the memory is gone after {time.time() - t:.0f} s")
    p = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "-on", me, "update", f"{w}/kernel", f"{w}/broken"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    t = time.time(); time.sleep(25); place("1", 240); p.kill(); out.append(f"after a broken update the one before is back in {time.time() - t:.0f} s")
    # The place itself is damaged: the first system stays
    c.off(); f = open(f"{c.d}/sata", "r+b"); keep = 48 << 20
    f.seek(keep + (1 << 20) + 5000); f.write(b"DAMAGED"); f.close(); c.on(False); place(""); out.append("with a damaged place the first system stays")
    c.off(); assert sums(f"{c.d}/nvme") == c.other, "THE OTHER DISK HAS CHANGED"
    changes, n = c.strays(); assert n == 0, f"{n} PACKETS WENT INTO THE MEMORY OF A NEW SYSTEM"
    if kind != "old": assert changes; out.append(f"no packet went into the memory of a new system in {changes} starts")
    return "right " + kind + ": " + ", ".join(out)
bad = 0
with concurrent.futures.ThreadPoolExecutor() as x:
    for k, f in [(k, x.submit(test, k)) for k in sys.argv[1:]]:
        try: say(f.result())
        except Exception as e: bad = 1; say(f"WRONG {k}: {type(e).__name__} {str(e)[:600]}")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
