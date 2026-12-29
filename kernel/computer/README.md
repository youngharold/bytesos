# Bytes Kernel on an ordinary computer (x86-64)

What it is and where it goes: [docs/kernel.md](../../docs/kernel.md). What it shares with the phone: [the core](../core/README.md).

**State, December 28, 2026: it runs in virtual computers (QEMU 10), started by UEFI (OVMF) and by an old BIOS (SeaBIOS). It has not been started on a real one.** It asks the firmware where the screen is, how fast the clock runs and what its tables say, and sends it away. From then on it is alone: its own map, its own interrupts, the logo, and the same checked programs as on the phone. A person can press the button of the program with the keyboard or the mouse. It writes a log to the first serial port. It contains no code for drives, so it cannot change any.

## Try it
You need clang, or GCC on a computer with such a processor, and python3. For the virtual computer you need Docker and an image with `qemu-system-x86_64`, OVMF, SeaBIOS, `mtools` and `grub-mkimage`, its name goes into `QEMU`. [The builder of the plug](../../tools/plug.Dockerfile) has all of it.

1. `PRESS=4 ./build.sh` makes `out/kernel.efi`, about 1.5 MB, almost all of it the logo. The same file starts both ways.
2. `./run.sh` starts it by UEFI, `OLD=1 ./run.sh` by an old BIOS. The log is `out/run.txt`. With `PICTURE_AT=6` the screen after 6 seconds is `out/run.ppm`. `KEYS="sendkey spc"` types on its keyboard.
3. `./test.sh` does everything at once in about a minute and a half: 165 checks in 36 virtual computers.

There is no linker for this processor on many machines, so [efi.py](efi.py) puts the compiled parts together, 99 lines.

## The two ways to start
| | |
| --- | --- |
| UEFI | the firmware starts us as one of its programs, [main.c](main.c) |
| An old BIOS | a loader puts us into the memory and jumps to [old-start.S](old-start.S). Its table says where the screen is. The file has the documented head that every loader for old computers knows (the "boot protocol" of Linux, 32 bits), so GRUB starts it with the command `linux`. We measure the clock with the oldest timer there is. On a processor with only 32 bits the computer starts again without a word |

## On a real computer
[The plug](../../docs/plug.md#the-first-try-of-our-own-kernel) carries this kernel, built with `TRY=1`: it runs for 60 seconds instead of 5, and what it writes into the log is on the lower half of the screen as well. This is the only version of BytesOS that shows more than the logo, because there is no other way to hear from an old computer. Tap B while the plug starts.

## Keys and mouse
[keys.c](keys.c) speaks with the old keyboard chip (i8042). Built-in keyboards of laptops hang on it, and most of their touchpads, which speak like a simple mouse. Space or Enter is a finger on the button, so is a click on it. Esc ends everything. Most firmware lets a USB keyboard look like an old one only until we send it away, so USB comes later. Where the chip does not call us, we look every 10 ms.

## What old computers are like
| | |
| --- | --- |
| Clock | many processors before about 2008 change the speed of their clock, or do not promise that it is even. Then we use the clock of the firmware (ACPI, 3.58 MHz) |
| Alarm | the alarm of many old processors may stop while they halt. Where the processor does not promise that it goes on, we do not halt and wait awake. That costs energy, but it always ends |
| Map with five levels | when the firmware uses one, we keep the five levels. Tried with a start of our own that switches them on, because the virtual firmware uses four |
| Processor cannot mark data | then "nothing in here is ever run" does not count. The check of the programs is the first wall, it does not need that |
| Screen | from 640 x 400 on, 2, 3 or 4 bytes for a dot. The logo gets smaller, the button moves up |
| Memory | tried with 64 MB (old BIOS) and 128 MB (UEFI) |
| More processors | they are counted. We use one, the others keep sleeping |

## Other devices
A network card or a disk controller that the loader or the firmware left running can go on writing into the memory, when a packet comes for example. So before anything else runs we take that right from every device ("bus master" in the PCI command register), [devices.c](devices.c). The screen and the bridges keep it. With an old BIOS the USB ports keep it as well, because many BIOSes make a USB keyboard look like an old one through them, in memory of their own. A restart brings everything back.

## A network card
In a virtual computer that has a "virtio" network card, a [driver](../programs/network.txt) and a [program that speaks](../programs/talk.txt) are started as well. How the two are kept apart from the kernel: [a driver is a program](../core/README.md#a-driver-is-a-program). `HOME_="ping=1000 send=100" ./run.sh` puts such a card in, and [home.py](home.py) is at the other end of its cable. We use the card if it has the registers of version 1 and signals of its own (MSI-X), otherwise the log says why not. Cards of real computers come next.

The driver may die at any moment, it is started again. `KILL=100 ./build.sh` makes a kernel that ends it a hundred times while a file arrives, `SICK=1` one whose card gives up after every 500 packets.

It answers "who has this address?" and echoes, and it receives a file. There is no encryption and no way to ask it for anything else.

## It always ends
A computer that hangs needs somebody at its power button, so there is always something that ends it:

- While the firmware is still there, its own watchdog starts the computer again after 60 seconds.
- From an old BIOS, before our tables stand, any fault starts it again.
- From then on a fault writes its report, and the computer starts again. In the version for the plug it leaves 10 to 40 seconds to read it.
- At the start the alarm must call once, otherwise we stop there. Every wait for a chip has a limit in time.

## How it differs from the phone
| | |
| --- | --- |
| Map | four levels, or five. The kernel lies in the lower half, programs in the upper half. A page of nothing lies below each stack |
| Walls | the processor is told never to run or read a page of a program while the kernel works, that a program may not look at the clock or at our tables, and that "only read" counts for the kernel as well. Everything that we do not use is off: the two fast ways into a kernel, registers for numbers with a point, counters. Where a processor is too old for one of these, the rest still stands |
| Questions of a program | `int 0x40`, its end is `int 0x41`. Real interrupts below 0xf0 are held back by the interrupt chip, so none of them can look like a question |
| Alarm | the timer of the processor, measured against the clock at the start. Our kernel sets it only when there is something to wake up for. Besides it only the keyboard chip and a network card can call us |
| Stack full | the report comes from a second stack |
| Harmful programs | the same nine as on the phone, and eleven bad drivers for the network card. Of the nine, eight are refused or stopped, with the same words. All eleven drivers are stopped. The ninth only runs in a circle: it gets its turns, and the others get theirs |
| Code that was never checked | 32 pieces, see [walls.S](walls.S). The processor and the kernel stopped 31. The virtual one does nothing at `invd` instead of refusing it, as the manual says a real one does. On a processor like those of 2006 two more go through: a program could ask where our tables are, but not read them |

## What is missing
- Only one processor is used. Starting the others comes later.
- USB keyboards and mice.
- No numbers for speed or power: a virtual computer cannot give them.
- Sleep on processors without a steady alarm. Most of them could halt safely. We will allow it when we have measured it on real ones.

**Where the facts come from:** the UEFI and ACPI specifications, the boot protocol in the documentation of Linux, the manuals of Intel and AMD for the processor, Intel's data sheets for the interrupt chip (82093AA) and the timer (8254), IBM's description of the keyboard chip. They were tried in virtual computers, not yet on real hardware.
