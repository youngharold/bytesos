# BytesOS

[bytesos.org](https://bytesos.org)

An operating system for AI agents that runs on local models, on the hardware you already have.

Computing power is scarce and expensive, and drawers are full of phones and computers that still work. BytesOS gives them a new job in the age of AI agents: they watch, show, answer and do things for you, together, and use as little power as they can.

**Status: just begun. There is no release to install yet.** What works today: the first version of our own kernel starts on a Nexus 6P, and our [start screen](start/README.md) does its first job there every day.

Reading this for somebody else? [AGENTS.md](AGENTS.md) has the facts in short.

<img src="docs/start.png" alt="Sample of the start screen: a large clock, All 37 work, and on the right At home, Websites, This device and Ask" width="640">

## The goal
**As much useful AI work as possible from every watt.** Efficiency and output are measured together, on real hardware, for every version.

You start your machine with BytesOS instead of Windows or a Linux desktop, and an agent looks after everything on it.

- **It is the operating system itself**, on phones and on computers, not a program on top of another one.
- **Its own kernel, from scratch.** The [Bytes Kernel](docs/kernel.md) is neither Linux nor Unix. It is made for an agent that writes the program for the job when it is needed, and for never having to trust that program.
- **The model runs at home.** A strong machine runs it itself. A weak one uses the model of a stronger machine in the same house.
- **Plug it in, and it joins.** Any hardware is the aim. Machines with other systems are part of the house too: BytesOS works with them over the network.
- **Yours means yours.** You bought it, so you decide what runs on it. No account, no permission, nobody listening in. Open for good: read it, change it, hand it on.
- **You have the last word.** You see what the agent did, can undo it where that is possible, and say yes before anything important.

## What works today
Measured on a Nexus 6P. The details are in the [results of Second Shift](https://github.com/youngharold/second-shift/blob/main/docs/results.md).

| | |
| --- | --- |
| [Bytes Kernel](docs/kernel.md) | first version: starts from memory with nothing underneath, drives the screen, writes a log that survives a restart |
| For the daily job | still a Linux kernel, from the sister project [Second Shift](https://github.com/youngharold/second-shift). It is scaffolding until ours can do the same |
| Its first job | watches 37 machines and websites, and shows them on its screen |
| Power when idle, screen off | 0.8 W, at the first start 1.2 W |
| After a crash or a freeze | back at work by itself |
| Start screen | works by finger, turns with the phone, 9 MB, no other software |
| Battery | charges only to the limit you set, so that it lasts for years |
| [The plug](docs/plug.md) | the phone shows itself to a computer as a drive, a keyboard and a network card. Virtual computers start BytesOS from the same drive in about 15 seconds, and their disks stay locked. No real old computer has tried it yet |
| [Copy yourself](docs/plug.md#copy-yourself) | the phone puts BytesOS on such a computer alone, after a yes on its screen. It gives it the Wi-Fi and its small AI, lets go, and finds it again when it has started from its own disk. Works with virtual computers |
| [Work for an old computer](docs/work.md) | a computer that runs BytesOS from its own disk takes programs from your home and runs them locked in. A virtual one with a processor of 2008 answers questions with a small AI model, also [straight from a stick](docs/plug.md#at-its-own-screen-without-a-second-computer) |
| [Try it](docs/plug.md#at-its-own-screen-without-a-second-computer) | `tools/try.sh` shows a virtual old computer in your browser. Put BytesOS on its disk, start it, ask its AI. No stick and no old computer needed |
| [Save the files of a computer that does not start](docs/plug.md#saving-the-files-first) | BytesOS reads the disk of a broken Windows without changing it, says in plain words [what is wrong with that Windows](docs/plug.md#checking-a-windows-that-does-not-start), and copies what people have there onto a USB drive or to your home, after a yes at that computer. Tested with virtual computers and disks that we made and broke ourselves, not yet with a real one |
| [Programs that an AI writes for you](docs/programs.md) | say what you need, and a few minutes later it is on the screen of the phone, or of an old computer. The program runs in a locked room and sees nothing of the device. Works on a real phone, tested with virtual computers. The phone can give its programs to the computer that it has started |
| [A server's screen](https://github.com/youngharold/second-shift/blob/main/docs/server.md) | the phone beside your server shows how busy and warm it is, and each of its disks: how full, how warm, and what is wrong with it. It can stay on. Works on a real phone, with a Mac, a Linux and a copy of what an Unraid server writes down. Not yet on a real Unraid server |
| [The screen of another computer](docs/display.md) | look at it, work there with a finger, or leave the phone beside your keyboard as one more display. Encrypted when the other side can. A page of text scrolls with about 20 pictures a second. Works on a real phone, with virtual computers, not yet with a Mac or a real Linux desktop |
| Agent | first step: answers questions about the house with a language model on another computer at home. It can only look |

## What is planned
The order is in the [roadmap](docs/roadmap.md).

- **"Copy yourself"**: plug the phone into another machine, say it, and come back an hour later. Everything else leads there
- **It learns every machine once**: it looks for itself, asks a larger model when it is stuck, and passes on what it found, if you want that. [How](docs/learning.md)
- more widgets
- a phone that leaves its cable and is carried around the house
- an agent that does things, not only answers, and asks its owner first
- BytesOS moves into the old computer: once it runs there by itself, you unplug the phone
- your TV, your console, your router: locked by their maker or given up, they are still yours
- agents that work across all devices, with a yes from their owner on the phone
- the smart home
- more phones

## Read more
- [Goals](docs/goals.md): what we measure every decision against
- [The Bytes Kernel](docs/kernel.md): why and how, and [its way](docs/kernel-roadmap.md) from here to "copy yourself"
- [How it fits together](docs/architecture.md)
- [How it learns a machine](docs/learning.md)
- [Small programs that an AI writes for you](docs/programs.md)
- [The screen of another computer](docs/display.md), or one more display for it
- [Lights and plugs](docs/lights.md) over your own network, without a company in between
- [TVs](docs/tv.md) of the house: off, on, louder and apps, so far only tested with pretended ones
- [A lock](docs/lock.md) for a device that lies in the kitchen
- [Roadmap](docs/roadmap.md)
- [Small models on the device itself](docs/small-models.md): what an old phone can do, measured
- [Devices](devices/README.md): what runs where, and how to add one
- [Joining in](CONTRIBUTING.md)

## License
[GPL-2.0-only](LICENSE). Firmware of a device belongs to its maker and is never part of this repository: each device uses its own copy.
