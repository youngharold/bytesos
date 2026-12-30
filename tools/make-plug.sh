#!/bin/bash
# Runs in the builder, see build-plug.sh
set -eu
w=$(mktemp -d); r=$w/root; pc=/pc
k=$(basename "$pc"/usr/lib/modules/*); from=$pc/usr/lib/modules/$k; to=$r/lib/modules/$k
mkdir -p "$to" "$r"/{proc,sys,dev,run}

# Drivers: everything a disk, a keyboard, a network card or a battery may need.
# The ones for USB drives are there too, but no stick starts them, because their
# aliases are left out: the plug's own drive is not needed any more once this runs,
# and nobody else's stick is our business. Only who puts BytesOS on a disk at the
# computer's own screen needs its own drive once more, see plug/drive_linux.go.
depmod -b "$pc/usr" "$k" 2>/dev/null || depmod -b "$pc" "$k"
python3 - "$from" "$to" "$w/files" <<'PY'
import fnmatch, glob, os, re, shutil, subprocess, sys, zipfile
src, dst = sys.argv[1:3]
want = re.compile(r"""^kernel/(
  drivers/(ata|nvme/host|virtio|usb/host|usb/common|usb/core|hid/usbhid|acpi|thermal/intel)/ |
  drivers/scsi/(sd_mod|virtio_scsi|mpt3sas/|megaraid/|aacraid/|hpsa|vmw_pvscsi|isci/|mvsas/|aic7xxx/aic79xx) | drivers/message/fusion/mpt(sas|spi)\. |
  drivers/(block/virtio_blk|block/loop|cpufreq/(acpi-cpufreq|powernow-k8)|net/virtio_net|net/vmxnet3/vmxnet3|pci/controller/vmd)\. |
  drivers/hid/(hid(-generic|-multitouch|-rmi|-apple|-magicmouse|-alps|-asus|-elan|-elo|-ntrig|-lenovo|-logitech|-microsoft|-cherry|-chicony|
    -holtek-kbd|-holtek-mouse|-a4tech|-belkin|-cypress|-ezkey|-kensington|-keytouch|-kye|-monterey|-petalynx|-primax|-samsung|-semitek|-sunplus|-topseed|-corsair|-roccat[a-z0-9-]*|-elecom|-saitek|-ortek|-penmount|-accutouch|
    -aureal|-gyration|-nti|-speedlink|-sony)?\.) |
  drivers/hid/i2c-hid/i2c-hid(-acpi)?\. | drivers/hid/wacom\. |
  # What is rare, but would keep such a computer from its disk, its network or its card reader
  drivers/scsi/(sym53c8xx_2/|aic7xxx/aic7xxx\.|am53c974|esp_scsi|dc395x|BusLogic|initio|a100u2w|advansys|atp870u|wd719x|dmx3191d|ips|ipr|hptiop|stex|mvumi|megaraid|arcmsr/|3w-(xxxx|9xxx|sas)|esas2r/|myr[bs]|smartpqi/) |
  drivers/block/mtip32xx/ | drivers/misc/(cardreader/|cb710/|tifm_(core|7xx1)\.) | drivers/mmc/host/(rtsx_(pci|usb)_sdmmc|alcor|cb710-mmc|tifm_sd|toshsd|ushc|via-sdmmc|vub300|wbsd)\. |
  drivers/net/ethernet/(8390/(8390|ne2k-pci)\.|adaptec/|agere/|alteon/|amd/(amd8111e|xgbe/)|dlink/|emulex/|intel/ixgbe/|micrel/|microchip/|natsemi/|packetengines/|qlogic/(netxen/|qla3xxx)|rdc/|silan/|smsc/(epic100|smsc9420)|sun/(cassini|sungem|sunhme)|tehuti/|ti/|3com/typhoon) |
  drivers/net/usb/(aqc111|catc|cdc_(eem|subset)|ch9200|dm9601|gl620a|int51x1|kaweth|lan78xx|mcs7830|net1080|pegasus|plusb|r8153_ecm|rtl8150|sr9[78]00)\. |
  drivers/input/(mouse/(cyapatp|synaptics_usb)|touchscreen/surface3_spi|keyboard/gpio_keys|misc/soc_button_array)\. |
  drivers/input/(evdev|rmi4/rmi_smbus|keyboard/applespi|mouse/(psmouse|elan_i2c|bcm5974|appletouch)|touchscreen/(elants_i2c|goodix_ts|atmel_mxt_ts|usbtouchscreen))\. |
  drivers/(mfd/intel-lpss(-pci|-acpi)?|dma/idma64|pinctrl/intel/[a-z-]+|i2c/busses/i2c-(designware-pci|piix4|amd-mp2-(pci|plat))|spi/spi-pxa2xx-(platform|pci))\. |
  drivers/video/fbdev/vfb\. |
  drivers/(watchdog/(iTCO_wdt|sp5100_tco|wdat_wdt)|mfd/lpc_ich|i2c/busses/i2c-i801)\. |
  drivers/(hwmon/(coretemp|k10temp|drivetemp)|mmc/core/|mmc/host/sdhci(-pci|-acpi)?\.|mmc/host/cqhci) |
  drivers/usb/storage/(usb-storage|uas)\. |
  drivers/powercap/intel_rapl_(common|msr)\. |
  drivers/net/usb/(cdc_ncm|cdc_ether|rndis_host|usbnet|r8152|ax88179_178a|asix|smsc[79]5xx)\. |
  drivers/net/wireless/(ath/(ath5k|ath9k)/|ralink/rt2x00/rt2[45]00(pci|usb)\.|realtek/rtl818x/) | crypto/(ccm|ctr|cmac|gcm|crc32c_generic)\. |
  drivers/net/phy/(realtek|broadcom|bcm|marvell|smsc|micrel|intel|et1011c|ax88796b|davicom|icplus) |
  drivers/net/ethernet/(intel/(e100|e1000|e1000e|igb|igc)/?|realtek/(r8169|8139)|broadcom/(tg3|b44|bnx2)\.|atheros/|marvell/sk|nvidia/|sis/|via/|jme\.|dec/tulip/|3com/3c59x|amd/pcnet32|aquantia/) |
  drivers/platform/x86/(dell/dell-wmi-sysman/|hp/hp-bioscfg/|lenovo/think-lmi|think-lmi|firmware_attributes|wmi) |
  fs/(erofs/|efivarfs/|exfat/|fat/v?fat\.|nls/nls_(cp437|iso8859-1)\.))""", re.X)
# Wi-Fi chips that need a file of their maker. The files are not ours, so they are
# not in this repo: only who has unpacked them into build/firmware gets these drivers.
chips, files = re.compile(r"""^kernel/drivers/net/wireless/(
  intel/(iwlegacy|iwlwifi|ipw2x00)/ | ralink/rt2x00/ | broadcom/brcm80211/ | ath/(ath10k/ath10k_(core|pci)\.|carl9170/|ath9k/ath9k_htc) |
  realtek/(rtlwifi/|rtl8xxxu/|rtw88/rtw88_[0-9a-z]+[eu]\.) | mediatek/(mt7601u/|mt76/mt76x[02]/) | marvell/mwifiex/mwifiex_(pcie|usb)\.)""", re.X), "/w/build/firmware"
radio = os.path.isdir(files)
deps = {}
for l in open(f"{src}/modules.dep"):
    f, _, d = l.partition(":"); deps[f] = d.split()
name = lambda f: os.path.basename(f).split(".ko")[0].replace("-", "_")
# Some drivers need others first, and depmod does not say so in that list. The one for the most common network
# chips of all, from Realtek, gives up when the driver for the second half of its chip is not there yet. Others
# ask for such a half by name while they look at their chip, and a program would have to bring it. There is none
# here. So all of these halves come first, whenever a driver is loaded that may ask for one
file, alias, soft = {name(f): f for f in deps}, [l.split()[1:3] for l in open(f"{src}/modules.alias") if len(l.split()) == 3], {}
for l in open(f"{src}/modules.softdep"):
    p = l.split()
    if p[:1] != ["softdep"]: continue
    now = False
    for x in p[2:]:
        if x.endswith(":") and x in ("pre:", "post:"): now = x == "pre:"; continue
        if not now: continue
        its = [x.replace("-", "_")] if x.replace("-", "_") in file else [m.replace("-", "_") for a, m in alias if fnmatch.fnmatchcase(x, a) or a == "crypto-" + x]
        its = [m for m in its if m in file and not file[m].startswith("kernel/arch/")]    # those are the same thing for some processors only
        if its: soft.setdefault(name(p[1]), []).append(file[its[0]])
todo, take = [f for f in deps if want.match(f) or radio and chips.match(f)], set()
while todo:
    f = todo.pop()
    if f not in take: take.add(f); todo += deps[f] + soft.get(name(f), [])
half = {m.replace("-", "_") for a, m in alias if a.startswith("mdio:")}
halves = sorted(f for f in take if name(f) in half)
def order(f, on=()):    # everything that is loaded for this one, in this order
    out = []
    for m in [*reversed(deps[f]), f]:
        asks = m not in halves and "/net/phy/" not in m and any(name(d) == "libphy" for d in deps[m])
        for s in soft.get(name(m), []) + (halves if asks else []):
            if s not in on: out += order(s, (*on, m))
        out.append(m)
    return list(dict.fromkeys(out))
for f in take:
    os.makedirs(os.path.dirname(f"{dst}/{f}"), exist_ok=True); shutil.copy(f"{src}/{f}", f"{dst}/{f}")
names = {name(f) for f in take}
with open(f"{dst}/modules.dep", "w") as o:
    for f in sorted(take): print(f + ":", *reversed(order(f)[:-1]), file=o)
with open(f"{dst}/modules.alias", "w") as o:
    for l in open(f"{src}/modules.alias"):
        p = l.split()
        if len(p) == 3 and p[2].replace("-", "_") in names - {"usb_storage", "uas"}: o.write(l)
print(len(take), "drivers")
# The phone reads from this which driver a computer is trying, see cable/signs.go. The order is the one above
os.makedirs(f"{sys.argv[3]}/plug", exist_ok=True)
with open(f"{sys.argv[3]}/plug/drivers", "w") as o:
    for f in sorted(take): print(name(f), file=o)
# All others that may help some computer stay at home, which brings only what is lacking, see home/drivers.go.
# Not those that need the kernel's own way to USB drives: it would take the phone's drive away from us
rare = re.compile(r"^kernel/drivers/(net/(ethernet|usb|wireless|phy|mdio|pcs)|scsi|ata|message|mmc|memstick|misc/cardreader|usb/host|hid|pcmcia|nvme|input|platform/surface)/")
todo, more = [f for f in deps if rare.match(f)], set(take)
while todo:
    f = todo.pop()
    if f not in more and not {"usb_storage", "uas"} & {name(x) for x in (f, *deps[f])}: more.add(f); todo += deps[f] + soft.get(name(f), [])
halves = sorted(f for f in more if name(f) in half)
names = {name(f) for f in more}
with zipfile.ZipFile(os.path.dirname(sys.argv[3]) + "/drivers.zip", "w") as z:
    z.writestr("release", os.path.basename(src))
    for n in ("dep", "alias"): z.write(f"{dst}/modules.{n}", f"drive.{n}")
    z.writestr("all.dep", "".join(" ".join([f + ":", *reversed([x for x in order(f)[:-1] if x in more])]) + "\n" for f in sorted(more)))
    z.writestr("all.alias", "".join(l for l in open(f"{src}/modules.alias") if len(l.split()) == 3 and l.split()[2].replace("-", "_") in names - {"usb_storage", "uas"}))
    its, now = {}, ""    # which of them ask for a file of the maker of their chip
    for l in subprocess.run(["modinfo", *(f"{src}/{f}" for f in sorted(more))], capture_output=True, text=True, check=True).stdout.splitlines():
        k, _, v = l.partition(":")
        if k == "filename": now = name(v.strip())
        if k == "firmware": its.setdefault(now, []).append(v.strip())
    z.writestr("firmware", "".join(f"{m}: {' '.join(v)}\n" for m, v in sorted(its.items())))
    for f in sorted(more - take): z.write(f"{src}/{f}", f"modules/{f}")
print(len(more - take), "more stay at home")
if radio:
    got, missing = set(), []
    for f in sorted(take):
        if "/wireless/" not in f: continue
        for n in subprocess.run(["modinfo", "-F", "firmware", f"{src}/{f}"], capture_output=True, text=True, check=True).stdout.split():
            if re.match(r"iwlwifi-(cc|so|ty|ma|bz|gl|sc|br|dr|Qu|QuZ|SoSnj)", n): continue    # younger than 2019
            m = re.match(r"(iwlwifi-.+-)(\d+)\.ucode$", n)    # the driver names the newest it can use, and takes older ones
            here = [f"{files}/{n}"] if os.path.isfile(f"{files}/{n}") else glob.glob(f"{files}/{n}") if "*" in n else []
            if m and not here:
                old = [(int(x[len(files) + 1 + len(m[1]):-6]), x) for x in glob.glob(f"{files}/{m[1]}*.ucode") if x[len(files) + 1 + len(m[1]):-6].isdigit()]
                here = [x for v, x in sorted(old) if v <= int(m[2])][-1:]
            got.update(here)
            if not here: missing.append(n)
    room = os.path.dirname(os.path.dirname(os.path.dirname(dst))) + "/lib/firmware"
    for f in got:
        to = room + f[len(files):]; os.makedirs(os.path.dirname(to), exist_ok=True); shutil.copy(f, to)
    print(len(got), "files of chip makers,", sum(os.path.getsize(f) for f in got) >> 10, "KB. Not there:", *missing)
PY
install -m 755 /w/build/plug/init /w/build/plug/start "$r/"
# Who says that a company is who it says it is, see plug/far_linux.go
install -D -m 644 /etc/ssl/certs/ca-certificates.crt "$r/etc/ssl/certs/ca-certificates.crt"
mkdir -p "$w/files/plug"
(cd "$r" && find . -print0 | sort -z | cpio --null -o -H newc -R 0:0 --quiet | xz -T2 -6 --check=crc32) >"$w/files/plug/system"
cp "$pc/boot/vmlinuz-$k" "$w/files/plug/kernel"

# The start files. shim is signed by Microsoft and trusts Debian, whose grub and
# kernel follow, so Secure Boot can stay on.
mkdir -p "$w/files/EFI/BOOT" "$w/files/EFI/debian"
cp "$pc/usr/lib/shim/shimx64.efi.signed" "$w/files/EFI/BOOT/BOOTX64.EFI"
cp "$pc/usr/lib/shim/mmx64.efi.signed" "$w/files/EFI/BOOT/mmx64.efi"
cp "$pc/usr/lib/grub/x86_64-efi-signed/grubx64.efi.signed" "$w/files/EFI/BOOT/grubx64.efi"
# The menu has some entries, but nobody sees it unless one fails, and nothing waits: BytesOS
# starts at once. A key that was tapped before chooses another one: 2 and 3 start it in a careful way,
# and B is the first try of our own kernel, see docs/kernel.md. An Esc that is left from the start menu of the computer would show the menu
# and wait for ever, so Esc means BytesOS as well.
cp /w/build/plug/first-try/kernel.efi "$w/files/plug/bytes-kernel"
cat >"$w/files/EFI/debian/grub.cfg" <<'CFG'
set timeout=0
set timeout_style=hidden
set gfxpayload=keep
if [ "$grub_platform" = pc ]; then
    set gfxpayload=1024x768x32,1024x768x24,1024x768x16,800x600x32,800x600x24,800x600x16,640x480x32,640x480x24,640x480x16,auto
    if cpuid -l; then true; else
        echo "This computer has a 32-bit processor. BytesOS needs a 64-bit one for now."
        echo "Nothing on it was changed. Switch it off and take this drive out."
        sleep 600
        halt
    fi
fi
# A disk with BytesOS on it has the same number. The drive that this comes from is first
search --no-floppy --hint=$root --fs-uuid --set=root 4279-5465
set carried=
if [ -f /carried ]; then set carried=plug.carried; fi    # not on a disk, see plug/clean.go
if [ -f /home.cfg ]; then source /home.cfg; fi    # on a stick, see tools/make-stick.sh
if [ -f /ai.cfg ]; then source /ai.cfg; fi    # as above
# When a computer stands still, its next start asks less of it, see cable/ways.go. The second way is
# close to what openSUSE had as "Failsafe" for years, and what often goes wrong with the memory
# and the interrupts of cards on boards from 2005 to 2012. The third one is close to the "failsafe" of
# Debian Live. Pictures from an old BIOS can go wrong as well
set way=1
set without=
if [ -f /way.cfg ]; then source /way.cfg; fi
function bytesos {
    echo "BytesOS starts. This can take a minute from a slow port."
    set more=
    set out=
    if [ "$way" = 2 ]; then
        echo "It starts in a careful way."
        set more="plug.way=2 nomodeset intel_iommu=off amd_iommu=off pci=nomsi,noaer nohz=off highres=off processor.max_cstate=1 intel_idle.max_cstate=0"
        if [ "$grub_platform" = pc ]; then set gfxpayload=800x600x16,640x480x16,text; fi
    elif [ "$way" = 3 ]; then
        echo "It starts with as little as possible. This is slow."
        set more="plug.way=3 acpi=off irqpoll noapic nolapic nosmp mce=off nomodeset intel_iommu=off amd_iommu=off pci=nomsi,noaer nohz=off highres=off"
        if [ "$grub_platform" = pc ]; then set gfxpayload=text; fi
    fi
    if [ -n "$without" ]; then set out="plug.without=$without"; fi
    linux /plug/kernel quiet loglevel=3 consoleblank=0 panic=30 oops=panic PLUGARGS $more $out $carried $whose $ai
    if [ -f /wifi.cpio ]; then initrd /plug/system /wifi.cpio; else initrd /plug/system; fi    # as above
    boot
}
menuentry "BytesOS" --hotkey=ESCAPE { bytesos; }
menuentry "BytesOS, in a careful way" --hotkey=2 { set way=2; bytesos; }
menuentry "BytesOS, with as little as possible" --hotkey=3 { set way=3; bytesos; }
if [ "$lockdown" = y ]; then
    menuentry "Bytes Kernel (first try), only without Secure Boot" --hotkey=b {
        echo "The Bytes Kernel cannot start while Secure Boot is on, it is not signed."
        sleep 5
        bytesos
    }
else
    menuentry "Bytes Kernel (first try)" --hotkey=b {
        if [ "$grub_platform" = efi ]; then
            chainloader /plug/bytes-kernel
        else
            linux /plug/bytes-kernel
        fi
        boot
        sleep 10    # it could not start here
        reboot
    }
fi
CFG
sed -i "s/ESCAPE/$(printf '\033')/" "$w/files/EFI/debian/grub.cfg"
# A number of its own, so that a computer with two such drives in it knows its own one
sed -i "s/ PLUGARGS/ plug.build=$(cat "$w/files/plug/kernel" "$w/files/plug/system" | sha256sum | cut -c1-16) PLUGARGS/" "$w/files/EFI/debian/grub.cfg"
sed -i "s/ PLUGARGS/${PLUG_ARGS:+ $PLUG_ARGS}/" "$w/files/EFI/debian/grub.cfg"
# For computers that start over their network cable, see cable/cable.go. The first program
# there finds everything by its name alone, wherever it looks for it
mkdir -p "$w/files/net"
cp "$pc/usr/lib/grub/x86_64-efi-signed/grubnetx64.efi.signed" "$w/files/net/grub.efi"
{
    sed -n '1,/^fi$/{s/ and take this drive out//;p;}' "$w/files/EFI/debian/grub.cfg"
    printf 'set way=1\nset without=\nsource /home.cfg\n'    # cable/cable.go says there which way it is
    sed -n '/^    set more=$/,/^    if \[ -n "$without"/s/^    //p' "$w/files/EFI/debian/grub.cfg"
    echo 'echo "BytesOS comes over the network cable. This can take a minute."'
    sed -n 's/^ *linux \/plug\/kernel \(.*\) \$carried \$whose \$ai$/linux \/kernel \1 plug.net $whose $from $mark $ai/p' "$w/files/EFI/debian/grub.cfg"
    printf 'initrd /system\nboot\necho "It did not come. This computer goes on as always."\nsleep 10\nexit\n'
} >"$w/files/net/grub.cfg"
grep -q '^linux /kernel .* plug.build=[0-9a-f]* .*$whose $from $mark $ai$' "$w/files/net/grub.cfg" || { echo "the start over the network has no kernel line"; exit 1; }
[ "$(grep -c 'plug.way=[23]\|plug.without=\$without' "$w/files/net/grub.cfg")" = 3 ] || { echo "the start over the network knows no other way"; exit 1; }
# An old BIOS keeps only what the router has said, and the router does not know who has the
# files. So home writes its address into a part of this program that is not used, when it
# gives it away (withHome in cable/cable.go), and the program reads it there in the memory
# with these simple words: it does not know "if" yet
cat >"$w/net.cfg" <<'CFG'
read_byte -v a 0x7c48
read_byte -v b 0x7c49
read_byte -v c 0x7c4a
read_byte -v d 0x7c4b
set net_default_server=0x$a.0x$b.0x$c.0x$d
configfile (pxe)/grub.cfg
echo "Home did not give the rest of BytesOS. This computer goes on as always."
sleep 10
exit
CFG
grub-mkimage -O i386-pc-pxe -d "$pc/usr/lib/grub/i386-pc" -p '(pxe)' -c "$w/net.cfg" -o "$w/files/net/bios.pxe" \
    pxe tftp memrw linux normal configfile echo minicmd all_video gfxterm cpuid test true sleep halt reboot
python3 - "$w/files/net/bios.pxe" <<'PY'
import sys
b = bytearray(open(sys.argv[1], "rb").read())
assert not any(b[0x40:0x50]), "this part of the start program is used"
b[0x40:0x48] = b"HOME IS "    # and its address behind it, which is 0x7c48 in the memory
open(sys.argv[1], "wb").write(b)
PY
echo "This drive is no disk of a computer." >"$w/files/carried"
{ printf 'set way=1\nset without=\n'; head -c 512 /dev/zero | tr '\0' '\n'; } | head -c 512 >"$w/files/way.cfg" # as cable/ways.go writes it
cat >"$w/files/README.txt" <<'TXT'
BytesOS, the plug

Start the computer from this drive. BytesOS looks at the computer and shows what
is in it. It locks all disks first, so nothing on them is changed. When you
switch the computer off and take the drive out, it starts as before.

Use it only on computers that belong to you, or whose owner has asked you.

https://bytesos.org
TXT
sed -i 's/$/\r/' "$w/files/README.txt"

# One partition that both ways of starting can read. Old BIOSes guess the shape of
# a drive from where its partition ends, so it ends with a full cylinder of the
# usual shape: 255 heads, 63 sectors
mb=$(($(du -sm "$w/files" | cut -f1) + 6)); [ "$mb" -ge 40 ] || mb=40
cylinders=$((((mb + 1) * 2048 + 16064) / 16065))
truncate -s $(((cylinders * 16065 - 2048) * 512)) "$w/part"
mkfs.fat -F 32 -g 255/63 -n BYTESOS -h 2048 -i 42795465 "$w/part" >/dev/null
mcopy -s -i "$w/part" "$w/files/"* ::/
cat >"$w/early.cfg" <<'CFG'
search --no-floppy --hint $root --fs-uuid --set=root 4279-5465
configfile /EFI/debian/grub.cfg
CFG
grub-mkimage -O i386-pc -d "$pc/usr/lib/grub/i386-pc" -p '(,msdos1)/EFI/debian' -c "$w/early.cfg" -o "$w/core" \
    biosdisk part_msdos fat linux normal configfile echo search search_fs_uuid minicmd all_video gfxterm cpuid test true sleep halt reboot
python3 - "$w" "$pc/usr/lib/grub/i386-pc/boot.img" <<'PY'
import shutil, struct, sys, zipfile
w, boot = sys.argv[1:]
part, core, b = open(w + "/part", "rb").read(), open(w + "/core", "rb").read(), bytearray(open(boot, "rb").read())
assert len(b) == 512 and len(core) <= 2047 * 512, "the start program does not fit in front of the partition"
b[0x5c:0x64] = struct.pack("<Q", 1)    # where the rest of it begins
b[0x66:0x68] = b"\x90\x90"             # some BIOSes do not say which drive they started from
b[0x1b8:0x1be] = b"BYTS\0\0"
n = len(part) // 512
def chs(at):
    c, at = divmod(at, 255 * 63)
    h, s = divmod(at, 63)
    return bytes([h, s + 1 | c >> 8 << 6, c & 255])
assert (2048 + n) % (255 * 63) == 0 and (2048 + n) // (255 * 63) <= 1024
b[0x1be:0x1fe] = struct.pack("<B3sB3sII", 0x80, chs(2048), 0x0c, chs(2047 + n), 2048, n) + bytes(48)
b[0x1fe:] = b"\x55\xaa"
with open("/w/out/plug.img", "wb") as o:
    o.write(b + core); o.write(bytes(2048 * 512 - 512 - len(core))); o.write(part)
with zipfile.ZipFile(w + "/drivers.zip", "a") as z:
    for n in ("kernel", "system"): z.write(f"{w}/files/plug/{n}", n)
shutil.copy(w + "/drivers.zip", "/w/out/drivers.zip")
PY
echo "system $(stat -c %s "$w/files/plug/system") bytes, kernel $(stat -c %s "$w/files/plug/kernel") bytes"
