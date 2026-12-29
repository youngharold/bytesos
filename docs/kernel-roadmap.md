# The way of the Bytes Kernel

[The Bytes Kernel](kernel.md) says what it is and why. This page says what comes next, in which order, and how we know that a step is done. Whoever works on the kernel, a person or an agent, takes **the first open step in the list below** whose needs are met.

**Paused since December 28, 2026.** First BytesOS becomes something you can use every day, on a Linux kernel with our own system on top. Then the work here goes on at the list below, with many more hands. The pieces that work stay in the repository, and their tests keep running. [How to go on](../kernel/CONTINUE.md): what works, where the work stopped, the next steps and the traps.

Everything leads to one sentence: *copy yourself*. You plug the phone into another machine, say it, and an hour later BytesOS runs there on its own kernel.

## One kernel, two roads
**Computers come first, the phone second.** The parts of an ordinary computer are described in open papers, and a virtual one can be started hundreds of times in an hour. The phone has parts without papers, there is one of it, and each try takes minutes. So a new piece is built and proven on a virtual computer, goes to a real old one, and then to the phone.

**Most of the work is drivers.** In Linux 6.9 the code of the drivers is [76 times larger](https://os.inf.tu-dresden.de/Studium/OSC/SS2026/L12-Drivers.pdf) than the code of the kernel itself. We cannot write all that by hand, and we do not want to. We write the few that nearly every machine shares, keep each one in a room of its own, and make it easy for an agent to write the next.

## Next pieces of work
| | Piece | Done when | Needs |
| --- | --- | --- | --- |
| 1 | The first real computer starts it from the plug, [hold B](plug.md#the-first-try-of-our-own-kernel) | logo, button, key and restart, with a photo of what it wrote | an old computer, the phone |
| 2 | **Works with virtual computers, December 28, 2026.** A network card for virtual computers, as a program with one right | it answers a packet from home, and ten thousand of them without losing its place. [Seventy thousand](kernel.md#a-network-card-in-a-virtual-computer) | |
| 3 | **Works with virtual computers, December 28, 2026.** The way a driver gets memory for its device | a driver that gives its device a wrong address is refused, and the test proves it | 2 |
| 4 | **Works with virtual computers, December 28, 2026.** A driver that dies is started again | the network driver is ended a hundred times during one transfer, and the transfer arrives whole | 2, 3 |
| 5a | The wired cards of old computers, Intel first (82540 and 82574 with their families). Virtual computers have these two as well | the tests of 2, 3 and 4 pass with them on virtual computers | 4 |
| 5b | The same on real ones, then Realtek | the same tests on a real computer | 1, 5a |
| 6 | The talk with home over that card | home sees the same description of the computer as with the scaffolding | 5a |
| 7 | Disks, to read only | every disk is listed with its size, and no write can leave the kernel | 3 |
| 8 | On the phone: the second watchdog, then programs, then a finger | twenty starts in a row without a hang, and a finger presses the button | the phone |
| 9 | On the phone: what waiting costs | measured at the battery, with the cable off, next to 0.8 W of the scaffolding with the screen off | 8 |

## Stage 1: real hardware
What works only in virtual machines does not count yet.

| Step | Done when |
| --- | --- |
| 1.1 One real old computer | piece 1 |
| 1.2 Five different ones | what each of them did is in the [book of computers](../computers/README.md), and all five start |
| 1.3 The phone, without a hang | piece 8 |
| 1.4 Sleep that is measured | piece 9, and a computer at the wall plug |

## Stage 2: what everything else stands on
| Step | Done when |
| --- | --- |
| 2.1 **Rights that can be handed on and taken back.** Today a program gets its rights at the start and keeps them | a program loses a right while it uses it, and the next try is refused |
| 2.2 **Drivers are programs.** Each one reaches the registers of its one device, its signal, and memory that the kernel gave it for this device | pieces 2 and 3 |
| 2.3 **A device cannot write where it wants.** Newer computers have a guard for that between device and memory, old ones do not. There the kernel itself hands every address to the device and the driver never can. Before a system hands over to another, every device is told to stop: [why](plug.md) | stray packets are counted at every change of systems, and the count is zero |
| 2.4 **A driver may die** | piece 4 |
| 2.5 **Messages are cheap.** For comparison, [seL4 publishes](https://sel4.systems/performance.html) 419 cycles for a call and 431 for its answer on an ARM Cortex-A57, and 794 and 654 on an Intel Haswell | ours are measured the same way, on the phone and on a computer, and written next to these |
| 2.6 **The form for programs grows**: larger memory, shared buffers, vector instructions, calls between programs | the network driver and one real program are written in it, and their speed is written next to the same thing in C |
| 2.7 **A language that rules out most memory mistakes** for the new parts of the kernel, with a small part that is allowed to do dangerous things. [Asterinas](https://arxiv.org/abs/2506.03876) has shown that a whole kernel can be built that way | the first part is replaced and all tests pass |

## Stage 3: a computer that works with its home
At the end of this stage the plug starts the Bytes Kernel first, and the scaffolding is only there if that fails.

| Step | Done when |
| --- | --- |
| 3.1 Wired network cards | piece 5. After that, whichever card stands most often in the book of computers |
| 3.2 The talk: addresses that every card gives itself, packets, connections, and the same encrypted door as today. **We write no ciphers of our own.** We take published code that was proven right and whose licence fits | home cannot tell from outside which of the two kernels answers |
| 3.3 The description of the computer | piece 6 |
| 3.4 Disks: the common SATA, NVMe and older ones. Reading first. Writing is one single right, for one disk, once, after the owner's yes | `tools/install-test.sh` passes with our kernel, power cuts included |
| 3.5 USB: keyboards, and the phone on the cable as a network card | `tools/plug-test.sh` passes with our kernel |
| 3.6 First in the menu of the plug | the same five real computers as in 1.2 do it without the scaffolding |

## Stage 4: a model on the kernel
| Step | Done when |
| --- | --- |
| 4.1 Large files lie in the memory once, in large pages, and several programs read them | a file of 500 MB is there once, and the map for it is small |
| 4.2 Programs use all processors and the wide registers | the result is right on 1, 2, 4 and 8 processors |
| 4.3 The model runs as a program with one right: to answer | it gives the same answers as the program we use today |
| 4.4 Speed and energy | words per second and energy per word are written next to the scaffolding, on the same machine |

That it can be done has been shown: [NightRun](https://www.cnx-software.com/2026/07/30/nightrun-uefi-application-boots-a-local-llm-on-raspberry-pi-5-and-x86-pcs-without-an-os/) answers without an ordinary system, on top of the computer's firmware. We also read the warnings. In [one project](https://www.techradar.com/pro/developer-deletes-linux-to-make-ai-run-up-to-54-percent-faster-but-most-of-the-speed-boost-never-needed-linux-gone) most of the gain in speed was possible with Linux as well. So we expect little from the kernel alone, measure every part by itself, and look for the savings where the machine waits.

## Stage 5: the phone
| Step | Done when |
| --- | --- |
| 5.1 Buttons, battery, charger, heat. They come before everything that runs for hours | it charges no further than the owner's limit and goes slower before it gets hot |
| 5.2 The cable: a drive, a keyboard and a network card | a computer starts from the phone while the Bytes Kernel runs on it |
| 5.3 Its storage, to read only, then one place of its own | it keeps its log and its rights through a power cut, and everything else on the storage is the same as before |
| 5.4 Wi-Fi. The chip does most of the work itself. OpenBSD's [driver](https://github.com/openbsd/src/blob/master/sys/dev/ic/bwfm.c) for this family has about 5,900 lines and knows this chip by its number. The chip's own software comes from the phone and is never in our repository | home reaches the phone for a day, through sleep and a restart of the router |
| 5.5 **The microphones.** They hang on a sound chip (WCD9330), which hangs on a bus of its own (SLIMbus), which belongs to a small processor for sound. So three drivers. We build them on the scaffolding first, because the model that turns speech into text is ready there | a sentence is recorded, its noise is measured, and it arrives as text. The screen shows whenever the microphone listens, and without that right no program hears anything |
| 5.6 Motion, light, vibration | the screen turns, as it does today |
| 5.7 The scaffolding goes | the phone does its daily job for a month on the Bytes Kernel alone |

## Stage 6: the agent does it
| Step | Done when |
| --- | --- |
| 6.1 It writes a program | asked for in one sentence, checked and running without help. It may take a day |
| 6.2 It writes a driver for a virtual device that we have invented, from its description | the driver passes tests that the agent has not seen |
| 6.3 It writes a driver for a real part that nobody has prepared: start, read the log, change, start again, under the watchdog and without touching the storage | it works, and what it learned is in the open book |
| 6.4 **Copy yourself** | one sentence, one hour, another machine |

## How we stay on the way
1. **One step at a time**, the first open one whose needs are met. What comes to mind meanwhile is written into this page and not built.
2. **Done means tested.** The test is in the repository, it has run on real hardware where there is some, and the numbers are written down. Until then a step is called *works with virtual computers*.
3. **After two tries that failed, look first** at how others solved it. The third try begins with what was found.
4. **First virtual, then from memory, never on the storage** before the owner has said yes.
5. **Each step carries something that can be seen.** No foundation without a house on it.
6. **Nothing may cost power while it waits.** Every step is measured before and after.
7. **A harmful program for every new right.** What a program may not do is tried by a program.
8. **Nothing is copied from Linux or Unix.** We read papers, the makers' files and other people's drivers to learn how a part behaves, and write our own.
