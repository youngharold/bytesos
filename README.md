# BytesOS

[bytesos.org](https://bytesos.org)

An operating system for AI agents that runs on local models, on the hardware you already have.

Computing power is scarce and expensive, and drawers are full of phones and computers that still work. BytesOS gives them a new job in the age of AI agents: they watch, show, answer and do things for you, together, and use as little power as they can.

**Status: just begun. There is no release to install yet.** What works today: a phone from 2015 with a current Linux kernel, from the sister project [Second Shift](https://github.com/youngharold/second-shift), and on it the first version of our own [start screen](start/README.md).

<img src="docs/start.png" alt="Sample of the start screen: a large clock, All 37 work, and on the right At home, Websites, This device and Ask" width="640">

## The goal
**As much useful AI work as possible from every watt.** Efficiency and output are measured together, on real hardware, for every version.

You start your machine with BytesOS instead of Windows or a Linux desktop, and an agent looks after everything on it.

- **It is the operating system itself**, on phones and on computers, not a program on top of another one. Inside is a Linux kernel, as in Android.
- **The model runs at home.** A strong machine runs it itself. A weak one uses the model of a stronger machine in the same house.
- **Plug it in, and it joins.** Any hardware is the aim. Machines with other systems are part of the house too: BytesOS works with them over the network.
- **The owner decides.** You see what the agent did, can undo it where that is possible, and say yes before anything important.

## What works today
Measured on a Nexus 6P. The details are in the [results of Second Shift](https://github.com/youngharold/second-shift/blob/main/docs/results.md).

| | |
| --- | --- |
| Kernel | Linux 7.4, from the phone's own storage |
| Its first job | watches 37 machines and websites, and shows them on its screen |
| Power when idle, screen off | 0.8 W, at the first start 1.2 W |
| After a crash or a freeze | back at work by itself |
| Start screen | first version: works by finger, draws by itself, 6 MB, no other software |
| Agent | first step: answers questions about the house with a language model on another computer at home. It can only look |

## What is planned
Nothing of this is built yet. The order is in the [roadmap](docs/roadmap.md).

- more widgets, and a keyboard on the screen
- a phone that leaves its cable and is carried around the house
- an agent that does things, not only answers, and asks its owner first
- BytesOS for old computers: [plug the phone in](docs/plug.md), the computer starts from it, and once BytesOS runs there by itself you unplug the phone
- agents that work across all devices, with a yes from their owner on the phone
- a screen for a server, an extra display, later the smart home
- more phones

## Read more
- [Goals](docs/goals.md): what we measure every decision against
- [How it fits together](docs/architecture.md)
- [Roadmap](docs/roadmap.md)
- [Small models on the device itself](docs/small-models.md): what an old phone can do, measured
- [Devices](devices/README.md): what runs where, and how to add one
- [Joining in](CONTRIBUTING.md)

## License
[GPL-2.0-only](LICENSE), like the Linux kernel. Firmware of a device belongs to its maker and is never part of this repository: each device uses its own copy.
