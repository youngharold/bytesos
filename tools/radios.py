# Runs in the builder, for wifi-home-test.py and air-test.py
from computers import *
import glob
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
