# Bytes Kernel on the Google Nexus 6P (`angler`)

What it is and where it goes: [docs/kernel.md](../../docs/kernel.md).

## Try it
You need a Nexus 6P whose start program is unlocked, a computer with Docker and `fastboot`, and a data cable. **It is started from memory. Nothing on the phone is changed.**

1. Get the tools and the device tree from [Second Shift](https://github.com/youngharold/second-shift): its build makes the container `second-shift-builder:1` and the file `msm8994-huawei-angler-rev-101.dtb`. The phone's start program wants to see a device tree before it hands over. Our kernel does not read it yet.
2. `DTB=path/to/msm8994-huawei-angler-rev-101.dtb ./build.sh`
3. Hold *volume down* and *power* until the start menu appears, connect the cable.
4. `./run.sh SERIAL`, with the number that `fastboot devices` shows.

The logo is on the screen 0.65 seconds after the first instruction, measured. Almost all of that goes into copying dots without caches, which is what comes next. After 20 seconds the kernel stops calming the watchdog on purpose, the watchdog restarts the phone, and its own system starts as always.

## Read what it wrote
The kernel writes its log to `0x1fe70000`, in the form that Linux knows as *ramoops*. The next system finds it there: on a phone with Second Shift it is `/sys/fs/pstore/console-ramoops-0`.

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
