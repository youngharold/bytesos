# Runs in the builder, see wifi-home-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
import glob, hashlib
bad = 0
def want(ok, what, more=""):
    global bad; say(("ok   " if ok else "FAIL ") + what + ("" if ok else f": {str(more)[:900]}")); bad |= not ok
# What comes before BytesOS: three simulated radios and the router with two Wi-Fis, see wifi/try/front_linux.go
k = os.listdir("/pc/usr/lib/modules")[0]; m = f"{w}/m"; f = f"{w}/f/front"; os.makedirs(f"{m}/lib"); os.makedirs(f)
shutil.copytree("/pc/usr/lib/modules", f"{m}/lib/modules"); run("depmod", "-b", m, k)
order = []
for x in ("ccm", "ctr", "cmac", "gcm", "virtio_pci", "virtio_net", "mac80211_hwsim"):
    for l in subprocess.run(["modprobe", "-d", m, "-S", k, "--show-depends", x], capture_output=True, text=True).stdout.splitlines():
        if l.startswith("insmod") and l.split()[1] not in order: order.append(l.split()[1])
names = []
for n, x in enumerate(order):
    names.append(f"{n:03}-{os.path.basename(x)[:-3]}"); open(f"{f}/{names[-1]}", "wb").write(run("xz", "-dc", x))
open(f"{f}/order", "w").write("\n".join(names)); shutil.copy("/w/build/wifi/try", f"{f}/try"); shutil.copy("/w/build/wifi/try", f"{f}/init")
run("sh", "-c", f"cd {w}/f && find . | cpio -o -H newc --quiet | xz -T2 -1 --check=crc32 >{w}/front")
b = open(f"{w}/system", "rb").read(); open(f"{w}/system", "wb").write(b + bytes(-len(b) % 4) + open(f"{w}/front", "rb").read())
cfg = open(f"{w}/plug.img.cfg").read(); open(f"{w}/plug.img.cfg", "w").write(re.sub(r"(linux /plug/kernel .*)", r"\1 rdinit=/front/init", cfg))
run("mcopy", "-o", "-i", f"{w}/plug.img@@1M", f"{w}/system", "::/plug/system"); run("mcopy", "-o", "-i", f"{w}/plug.img@@1M", f"{w}/plug.img.cfg", "::/EFI/debian/grub.cfg"); shutil.copy(f"{w}/plug.img", f"{w}/image")
c = Computer("old", memory=1200); c.air = True
net, other, right = "our test network", "the second network", "the right password"
def state(): r = do("wifi"); return r[1] or r[2]

if sys.argv[1] == "stick":          # a computer without a cable, and a stick that brings the Wi-Fi
    c.wired = False; r = c.home("wifi-file", net, f"{c.d}/wifi.cpio", types=right + "\n"); want(r[0] == 0 and right.encode() not in open(f"{c.d}/wifi.cpio", "rb").read(), "the file for the stick does not have the password in it", r)
    c.on("stick"); r = c.report(); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); r = (1, "", "")
    for _ in range(12):
        r = c.home("new", types="yes\n")
        if r[0] == 0: break
    want(r[0] == 0, f"{time.time() - c.at:.0f} s after it was switched on its home has found it through the air", r); me = r[1].split("? Type yes: ")[-1][:8]
    want(c.home("-on", me, "file", "/wifi.next")[0] == 1, "the key does not lie around"); want(not c.silent(b"BytesOS?", b"hello"), "a stranger in the same Wi-Fi hears nothing")
    r = c.home("-on", me, "system", f"{w}/kernel", f"{w}/system"); want(r[0] == 0, "another BytesOS starts in its memory", r); time.sleep(8); end = time.time() + 90
    while time.time() < end and "plug.place=memory" not in c.home("-on", me, "file", "/proc/cmdline")[1]: time.sleep(1)
    want(time.time() < end, "and is in the Wi-Fi again")
    r = c.home("-on", me, "install", disk["name"], f"{w}/image", types=disk["name"] + "\n"); want(r[0] == 0 and len(r[1]) == 43, "BytesOS goes onto its disk through the air", r)
    time.sleep(1); c.off(); c.on(False); r = c.report(); r = (1, "", "")
    while time.time() < c.at + 90 and r[1] != "BytesOS": r = c.home("-on", me, "hello"); time.sleep(1)
    want(r[1] == "BytesOS", f"without the stick it is in the Wi-Fi {time.time() - c.at:.0f} s after it was switched on", r)
else:
    c.on(True); r = c.report(); say(f"     {next(x[1] for x in r['rows'] if x[0] == 'Network')}")
    want(any(n["kind"] == "Wi-Fi" and n["driver"] == "mac80211_hwsim" for n in r["network"]), "it knows its Wi-Fi card", r["network"]); c.meet()
    want("not installed" in c.reach("wifi", net, types=right + "\n")[2] or "no disk here" in c.reach("wifi", net, types=right + "\n")[2], "without an installation there is nowhere to keep a network")
    disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD"); r = c.reach("install", disk["name"], f"{w}/image"); assert r[0] == 0, r
    r = c.reach("wifi"); want(r[1] == "off", "it has none at first", r)
    r = c.reach("wifi", net, types="the wrong password\n"); want(r[0] == 1 and "right password" in r[2], "through the phone: a wrong password is called wrong", r)
    t = time.time(); r = c.reach("wifi", net, types=right + "\n"); want(r[0] == 0 and r[1].startswith("joined"), f"through the phone it gets the network and has joined after {time.time() - t:.0f} s", r)
    if bad: say(c.reach("log")[1][-3000:])
    want(net not in c.reach("report")[1] + c.reach("log")[1], "neither the report nor the log names the network"); c.off()

    # From now on it has no cable at all
    c.wired = False; c.on(False); r = c.report(); me = r["model"][:8]; do = lambda *a, **k: c.home("-on", me, *a, **k)
    def reached(most=60):
        end = time.time() + most
        while time.time() < end:
            if do("hello")[1] == "BytesOS": return time.time() - c.at
            time.sleep(1)
    want(t := reached(), f"without any cable home reaches it {t or 0:.0f} s after it was switched on"); r = json.loads(do("report")[1])
    want(any(n.get("joined") for n in r["network"]) and "joined" in str(r["rows"]), "the report and the screen say that it has joined", r["network"])
    want(not c.silent(b"BytesOS?", b"hello"), "a stranger in the same Wi-Fi hears nothing", c.silent(b"BytesOS?", b"hello"))
    r = do("work", "x"); want("404" in r[2], "the other questions work as on a cable", r)
    r = do("machine", f"{c.d}/m.tgz", wait=120); want(r[0] == 0, f"a description of {os.path.getsize(f'{c.d}/m.tgz') >> 10 if r[0] == 0 else 0} KB arrives through the air", r)

    # A wrong letter in the password of another network must not lose it
    t = time.time(); r = do("wifi", net, types="the wrong password\n", wait=400); t = time.time() - t; want(r[0] == 1 and "went back" in r[2], f"with a wrong password it is back in the old network after {t:.0f} s", r)
    want(reached(60), "and home reaches it again"); want("joined" in state(), "it has joined", state())
    c.off(); c.on(False); c.report(); want(t := reached(), f"after another start it is there again, {t or 0:.0f} s"); r = do("log")[1]
    want("was switched off, I switch it on: <nil>" in do("log")[1], "it has switched its radio on by itself")
    want(not re.search(r"BUG:|Oops|WARNING:|hung task|segfault|could not be locked", r), "the kernel has no complaint", r[-900:]); say("     " + "\n     ".join(l for l in r.splitlines() if "Wi-Fi" in l)[:900])
    t = time.time(); r = do("wifi", other, types=right + "\n", wait=400); want(r[0] == 0 and r[1].startswith("joined\n"), f"it moves to another network and stays there, because home has reached it in it after {time.time() - t:.0f} s", r)
    c.off(); c.on(False); c.report(); want(t := reached(), f"after another start it is in that one, {t or 0:.0f} s"); want(state().startswith("joined\n"), "for good", state())
    r = do("wifi-off"); want(r[0] == 0, "home takes the network away", r); time.sleep(6); want(do("hello")[0] == 1, "then it is not there any more")
    c.off(); b = open(f"{c.d}/sata", "rb").read(64 << 20); keys = [hashlib.pbkdf2_hmac("sha1", right.encode(), n.encode(), 4096, 32).hex().encode() for n in (net, other)]
    want(b'"home":"' in b and not any(k in b for k in keys), "and neither of the two keys is on the disk any more")
c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
