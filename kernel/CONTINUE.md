# To go on with the Bytes Kernel

The work on the kernel has been paused since December 28, 2026. First BytesOS becomes something for every day on a Linux kernel. This page is for whoever goes on, a person or an agent, with nothing but this repository. What the kernel is and why: [docs/kernel.md](../docs/kernel.md). What comes in which order: [docs/kernel-roadmap.md](../docs/kernel-roadmap.md).

There are three states, do not mix them up:

| Where | What | State |
| --- | --- | --- |
| `main` | the kernel for the phone and for computers, checked programs, a network card of virtual computers (pieces 2 to 4 of the roadmap) | all tests without the phone were good |
| branch `kernel`, the commit "Kernel: the wired cards of Intel, 82540 and 82574 tried in virtual computers" | piece 5a | finished, all tests without the phone were good. **No independent reader has seen it yet** |
| branch `kernel`, the commit "Kernel: disks, to read only, UNFINISHED" | piece 7 | works by hand in virtual computers. **One test fails**, most have not run |

The branch is not public yet, because nobody but its author has read it. Until it is, this page says what is in it. In the map below, names without a link are only there.

## 1. What works, and how it was proven

**On a real Nexus 6P**, started from memory: the start, the logo after 17 ms, the map of the memory, four processors, reports of faults 2, 4 and 5. An older version of sleep (cores off and on again) and of touch (the chip answered) ran there too. That version **hung at its end**, only holding two buttons helped. The code as it is now, with a second watchdog, **has never run on a real phone**.

**In virtual computers** (QEMU 10): everything in `kernel/computer`. **It has never run on a real computer.**

**On a virtual phone**: everything in `kernel/nexus-6p`, with the chips played by a program of ours. That finds mistakes in the logic, not in what we believe about the chips.

| Test | What it proves | Needs | Took |
| --- | --- | --- | --- |
| `kernel/core/test.sh` | the check and the translation of programs do the same as a slow and simple version, for both processors; rights, messages, cards (and disks) against a driver that asks for anything | a Mac with an Apple processor, Docker with the image `second-shift-builder:1` | 10 seconds |
| `DTB=... kernel/nexus-6p/virtual/test.sh` | the whole kernel on a virtual phone: a press, harmful programs, faults, alarms | the same, and the device tree of the phone, see [its page](nexus-6p/README.md#try-it) | half a minute |
| `kernel/computer/test.sh` | the whole kernel in virtual computers, four at a time: both ways to start, old and small computers, network cards, harmful drivers | Docker with the image of [the plug](../tools/plug.Dockerfile) | `main`: 165 checks in 36 virtual computers, a minute and a half. Branch with piece 5a: 266 checks in 50 virtual computers, 1:52 minutes |

`second-shift-builder:1` is made by [Second Shift](https://github.com/youngharold/second-shift). `BUILDER` names another image with GCC for 64-bit ARM, `QEMU` another one for the virtual computers.

Build one by hand: `cd kernel/computer; PRESS=4 ./build.sh && ./run.sh`, the log is `out/run.txt`. `HOME_="ping=1000 send=100" ./run.sh` puts a network card in. All switches stand at the top of [build.sh](computer/build.sh), [run.sh](computer/run.sh) and [the one for the phone](nexus-6p/build.sh).

## 2. The map of the code

Read in this order: [program.h](core/program.h), [check.c](core/check.c), [run.c](core/run.c), [button.txt](programs/button.txt), [machine.h](core/machine.h), then one machine from its `main.c` on, then [card.c](core/card.c) with [network.txt](programs/network.txt).

**`core`: the same on every machine**, [its page](core/README.md)

| File | |
| --- | --- |
| [program.h](core/program.h) | what a program is: its steps, its rights |
| [check.c](core/check.c) | the first wall: refuses what is not a proper program |
| [translate-arm64.c](core/translate-arm64.c), [translate-x86-64.c](core/translate-x86-64.c) | from checked steps to machine code |
| [run.c](core/run.c) | programs, their turns, their rights, their messages |
| [first.c](core/first.c) | which programs start, what each may do, and how a driver is started again |
| [machine.h](core/machine.h) | what the core wants from a machine and offers to it |
| [card.c](core/card.c) | the kernel's side of a network card. In the branch the part for one kind of card is in `card-virtio.c` and `card-intel.c`, and `card.h` stands between them |
| `disk.c`, `disk.h`, `disk-ahci.c`, `disk-nvme.c` | the same for disks, unfinished |
| [files.S](core/files.S), [words.c](core/words.c) | programs and logo inside the kernel; small helpers |
| [make.py](core/make.py) | from the text of a program to the form that the kernel reads |
| [test.c](core/test.c), [test-run.c](core/test-run.c), [test.sh](core/test.sh) | random programs against the slow version; an imagined machine with imagined cards |
| `mistakes.sh` | puts mistakes into the kernel, one at a time, to see whether the test notices |

**`programs`**: [how to write one](programs/README.md). [button](programs/button.txt), [counter](programs/counter.txt), [sums](programs/sums.txt), the driver [network](programs/network.txt), [talk](programs/talk.txt) that speaks through it, `intel.txt`, unfinished `ahci.txt` and `nvme.txt`, and all harmful ones, `bad-*.txt`. `ahci-begin.txt` and `nvme-begin.txt` are only the common beginning of harmful ones.

**`computer`: x86-64**, [its page](computer/README.md)

| File | |
| --- | --- |
| [main.c](computer/main.c), [old-start.S](computer/old-start.S), [old.c](computer/old.c) | the start by UEFI, the start from an old BIOS |
| [entry.S](computer/entry.S), [traps.c](computer/traps.c), [frame.h](computer/frame.h) | faults, interrupts, questions of programs; the way into a program and back |
| [map.c](computer/map.c), [time.c](computer/time.c), [acpi.c](computer/acpi.c) | memory; clock, alarm and sleep; the tables of the firmware |
| [devices.c](computer/devices.c) | finds cards on PCI, takes the right to write into the memory from all others |
| [screen.c](computer/screen.c), [keys.c](computer/keys.c), [log.c](computer/log.c), [letters.S](computer/letters.S), [letters.py](computer/letters.py) | screen, keyboard and mouse, log |
| [programs.c](computer/programs.c), [pc.h](computer/pc.h) | what the core wants from this machine; what these files share |
| [walls.S](computer/walls.S) | for tests: forbidden machine code behind the first wall |
| [efi.py](computer/efi.py) | puts the parts together, there is no linker |
| [home.py](computer/home.py), `disks.py` | for tests: the other end of the network cable; disks with known content |

**`nexus-6p`: the phone**, [its page](nexus-6p/README.md) with all that we found out about its chips

| File | |
| --- | --- |
| [start.S](nexus-6p/start.S), [main.c](nexus-6p/main.c), [kernel.ld](nexus-6p/kernel.ld), [kernel.h](nexus-6p/kernel.h) | the first instructions; what the cores do; where everything lies; what is shared |
| [cores.S](nexus-6p/cores.S), [sleep.S](nexus-6p/sleep.S), [time.c](nexus-6p/time.c) | switching cores on and off, alarms |
| [enter.S](nexus-6p/enter.S), [programs.c](nexus-6p/programs.c), [frame.h](nexus-6p/frame.h) | the way into a program and back |
| [fault.S](nexus-6p/fault.S), [log.S](nexus-6p/log.S), [map.c](nexus-6p/map.c), [screen.c](nexus-6p/screen.c), [picture.py](nexus-6p/picture.py) | reports, the log that survives a restart, memory, screen |
| [power.c](nexus-6p/power.c) | the power chip: battery (only read) and the second watchdog |
| [order.c](nexus-6p/order.c) | the one voltage that the kernel could switch on, for the touch chip |
| [bus.c](nexus-6p/bus.c), [touch.c](nexus-6p/touch.c) | the touch chip |
| [measure.c](nexus-6p/measure.c), [walls.S](nexus-6p/walls.S) | tests |
| [virtual/virtual.c](nexus-6p/virtual/virtual.c) | the virtual phone |

## 3. The rules that hold it together

1. **A program can do nothing except what it has a right to.** It is checked before it runs, and each right is given once. A driver is a program with one right: its card. So a mistake in a driver, or a driver that an agent wrote badly, costs a packet and not the computer.
2. **A driver never tells its device an address.** A device writes into the memory by itself, past all walls between programs, and an old computer has nothing that stops it. So the driver says where in its own memory, the kernel looks and tells the device. Tables with addresses lie where the driver cannot reach them, and a place in a table always belongs to the same buffer.
3. **A driver may change only the registers, and in them only the bits, that are on a list.** Everything else is refused, also what we merely do not know. The chips where a card keeps its settings are never written.
4. **When a driver ends, its device first loses the right to reach the memory**, then it is told to forget everything. If it does not, nobody gets it any more. Only then is the memory used again.
5. **No write to a disk leaves the kernel.** A driver can only ask for a read, and the kernel builds the command. The code has none for writing. (Unfinished, in the branch.)
6. **On the phone the watchdogs come first.** No version may start on a real phone unless the second watchdog, in the power chip, runs before the first core sleeps or any new register is touched. A hang must end by itself, because the phone is somebody's phone.
7. **One voltage, one value.** `order.c` holds two finished messages and no function that takes a number. Any other supply is a new question to the owner, with the line from the maker's file next to it.
8. **From memory, never from the storage.** The phone gets the kernel with `fastboot boot`. Nothing is installed, no storage is written.
9. **No code from Linux, Unix or another kernel.** Facts about hardware are taken from papers and the makers' files, and each has its origin written next to it.
10. **Every new right gets harmful programs that misuse it**, and somebody who has not written the code reads it before it goes into `main`.

## 4. What cost us time

**On the phone**

- **It hung, dark, and only two buttons helped.** All four cores had gone off with no alarm set, and the watchdog of the main chip stands still while they are off. Since then core 0 always has an alarm and stays awake at the end, and there is a second watchdog with its own clock.
- **An access that gets no answer is reported late and without an address.** The first program stopped at its first step because of something that the kernel had done some time before. Not found yet. `NOTE=1` writes down where such an error is noticed and goes on.
- **The firmware refuses its own calls in the 64-bit form** with -1. The 32-bit form works, the numbers are in [the table](nexus-6p/README.md#what-it-found-out-about-the-phone).
- **A slanted picture**: a second picture was sent before the first had arrived. All after it are slanted too.
- After three short starts in a row Second Shift goes to its menu once. That is its own protection and not a fault of ours.

**In virtual computers**

- **A comparison was lost.** An interrupt between two instructions of one step changed the flags. No test of the core can see that. `STRESS=1` gives programs only 50 microseconds at a time and does.
- **More than 16 packets at once are dropped.** A test that sends faster than it listens measures itself.
- **A virtual 82540 hears nothing for about a second after each start.** Ending its driver a hundred times takes 52 seconds, with an 82574 it takes 3. If the driver is ended before it has carried a packet, the kernel counts it as a fall in vain and gives up after ten. That is as it should be, so the test waits for a packet first.
- **A virtio packet shorter than its head** (12 bytes) makes QEMU stop the card and ask for a reset. Offering too many buffers does not make it complain at all, so silence proves nothing.
- **QEMU does nothing at `invd`** where a real processor refuses it. So "31 of 32" is the right result for the second wall there.
- **GRUB's `keystatus` is of no use** for "hold a key while it starts": it looks for an instant only. The plug uses a hidden menu.
- **A SATA disk keeps the word "error" in its register after a failed command.** At first we refused the next command because of it. It only clears with the next good one.

**In our own tests**

- **A test that cannot fail.** Several checks were good because the imagined card never did what they looked for. Since then we put mistakes into the kernel on purpose, one at a time. That found holes in the tests more than once. Do it after every change of `test-run.c`.
- **It looked like a hang and was slow.** The imagined machine thinks at every look at the clock. Do little there.
- `test-run.c` without `-fsanitize` needs `-D_FORTIFY_SOURCE=0` on a Mac, otherwise the names `memcpy` and so on are macros there.

## 5. Piece 5a: the wired cards of Intel

**Finished in the branch**, with an 82540 and an 82574 in virtual computers: 70,000 echoes without a gap, a file that arrives whole while the driver is ended a hundred times, sixteen harmful drivers stopped, four of which try to write into the chip with the settings. Where a card has no signal of its own (the 82540 there), the kernel looks at the clock. We do not use the ordinary interrupt line: where it ends is only told by small programs of the firmware, and other devices may hang on it.

**Which cards**, by their number after 8086:

| | Numbers |
| --- | --- |
| Tried in virtual computers | 100E (82540EM), 100F (82545EM), 100C (82544GC), 10D3 (82574L) |
| In the two manuals, never tried, so the kernel only names them. `UNTRIED=1 ./build.sh` uses them | 1015, 1016, 1017, 1026, 1010, 1079, 1013, 1018, 1076, 1077, 1078, 1019, 101A, 1107, 1112 (82540 to 82547), 105E (82571), 108B, 108C, 109A (82573) |
| No paper yet | 82566 to 82579, I217 to I219. In many computers with these a second small processor uses the card as well |

**The facts and where they stand.** (A) is the [PCI/PCI-X Family of Gigabit Ethernet Controllers Software Developer's Manual](https://www.intel.com/content/dam/doc/manual/pci-pci-x-family-gbe-controllers-software-dev-manual.pdf), revision 4.0, for the old ones. (B) is the [PCIe GbE Controllers Open Source Software Developer's Manual](https://www.intel.com/content/dam/www/public/us/en/documents/manuals/pcie-gbe-controllers-open-source-manual.pdf), revision 2.5, for the 82571 to 82573. We could not get the data sheet of the 82574 and treat it like the 82573.

| What | Register | (A) | (B) |
| --- | --- | --- | --- |
| Numbers of the cards | | 5.2 | 4.7.7 |
| An entry of the table for what comes: 8 bytes address, 8 bytes that the card writes | | 3.2.3 | 3.2.4 |
| An entry for what goes | | 3.3.3 | 3.4.3 |
| Control: reset is bit 26, bit 2 stops new requests to the memory (only B) | 0x0000 | 13.4.1 | 13.3.1 |
| State: bit 19 is 0 when the last request has ended (only B) | 0x0008 | 13.4.2 | 13.3.2, how to use it 6.1.8.4 |
| **Never write:** the chip with the settings, and the flash | 0x0010, 0x0014, 0x001C | 13.4.3 to 13.4.5 | 13.3.3, 13.3.4, 13.3.7 |
| It has read its settings after a reset: bit 9 of 0x0010 (only B) | 0x0010 | | 13.3.3 |
| Why it called; which signals on; which off | 0x00C0, 0x00D0, 0x00D8 | 13.4.17, 13.4.20, 13.4.21 | 13.3.28, 13.3.31, 13.3.32 |
| Receive: on is bit 1. **Bit 25 makes the buffers larger than we gave** | 0x0100 | 13.4.22 | 13.3.34 |
| Send: on is bit 1 | 0x0400 | 13.4.33 | 13.3.58 |
| The pause between two packets, different for old and new | 0x0410 | 13.4.34 | 13.3.60 |
| Table for what comes: address, length, first, last | 0x2800 to 0x2818 | 13.4.25 to 13.4.29 | 13.3.39 to 13.3.43 |
| Table for what goes | 0x3800 to 0x3818 | 13.4.36 to 13.4.40 | from 13.3.62 on |
| Bit 22, which (B) wants for the 82571 | 0x3828 | 13.4.43 | 14.5, the register 13.3.68 |
| **Bit 15 gives the table another form, in which the card writes over the addresses** (only B) | 0x5008 | | 13.3.57 |
| Its own address, bit 31 of the second one: it counts | 0x5400, 0x5404 | 13.5.2, 13.5.3 | 13.4.2, 13.4.3 |
| The order of the start | | 14.3 to 14.7 | 14.3 to 14.9 |

"First" equal to "last" means an empty table. So with 32 places the card gets 31 buffers at most.

## 6. Piece 7: disks, where it stopped

**Tried by hand** (UEFI, the machine `q35`): two SATA disks and two NVMe disks, one with blocks of 4096 bytes. All are listed with the right size and read to the end, with the right sum. The files are the same afterwards. By QEMU's own notes the disks got "describe yourself" and "read" from us, and the two orders that make the queues of an NVMe disk, nothing else. 31 harmful drivers were stopped, 30 of them for the reason they were written for. The last one, `bad-ahci-early`, was stopped too early for that. It was changed afterwards and has not run again.

**What fails:** `core/test.sh` ends with `WRONG: disks that say that they stop, and one runs on`. From reading, not tried: in `disks_think()` of `test-run.c` the imagined SATA disk works out its bit "still running" (0x8000) anew at every look, so it often drops the one that the test has just set before the kernel sees it. It has to keep it as long as `still_runs` is set. If the line stays after that, look for the mistake in `still()` of `disk-ahci.c`.

**What the test found on its last day:** a driver could switch a disk's list on and its receiving off with one single write, an order that the paper forbids. That is fixed in `set()` of `disk-ahci.c`, nothing but the core test has run since.

**The papers:** [AHCI 1.3.1](https://www.intel.com/content/dam/www/public/us/en/documents/technical-specifications/serial-ata-ahci-spec-rev1-3-1.pdf): 3.1, 3.3, 4.2, 10.1.2, 10.3, 10.4.3, 10.6. [NVMe 1.4](https://nvmexpress.org/wp-content/uploads/NVM-Express-1_4-2019.06.10-Ratified.pdf): 3.1, 4.2, 4.3, 4.6, 5.3, 5.4, 5.15, 6.9, 7.6.1. [ATA commands, draft of ACS-3](https://people.freebsd.org/~imp/asiabsdcon2015/works/d2161r5-ATAATAPI_Command_Set_-_3.pdf): 7.12, 7.22. [Serial ATA 1.0a](https://web.mit.edu/fustflum/etcetera/serialata10a.pdf): 8.5.2.

**How to try it:** in `kernel/computer`, `WHOLE=1 ./build.sh`, then `DISK_="sata:20971520 nvme:7340032:4096" ./run.sh`. `HARM=1` adds the harmful drivers. `DISKS=0` leaves disks alone. The version for the plug (`TRY=1`) leaves them alone unless `DISKS=1`.

## 7. The next steps, in this order

1. **Let somebody else read piece 5a**, fix what they find, run the three tests, take it into `main`.
2. **Repair the imagined disk** as described above, until `core/test.sh` is good.
3. **`core/mistakes.sh disk`.** Of the first 37 mistakes the test noticed 23. It has been made stricter since, and was not counted again. Those that stay unnoticed must each have a reason, for example a second check behind the first. The script comes from outside of the repository and has not run at its new place.
4. **Checks for disks in `computer/test.sh`:** several disks of both kinds, both ways to start, the 31 reasons, the sums, the list of commands that QEMU saw, a computer without such a disk, `DISKS=0`. Then all three tests: none has run in full since the disks came in.
5. **Prove that the test can fail:** let the kernel write once, by hand and only in a copy, and see that the sums differ.
6. **The pages:** [docs/kernel.md](../docs/kernel.md), [core](core/README.md), [programs](programs/README.md) and [computer](computer/README.md) know nothing about disks. The last one still says that there is no code for drives.
7. A reader for piece 7, then `main`. After that the roadmap: a real old computer with `UNTRIED=1` (5b), and the talk with home (6).

**On the phone**, only with its owner's yes and somebody next to it:

1. The second watchdog alone: `FAULT=7 SECONDS_=200 ./build.sh`. The kernel stays awake and does not calm it. The phone must be back after about 120 seconds. **Before that nothing else.** The kernel writes five registers of the first power chip, 0x854 to 0x858, with fixed values that stand in [power.c](nexus-6p/power.c). They were compared with what the normal system writes.
2. `NOTE=1`: which of our accesses gets no answer?
3. The normal version, twenty starts in a row. Then faults 1, 3 and 6. After a fault watch the start menu for three minutes: does the second watchdog restart the phone once more?
4. The supply of the touch chip: is it on already? If not, compare the message that `order.c` writes into the log with the one of the normal system, byte by byte. Only when they are the same, `ORDER=1`.
5. A finger. Then what waiting costs, `MEASURE=1`, with the cable off.

## 8. What nobody knows yet

- Whether the kernel starts on any real computer.
- Whether a real card or a real disk behaves like the virtual one. Real ones have mistakes that no paper names.
- Speed and power, on any machine except the few numbers from the phone. A virtual computer cannot tell.
- What happens with disk controllers in the modes RAID and IDE, CD drives, several disks behind one SATA port, more than eight controllers. They are not read. SATA disks without 48-bit block numbers are listed and not read.
- Whether a disk minds that we stop it without a word. For reading it should not.
- Newer Intel cards that a second processor shares with us.
- More than one processor on a computer, USB, encryption: not begun.
