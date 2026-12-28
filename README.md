# BytesOS

An operating system for AI agents that runs on local models, on the hardware you already have.

Computing power is scarce and expensive, and drawers are full of phones and computers that still work. BytesOS gives them a new job in the age of AI agents: they watch, show, answer and do things for you, together, and use as little power as they can.

**Status: just begun. There is nothing to install yet.** What works today is the ground it stands on: a phone from 2015 with a current Linux kernel, in the sister project [Second Shift](https://github.com/youngharold/second-shift).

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

## What is planned
Nothing of this is built yet. The order is in the [roadmap](docs/roadmap.md).

- a start screen with widgets, made for a finger
- a phone that leaves its cable and is carried around the house
- an agent on a local model that you can ask, and that looks after the device
- BytesOS for old computers, first from a USB stick, so that nothing has to be erased to try it
- agents that work across all devices, with a yes from their owner on the phone
- a screen for a server, an extra display, later the smart home
- more phones

## Read more
- [Goals](docs/goals.md): what we measure every decision against
- [How it fits together](docs/architecture.md)
- [Roadmap](docs/roadmap.md)
- [Devices](devices/README.md): what runs where, and how to add one
- [Joining in](CONTRIBUTING.md)

## License
[GPL-2.0-only](LICENSE), like the Linux kernel. Firmware of a device belongs to its maker and is never part of this repository: each device uses its own copy.
