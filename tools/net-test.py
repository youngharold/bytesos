# Runs in the builder, see net-test.sh
import sys; sys.dont_write_bytecode = True; sys.path.insert(0, "/w/tools")
from computers import *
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
def plugged(c, first): # onto the cable of the house
    c.nic = nic + (",bootindex=1" if first else ""); c.on(False); run("/b/brctl", "addif", "br0", c.lan); c.lan = "br0"
shutil.copy(f"{w}/image", f"{w}/net.img"); cfg = run("mtype", "-i", f"{w}/net.img@@1M", "::/net/grub.cfg").decode()
open(f"{w}/net.cfg", "w").write(re.sub(r"(linux /kernel .*)", r"\1 plug.report=ttyS0 plug.prove", cfg)); run("mcopy", "-o", "-i", f"{w}/net.img@@1M", f"{w}/net.cfg", "::/net/grub.cfg")
kind = sys.argv[1]; nic = {"old": "rtl8139", "new": "virtio-net-pci,romfile=", "secure": "virtio-net-pci,romfile="}[kind]   # two different start programs: iPXE, and that of UEFI itself
c = Computer(kind); c.extra = [] if kind == "old" else ["-device", "virtio-rng-pci"]; c.monitor = True; before = sums(f"{c.d}/sata"); log = open(f"{w}/start", "w+")
home = subprocess.Popen(["/w/build/plug/reach", "-key", f"{c.d}/home", "start", f"{w}/net.img"], stdout=log, stderr=subprocess.STDOUT); time.sleep(1)
said = lambda: open(f"{w}/start").read()
plugged(c, True)
try: r = c.report(240)
except Exception as e: say("FAIL", str(e)[:900], "HOME:", said(), "ROUTER:", open(f"{w}/router").read()[-600:]); say("NOT PASSED"); os._exit(1)
want(r["disks_locked"] and not r.get("own_disk"), f"it starts over its network cable, {time.time() - c.at:.0f} s, its disks are locked", r); disk = next(d for d in r["disks"] if d["kind"] != "NVMe SSD")
try: home.wait(20)
except subprocess.TimeoutExpired: pass
say("     " + said().strip().replace("\n", "\n     ")); want(home.poll() == 0 and "It has everything" in said() and "reach new" in said(), "home knows that, and stops", said()); want(sums(f"{c.d}/sata") == before, "nothing on its disk has changed")
time.sleep(3); q = c.silent(b"BytesOS?", b"BytesOS? " + b"A" * 43); want(not q, "nobody else gets an answer", q)
def tell(*lines):
    u = socket.socket(socket.AF_UNIX); u.connect(f"{c.d}/monitor")
    for l in lines: u.sendall(l.encode() + b"\n"); time.sleep(0.2)
    u.close()
tell("sendkey i"); time.sleep(3)          # at its own screen: it has no drive to install from, so it says who can do it
if os.path.isdir("/shots"): tell(f"screendump /shots/{kind}-install.ppm"); time.sleep(1)
tell("sendkey ret"); time.sleep(2)
if os.path.isdir("/shots"): tell(f"screendump /shots/{kind}-start.ppm"); time.sleep(1)
r = c.home("new", key="thief"); want(r[0] and r[2].startswith("reach: 0 new computers"), "another home does not find it", r)
r = c.home("new", types="yes\n"); want(r[0] == 0 and re.findall(r"must show (\d{3} \d{3})", r[1]), "its home finds it, both have a code", r); me = r[1].split("? Type yes: ")[-1][:8]
r = c.home("-on", me, "log")[1]; want(not re.search(r"BUG:|Oops|WARNING:|hung task|segfault", r), "the kernel has no complaint", r[-900:])
r = c.home("-on", me, "install", disk["name"], f"{w}/image", types=disk["name"] + "\n"); want(r[0] == 0 and len(r[1]) == 43, "home installs BytesOS there", r)
time.sleep(2); c.off(); first = kind == "old"; plugged(c, first); r = c.report(200)   # UEFI tries its network for minutes
want(r.get("own_disk") == disk["name"], ("it asks its network first, nobody answers, and " if first else "") + "it starts from its own disk", r)
r = c.home("-on", me, "hello"); want(r[1] == "BytesOS", "and its home is there", r)
c.off(); want(sums(f"{c.d}/nvme") == c.other, "its other disk is as it was")
say("PASS" if not bad else "NOT PASSED"); os._exit(bad)
