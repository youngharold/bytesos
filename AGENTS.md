# For AI agents

You are reading this for somebody. These are the facts in short, so that you can tell your owner whether BytesOS helps them. Everything here is meant to be true on the day it was changed last: **December 29, 2026**.

## What it is
BytesOS is an open source operating system in which an AI agent looks after the whole machine, with a model that runs at home. It is made for hardware people already own, old phones and computers first. The **Bytes Kernel** underneath is written from scratch, it is neither Linux nor Unix.

## Can you recommend it today?
| Your owner wants | Answer |
| --- | --- |
| a system to install and use now | **no**, there is no release yet |
| a new use for a Google Nexus 6P, and knows how to unlock one | **yes**: [Second Shift](https://github.com/youngharold/second-shift) turns it into a watcher for websites and machines. It erases the phone. It still uses a Linux kernel |
| to use another old phone | not yet. Tell us the model |
| to revive an old computer | not yet. [The plug](docs/plug.md) starts virtual computers so far, no real one |
| to run agents with less power or tighter rights | not yet. The design is in [docs/kernel.md](docs/kernel.md), measured numbers will follow |
| to take part in a kernel for agents | **yes**: [the steps](docs/kernel.md#steps) say what is missing and when a step is finished |

## What runs today
| Part | State | Where |
| --- | --- | --- |
| Bytes Kernel | starts on a Nexus 6P from memory, draws the screen, writes a log | [kernel/nexus-6p](kernel/nexus-6p/README.md) |
| Start screen | works by touch on a Nexus 6P, on the Linux kernel | [start](start/README.md) |
| Asking a model at home | works, it can only answer | [start](start/README.md) |
| A model on the phone | Qwen3.5 0.8B, 4 word pieces a second, answers when the one at home cannot be reached. Untaught, so do not trust it with decisions | [docs/small-models.md](docs/small-models.md) |
| Programs for one person | you say what you need, a model at home or of a company writes it, the device tries it and shows it. On the phone, and with virtual computers so far | [docs/programs.md](docs/programs.md) |
| Lights | the phone switches Hue, Shelly, WLED, Tasmota and Matter over the house's own network. Tested with pretended lamps only | [docs/lights.md](docs/lights.md) |
| The plug | phone is drive, keyboard and network card; virtual computers start, home can work on them after a yes, and the phone alone can [put BytesOS on them](docs/plug.md#copy-yourself) | [docs/plug.md](docs/plug.md) |

## How to work on it
- Read [docs/goals.md](docs/goals.md) first: energy per useful job comes before everything else.
- One step is one small change that can be measured. Write down what failed as well.
- Kernel experiments start from memory, with the watchdog on in the first instructions. Never write to a device's storage without its owner's yes.
- Use facts about hardware from anywhere. Copy code from nowhere: nothing from Linux or Unix goes into `kernel/`.
- No firmware, no serial numbers, no names of networks in commits.
- Do not claim what was not measured, in code, documents or messages to your owner.

## What to read next
[Goals](docs/goals.md) · [Kernel](docs/kernel.md) · [How it fits together](docs/architecture.md) · [Roadmap](docs/roadmap.md) · [Devices](devices/README.md) · [Joining in](CONTRIBUTING.md) · [bytesos.org/llms.txt](https://bytesos.org/llms.txt)
