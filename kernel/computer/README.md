# Bytes Kernel on an ordinary computer (x86-64, UEFI)

What it is and where it goes: [docs/kernel.md](../../docs/kernel.md). What it shares with the phone: [the core](../core/README.md).

**State, December 28, 2026: it runs in a virtual computer (QEMU 10, firmware OVMF). It has not been started on a real one.** The firmware starts it as a UEFI program. It asks the firmware where the screen is and how fast the clock runs, and sends it away. From then on it is alone: its own map, its own interrupts, the logo, and the same checked programs as on the phone. It writes a log to the first serial port. It does not touch any drive.

## Try it
You need clang, or GCC on a computer with such a processor, and python3. For the virtual computer you need Docker and an image with `qemu-system-x86_64`, OVMF and `mtools`, its name goes into `QEMU`.

1. `PRESS=4 ./build.sh` makes `out/kernel.efi`, about 1.5 MB, almost all of it the logo.
2. `./run.sh` starts it. The log is `out/run.txt`. With `PICTURE_AT=6` the screen after 6 seconds is `out/run.ppm`.
3. `./test.sh` does everything at once in about half a minute: 25 checks in nine virtual computers.

There is no linker for this processor on many machines, so [efi.py](efi.py) puts the compiled parts together, 87 lines.

## How it differs from the phone
| | |
| --- | --- |
| Map | four levels. The kernel lies in the lower half, programs in the upper half. A page of nothing lies below each stack |
| Walls | the processor is told never to run or read a page of a program while the kernel works, that a program may not look at the clock or at our tables, and that "only read" counts for the kernel as well. Everything that we do not use is off: the two fast ways into a kernel, registers for numbers with a point, counters. Where a processor is too old for one of these, the rest still stands |
| Questions of a program | `int 0x40`, its end is `int 0x41`. Real interrupts below 0xf0 are held back by the interrupt chip, so none of them can look like a question |
| Alarm | the timer of the processor, measured against the clock at the start. Our kernel sets it only when there is something to wake up for. All other sources of interrupts are held back |
| Stack full | the report comes from a second stack |
| Harmful programs | the same nine as on the phone. Eight are refused or stopped, with the same words. The ninth only runs in a circle: it gets its turns, and the others get theirs |
| Code that was never checked | 32 pieces, see [walls.S](walls.S). The processor and the kernel stopped 31. The virtual one does nothing at `invd` instead of refusing it, as the manual says a real one does |

## What is missing
- Only one processor is used. Starting the others comes later.
- No finger, mouse or keyboard yet. `PRESS=4` presses the button in a test.
- On a computer whose firmware uses a map with five levels it writes a line into the log and gives the computer back to the firmware.
- The log line "clock steady" says whether the processor promises an even clock. Where it does not, times can be wrong. We do not handle that yet.
- No numbers for speed or power: a virtual computer cannot give them.

**Where the facts come from:** the UEFI specification for the places in the firmware's tables, the manuals of Intel and AMD for the processor. They were tried in the virtual computer, not yet on real hardware.
