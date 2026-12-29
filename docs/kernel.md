# The Bytes Kernel

The Bytes Kernel runs the machine, BytesOS runs on it. It is written from scratch. Nothing in it comes from Linux or Unix, and nothing runs underneath it.

**State, December 28, 2026: it starts on a Nexus 6P and has the machine to itself.** Its memory is protected, all four small processors run, a fault explains itself in words, and the logo is on the screen 17 ms after the first instruction. It keeps the watchdog quiet and writes a log that survives a restart. It cannot do anything else yet: no touch, no network, no programs. It is started from memory and changes nothing on the phone. The code is in [kernel/nexus-6p](../kernel/nexus-6p/README.md), about 700 lines.

The same kernel also starts on an [ordinary computer](../kernel/computer/README.md), so far only a virtual one. There it already runs [checked programs](../kernel/core/README.md) that are not part of it, and one of them drives a [network card](#a-network-card-in-a-virtual-computer). On the phone they come next.

The daily work on that phone is still done by a system with a Linux kernel, [Second Shift](https://github.com/youngharold/second-shift). That is scaffolding. The Bytes Kernel takes over one part after the other, and then the scaffolding goes.

## Why a kernel of its own
Today's systems were made to keep finished programs for people who click on them. BytesOS is made for an agent that looks after the whole machine and writes the program that is needed at the moment it is needed. That changes what a kernel has to be good at:

- starting a program that nobody has seen before, thousands of times a day, without trusting it
- giving it exactly the rights for its job, and not one more
- letting the agent work on the hardware itself, drivers included, without one mistake bringing the machine down
- using no power while there is nothing to do

## How it is meant to work
Points 1, 2, 3 and 5 exist in their first and smallest form, see [the core](../kernel/core/README.md). The rest is the plan that the steps below test.

1. **A small core.** It knows five things: processors, memory, time, rights and messages. Everything else is a program, drivers too. A driver can reach the registers of its one device and nothing else.
2. **Rights, not users.** There is no administrator and no program that may do everything. A program holds a right for each thing it can touch, a file, a lamp, a network card. Who holds no right cannot even name the thing. Every right comes from the owner in the end, can be handed on in a smaller form, and can be taken back.
3. **Programs are checked, then turned into machine code.** The agent writes a program in a small form that the kernel can read. The kernel checks it in one pass: every access inside its memory, every jump to a place that exists, every call covered by a right. Only then it is translated into the machine code of this very processor and started. A program that fails the check never runs. The author does not have to be trusted, not even when it is our own agent.
4. **Repaired while it lives.** A program that stops at something missing is not thrown away. The agent is told where it stopped, supplies the part, and it goes on.
5. **Nothing ticks.** The processor sleeps until something happens. Every version is measured in energy per finished job, against the version before and against the scaffolding.
6. **The kernel keeps the promise, not the agent.** What cannot be undone needs the owner's yes, and the kernel asks for it. The record of what happened is written by the kernel, and no program can change it.
7. **As close to the machine as possible.** The first steps are written in the processor's own instructions. Above them comes a language that is compiled straight to machine code, without a system library, and that rules out most memory mistakes.

Faster, safer and more frugal than what exists is the aim. We claim it for a part when it has been measured there.

## "Copy yourself"
This is the sentence the whole plan is measured against. You plug the phone into another machine, say it, and go. An hour later BytesOS runs there.

For that, the agent has to do by itself what was done by hand for the first start on the Nexus: start a very small kernel from memory, read what it left behind, understand the hardware a little better, write the next part of a driver, start again. Two things make this harmless, and they came first: a **watchdog** that ends every attempt that hangs, and a **log that survives the restart**. The storage of the machine stays untouched until its owner says yes.

It copies itself only when its owner asks for it, and only onto devices whose owner agrees. It never spreads by itself.

## Programs for everybody
A program that one agent has written can be useful in a thousand other homes. So programs will be shared, with the list of rights they need, their tests, and what they cost in energy. The kernel that receives one checks it again by itself. It does not matter who wrote it or where it came from.

## Steps
What comes next, in which order, and how we know that a piece is done: [the way of the Bytes Kernel](kernel-roadmap.md).

| | Step | Finished when | State |
| --- | --- | --- | --- |
| K1 | First light | our code runs on the phone, its log survives, the watchdog brings the phone back | done, December 28, 2026 |
| K2 | The screen | the kernel draws by itself | done, December 28, 2026 |
| K3 | Memory with its protections and caches, faults that explain themselves, four processors | a fault on purpose gives a readable report | done, December 28, 2026: five kinds of faults, [what they say](../kernel/nexus-6p/README.md#memory-four-processors-faults-k3) |
| K4 | Time and sleep | the power it needs while it waits is measured and lower than with the scaffolding | cores went off and came back on the phone, power not measured. The current code has run on a virtual phone only |
| K5 | Touch and buttons | a finger moves something on the screen | the touch chip answered on the phone, no finger yet |
| K6 | Checked programs | a harmful program is refused, a good one runs at the speed of machine code | on an ordinary computer (virtual) and a virtual phone, not on the real one yet |
| K7 | The same kernel on a computer | a virtual one first, then a real old one | virtual ones done, December 28, 2026, started by UEFI and by an old BIOS, with keyboard and mouse: [165 checks](../kernel/computer/README.md). A real one is next, [from the plug](plug.md#the-first-try-of-our-own-kernel) |
| K8 | The cable | the phone is a drive, a keyboard and a network card with this kernel, see [the plug](plug.md) | |
| K9 | Storage and network | it keeps something, and answers over Wi-Fi | a wired card of virtual computers answers, December 28, 2026 |
| K10 | A model on the kernel | it answers, with its energy measured | |
| K11 | The agent writes a program | asked in one sentence, checked and running without help. It may take a day | |
| K12 | The agent writes a driver | for a part that nobody has prepared | |
| K13 | The scaffolding goes | the phone does its daily job for a month on the Bytes Kernel alone | |
| K14 | Copy yourself | one sentence, one hour, another machine | |

## A network card in a virtual computer
The driver is a program with one right: this card. It works with virtual computers (QEMU 10) only, no real card yet. How it is built: [a driver is a program](../kernel/core/README.md#a-driver-is-a-program).

What [test.sh](../kernel/computer/test.sh) tries: 70,000 echoes of all lengths up to 1,514 bytes come back as they were and none has to be asked for again. That is more than 65,536, where the card begins to count from zero. Of 6,023 packets with mistakes, cut, turned, meant for others, or with a right sum around nonsense, exactly the 445 that make sense after all are answered. During a flood of 20,000 packets echoes still come back, but most packets are dropped then. When the card says that it cannot go on, the driver starts it anew. While nothing comes, the processor sleeps. The kernel starts by UEFI and from an old BIOS, on two kinds of virtual boards. Once, by hand, we also let the network code of an ordinary Linux talk to it, 2,000 echoes, because our own test could have the same mistake as our program.

**A driver cannot give its card a wrong address.** Nothing in an old computer stands between a card and the memory, so a card that is told a wrong address writes over whatever lies there. Our driver says where in its own memory the buffers shall be, and the kernel writes the addresses after it has looked. Nine harmful drivers try to get around that: with the address registers themselves, with buffers that end outside, with numbers so large that they begin again at zero, with a buffer that is not in the table or longer than it is, by moving the buffers while the card has them, with the signal of the card, and with a mode in which the card would find its addresses in the memory of the driver. Each is stopped, and after them the good driver finds a working card. On an imagined card a driver that asks for anything did not get through in 20,000 lives, [the tests of the core](../kernel/core/README.md#tests).

What that does not cover: a card that does not do what it is told. Against that only the guard helps that newer computers have between cards and memory (IOMMU). We do not use it yet.

**A driver may die.** The kernel then takes the memory away from the card, makes it forget everything and starts the driver again. For the test the kernel ends the driver a hundred times while one file of 4 MB arrives: fifty times during its start, each time at another of the questions that it asks the kernel there, and fifty times later. The file arrives whole, which a sum over all its pieces in their order shows, and afterwards 1,000 echoes come back and none is asked for again. Home had to send 140 to 260 pieces a second time, of 4,096. By hand we did the same at 18 other choices of moments, with both ways to start: no file was damaged. A driver that falls ten times without carrying a packet stays off, and so does one that falls 300 times in an hour, so that it does not cost power for ever. The idea is older: [MINIX 3](https://minix3.org/docs/jorrit-herder/eurosys-aw06-abstract.pdf) ended its network driver again and again during a download of 512 MB in 2006.

What that does not cover: a card that hangs without saying so, and a driver that runs in a circle. It gets its turns like every other program and is not ended for that. Once the driver stays off, only a restart of the computer brings it back.

Where the facts come from:

| What | From |
| --- | --- |
| How the card is found and started, its registers, tables and signals | [Virtual I/O Device, version 1.2](https://docs.oasis-open.org/virtio/virtio/v1.2/virtio-v1.2.html), OASIS: 2.1, 2.7 (rings), 3.1.1 (order of the start), 4.1.4 and 4.1.5 (registers, signals), 5.1.4 to 5.1.6 (network card) |
| The table of signals in a card (MSI-X), the right to reach the memory | the PCI specification. It can be read in the papers of cards too, for example Intel's data sheet of the 82574 |
| Where a card writes to call the processor | Intel 64 and IA-32 Architectures Software Developer's Manual, volume 3, "Message Signalled Interrupts" |
| Addresses, packets, sums | RFC 8200 (IPv6), 4291 (addresses), 4443 (echo), 4861 (who has this address), 768 (UDP) |
| The kernel looks at what a driver tells its device, instead of trusting it | the idea is in [Nexus](https://www.usenix.org/legacy/events/osdi08/tech/full_papers/williams/williams_html/index.html) (Williams and others, 2008) |

## Who had parts of this idea before
- [Synthesis](https://academiccommons.columbia.edu/doi/10.7916/D8H420CR/download) (Pu, Massalin, Ioannidis, 1988): a kernel that writes the fitting machine code for a call while it runs.
- [seL4](https://sel4.systems/About/comparison.html): a small kernel in which everything hangs on rights, with a mathematical proof.
- [AgentsOS](https://arxiv.org/abs/2612.15688) (University of Macau, December 2026): a kernel for many agents at once. It checks the programs that agents write, translates them piece by piece and repairs them while they run. Its authors report several times less processor time and memory than the usual way on Linux. We have read the paper, not repeated the measurements.

We learn from what they published. No code was taken over.
