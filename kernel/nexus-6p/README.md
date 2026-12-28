# Bytes Kernel on the Google Nexus 6P (`angler`)

What it is and where it goes: [docs/kernel.md](../../docs/kernel.md).

**State, December 28, 2026: the code in this folder has not been tried on the phone yet.** It passes all tests on a virtual one. An older version ran on the phone and hung there at its end, so that only holding two buttons helped, see [Two watchdogs](#two-watchdogs). Numbers below are from the phone where it says "measured". Do not start this version on a phone before this paragraph is gone.

## Try it
You need a Nexus 6P whose start program is unlocked, a computer with Docker and `fastboot`, and a data cable. **It is started from memory. Nothing on the phone is changed.**

1. Get the tools and the device tree from [Second Shift](https://github.com/youngharold/second-shift): its build makes the container `second-shift-builder:1` and the file `msm8994-huawei-angler-rev-101.dtb`. The phone's start program wants to see a device tree before it hands over. Our kernel does not read it yet.
2. `DTB=path/to/msm8994-huawei-angler-rev-101.dtb ./build.sh`
3. Hold *volume down* and *power* until the start menu appears, connect the cable.
4. `./run.sh SERIAL`, with the number that `fastboot devices` shows.

The logo is on the screen 17 milliseconds after the first instruction, measured. Before the caches were on it took 650. Then a button appears below the logo. After 20 seconds the kernel stops calming the watchdog on purpose, the watchdog restarts the phone, and its own system starts as always.

## Read what it wrote
The kernel writes its log to `0x1fe70000`, in the form that Linux knows as *ramoops*. The next system finds it there: on a phone with Second Shift it is `/sys/fs/pstore/console-ramoops-0`.

## What it does
The lowest layer is written in the processor's own instructions: the start, faults, sleep, the way into a program and back. Above it is C, with the compiler that is there. About 1,500 lines in this folder and 700 in [the core](../core/README.md), which the phone shares with an [ordinary computer](../computer/README.md).

### Memory, four processors, faults (K3)

- **Memory.** The kernel draws one map before anything else and never changes it. Code can be read and run, constants read, data read and written, nothing more. What is not needed is not on the map, and neither is the map itself.
- **Four processors.** The four small cores run, each with a stack of its own and a page of nothing below it. As a test all four count in the same number, 100,000 times each, under a lock: the result is 400,000 every time. A core arrives 0.19 ms after the one before, its line in the log included.
- **Faults explain themselves.** The report names the core, what it tried, where, and why it was not allowed. Then the watchdog brings the phone back. The other cores go on.

| Time after the first instruction | |
| --- | --- |
| 2.3 ms | the map is drawn, caches are on |
| 3.7 ms | the screen is black |
| 4.7 ms | the logo is in the picture memory |
| 17.0 ms | the display says that the picture has arrived |

Try the faults with `FAULT=1` to `FAULT=6` before `./build.sh`. This is what the phone reported for 2, 4 and 5, and the virtual one for the others:

| | What the kernel does on purpose | What it says |
| --- | --- | --- |
| 1 | reads from address 0 | `it read from 00000000, where nothing is` |
| 2 | writes into its own code | `it wrote to 00080000, which it may not` |
| 3 | runs a picture as if it were code | `it jumped to 03400000, which it may not` |
| 4 | fills its stack until it is full | `it wrote to 00206ff0, where nothing is` |
| 5 | reads from nowhere on another core | `FAULT on core 00000002`, the other three finish their work |
| 6 | asks a part of the chip that is switched off | `it got no answer from an address it used shortly before` |

### Time and sleep (K4)
Nothing ticks. A core that has nothing to do sets its alarm, if there is one to set, and rests. For less than 3 ms only its clock stops, for longer the firmware switches it off, and it begins again where it was. The kernel is never interrupted in its work, only while it rests or while a program runs.

Measured on the phone, with an older version of this code:

- Switching a core off and coming back costs about 120 microseconds.
- An alarm that comes 15 microseconds or later after the core lies down: it went off 50 of 50 times and came back 0.1 ms after the alarm. With an alarm after 0 to 10 microseconds the firmware comes back at once, without having switched anything off. No hang in 50 tries for each step of 5 microseconds up to 200, and some up to 380.
- What it saves at the battery is not measured yet. That needs somebody to pull the cable, `MEASURE=1`.

### Two watchdogs
The watchdog in the main chip stands still while all four cores are off. The older version switched them off at its end, with no alarm set. Nothing could wake the phone then, and the watchdog did not count. So now:

- Core 0 always has an alarm, and it stays awake at the end.
- A second watchdog runs before the other cores start. It sits in the power chip and has a clock of its own. After 120 seconds without a word from the kernel it restarts the phone and keeps the log. If it does not run, the kernel stops there and the first watchdog ends it.
- The kernel can write six fixed pairs of address and value to it, see [power.c](power.c). They are the ones that the normal system writes, compared byte for byte with what its driver does.
- At the end the second one is switched off, but only when the kernel has seen the first one count.

After a fault the second watchdog stays on. It may restart the phone once more within two minutes, so do not write anything to a phone in that time.

### Touch (K5)
The touch chip hangs on a bus. The kernel switches the clocks of that bus on, starts the chip anew, reads the list of what it can do, and asks where the fingers are when a pin says that there is news.

Measured on the phone, with an older version: the chip answers, lists its functions 0x34, 0x01 and 0x12, and says that its field has 1439 x 2559 places. A finger has not been tried yet.

#### The supply of the touch chip
The touch chip needs 3.1 V from supply 22, and its switch says "off" when our kernel starts. The chip has answered all the same, so it may get its voltage already. That is the next thing to find out. The supplies belong to another processor, the RPM. One asks it with messages in a piece of memory that both can see.

This is the only place where the kernel could change a voltage, so it is built to be unable to do anything else, see [order.c](order.c):

- There are two messages, both complete and constant: supply 22 on at 3,100,000 microvolts, and supply 22 off. No function takes a number or a voltage.
- The value is the one from the maker's file for this board (`d_vn2/huawei-tp.dtsi`, `regulator-l22`: least and most are both 3100000), and the one the normal system uses.
- Without `ORDER=1` the messages are written into the log and nothing is sent.
- After switching on, the kernel asks the touch chip for its name. If it does not say `S3718`, the supply goes off again and touch stays off. There is no second value.

### Programs (K6)
Two programs run that are not part of the kernel, see [programs](../programs). One draws the button, hears of fingers in its window and tells the other one. The other one writes down how often it was pressed, and has never heard of a screen.

On the phone they were checked and translated into machine code in 0.22 ms each. Then the older version stopped at the first step of the first program: one of the kernel's own accesses, some time before, had got no answer. The processor tells that late and without an address. All registers that the kernel uses are in the maker's files, so it is a place that does not answer at that moment. `NOTE=1` writes down where such an error is noticed and goes on.

## Test it without a phone
On a Mac with an Apple processor `./virtual/test.sh` runs the same kernel in half a minute, with the chips of the phone played by [virtual.c](virtual/virtual.c) as far as the kernel talks to them. It finds mistakes in the logic. What the real chips do is known only when the phone has done it.

## What it found out about the phone
All numbers are read or tried on the real phone, December 28, 2026.

| | |
| --- | --- |
| Where the code lands | `0x80000`, at level EL1, memory protection and caches off |
| First register | the address of the device tree, `0x2500000` |
| Clock | 19.2 MHz, `cntfrq_el0` is right |
| Watchdog | `0xf9017000`: calm it `+4`, on `+8`, first time `+0x10`, second time `+0x14`, counts at 32765 Hz |
| Picture memory | `0x3400000`, 1440 x 2560 dots, 3 bytes each in the order blue, green, red, 4320 bytes a line |
| Send the picture | write 1 to `0xfd90201c`. The screen has a memory of its own and keeps the picture |
| It has arrived | bits 8 and 9 of `0xfd901014`, one for each half. Clear them at `0xfd901018` first |
| Beware | a second picture sent before the first has arrived comes out slanted, and so do all after it |
| The other cores | the firmware has no PSCI, its answer to a question about the version is 65535.65534 |
| Tell the firmware where they start | `smc` with `0x02000111`, six arguments: address, mask of cores, mask of groups, and a list in memory with 1, `0xffffffff` and 3 (64 bits, first start). The list has 32-bit words. The 64-bit form `0x42000111` is refused with -1 |
| Switch core n on | at `0xf908b000 + n * 0x10000`, see `steps` in [cores.S](cores.S). The shared cache must be on, bits 28 and 9 of `0xf900d014` |
| Switch a core off | hold the lock `0xfd484380` with the value `0x10` + core, set its power controller at `0xf9089000 + n * 0x10000`, then `smc` with `0x82000102`. An interrupt brings it back at the address given with flag 5 instead of 3 |
| Alarms | seven of them from `0xf9020000` on, one for each core: `0xf9021000`, `0xf9023000`, `0xf9024000`, `0xf9025000`, interrupts 41 to 44 |
| Interrupts | GICv2, `0xf9000000` and `0xf9002000` |
| Battery | on the second power chip, reached through the channel at `0xfc4cf800`. The gauge shows its memory in a window at `0x4440`, voltage and current are at `0x5cd` in it |
| Supply n of the first power chip | bit 7 of `0x4046 + (n - 1) * 0x100`. When our kernel starts, it is set for 30 and not for 22 |
| Second watchdog | in the first power chip: how long `0x854` and `0x855`, what it does then `0x856`, on `0x857`, calm it `0x858` |
| Touch chip | Synaptics S3718, at address `0x70` of the bus at `0xf9924000`. Pin 96 starts it anew, pin 77 is low when it has something to say, pin 38 switches its 1.8 V, supply 22 is its 3.1 V |

**Where these facts come from.** Tried on the phone, all but the second watchdog. We knew where to look from the device tree of the phone and from the patches of [Second Shift](https://github.com/youngharold/second-shift), which took the numbers from the kernel that Google published for this phone. We took over addresses and values, no code.
