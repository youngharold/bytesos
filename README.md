# BytesOS

An open system for AI agents that runs on the hardware you already have.

Computing power is scarce and expensive, and drawers are full of phones and computers that still work. BytesOS gives them a new job: they watch, show, answer and do things for you, together, and use as little power as they can.

**Status: just begun. There is nothing to install yet.** What works today is the ground it stands on: a phone from 2015 with a current Linux kernel, in the sister project [Second Shift](https://github.com/youngharold/second-shift).

## The goal
Plug it in, and it joins. Any hardware, next to any system.

- **On an old phone** BytesOS is the whole system: kernel, battery care, screen, touch.
- **On Windows, macOS and Linux** it is a program next to everything else. Nothing has to be replaced.
- **The agents** work across all of them. The thinking happens where there is power for it, the small devices listen, look and show.
- **The owner decides.** An agent does what it was allowed to do, asks before anything important, and writes down what it did.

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
- the same start screen as a program on Windows, macOS and Linux
- agents that work across all devices, with a yes from their owner on the phone
- a screen for a server, an extra display, later the smart home
- more phones, and old computers

## Read more
- [Goals](docs/goals.md): what we measure every decision against
- [How it fits together](docs/architecture.md)
- [Roadmap](docs/roadmap.md)
- [Devices](devices/README.md): what runs where, and how to add one
- [Joining in](CONTRIBUTING.md)

## License
[GPL-2.0-only](LICENSE), like the Linux kernel. Firmware of a device belongs to its maker and is never part of this repository: each device uses its own copy.
