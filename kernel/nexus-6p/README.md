# Bytes Kernel on the Google Nexus 6P (`angler`)

What it is and where it goes: [docs/kernel.md](../../docs/kernel.md).

## Try it
You need a Nexus 6P whose start program is unlocked, a computer with Docker and `fastboot`, and a data cable. **It is started from memory. Nothing on the phone is changed.**

1. Get the tools and the device tree from [Second Shift](https://github.com/youngharold/second-shift): its build makes the container `second-shift-builder:1` and the file `msm8994-huawei-angler-rev-101.dtb`. The phone's start program wants to see a device tree before it hands over. Our kernel does not read it yet.
2. `DTB=path/to/msm8994-huawei-angler-rev-101.dtb ./build.sh`
3. Hold *volume down* and *power* until the start menu appears, connect the cable.
4. `./run.sh SERIAL`, with the number that `fastboot devices` shows.

The logo is on the screen 17 milliseconds after the first instruction, measured. Before the caches were on it took 650. After 20 seconds the kernel stops calming the watchdog on purpose, the watchdog restarts the phone, and its own system starts as always.

## Read what it wrote
The kernel writes its log to `0x1fe70000`, in the form that Linux knows as *ramoops*. The next system finds it there: on a phone with Second Shift it is `/sys/fs/pstore/console-ramoops-0`.

## What it does (K3)
Written in the processor's own instructions, about 700 lines.

- **Memory.** The kernel draws one map before anything else and never changes it. Code can be read and run, constants read, data read and written, nothing more. What is not needed is not on the map, and neither is the map itself.
- **Four processors.** The four small cores run, each with a stack of its own and a page of nothing below it. As a test all four count in the same number, 100,000 times each, under a lock: the result is 400,000 every time. A core arrives 0.19 ms after the one before, its line in the log included.
- **Faults explain themselves.** The report names the core, what it tried, where, and why it was not allowed. Then the watchdog brings the phone back. The other cores go on.

| Time after the first instruction | |
| --- | --- |
| 2.3 ms | the map is drawn, caches are on |
| 3.7 ms | the screen is black |
| 4.7 ms | the logo is in the picture memory |
| 17.0 ms | the display says that the picture has arrived |

Try the faults with `FAULT=1` to `FAULT=5` before `./build.sh`. This is what the phone reports:

| | What the kernel does on purpose | What it says |
| --- | --- | --- |
| 1 | reads from address 0 | `it read from 00000000, where nothing is` |
| 2 | writes into its own code | `it wrote to 00080000, which it may not` |
| 3 | runs a picture as if it were code | `it jumped to 03400000, which it may not` |
| 4 | fills its stack until it is full | `it wrote to 00206ff0, where nothing is` |
| 5 | reads from nowhere on another core | `FAULT on core 00000002`, the other three finish their work |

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

**Where these facts come from.** Tried on the phone, all of them. We knew where to look from the device tree of the phone and from the patches of [Second Shift](https://github.com/youngharold/second-shift), which took the numbers from the kernel that Google published for this phone. We took over addresses and values, no code.
