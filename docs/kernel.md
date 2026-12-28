# The Bytes Kernel

The Bytes Kernel runs the machine, BytesOS runs on it. It is written from scratch. Nothing in it comes from Linux or Unix, and nothing runs underneath it.

**State, December 28, 2026: it starts on a Nexus 6P and has the machine to itself.** Its memory is protected, all four small processors run, a fault explains itself in words, and the logo is on the screen 17 ms after the first instruction. It keeps the watchdog quiet and writes a log that survives a restart. It cannot do anything else yet: no touch, no network, no programs. It is started from memory and changes nothing on the phone. The code is in [kernel/nexus-6p](../kernel/nexus-6p/README.md), about 700 lines.

The same kernel also starts on an [ordinary computer](../kernel/computer/README.md), so far only a virtual one. There it already runs [checked programs](../kernel/core/README.md) that are not part of it. On the phone they come next.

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
| K7 | The same kernel on a computer | a virtual one first, then a real old one | virtual ones done, December 28, 2026, started by UEFI and by an old BIOS, with keyboard and mouse: [106 checks](../kernel/computer/README.md). A real one is next, [from the plug](plug.md#the-first-try-of-our-own-kernel) |
| K8 | The cable | the phone is a drive, a keyboard and a network card with this kernel, see [the plug](plug.md) | |
| K9 | Storage and network | it keeps something, and answers over Wi-Fi | |
| K10 | A model on the kernel | it answers, with its energy measured | |
| K11 | The agent writes a program | asked in one sentence, checked and running without help. It may take a day | |
| K12 | The agent writes a driver | for a part that nobody has prepared | |
| K13 | The scaffolding goes | the phone does its daily job for a month on the Bytes Kernel alone | |
| K14 | Copy yourself | one sentence, one hour, another machine | |

## Who had parts of this idea before
- [Synthesis](https://academiccommons.columbia.edu/doi/10.7916/D8H420CR/download) (Pu, Massalin, Ioannidis, 1988): a kernel that writes the fitting machine code for a call while it runs.
- [seL4](https://sel4.systems/About/comparison.html): a small kernel in which everything hangs on rights, with a mathematical proof.
- [AgentsOS](https://arxiv.org/abs/2612.15688) (University of Macau, December 2026): a kernel for many agents at once. It checks the programs that agents write, translates them piece by piece and repairs them while they run. Its authors report several times less processor time and memory than the usual way on Linux. We have read the paper, not repeated the measurements.

We learn from what they published. No code was taken over.
