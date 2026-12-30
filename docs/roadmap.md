# Roadmap

Each step is finished when it has run on real hardware and its results are written down.

## First: a system you can use
Our own kernel comes later. Until then a Linux kernel does its work below, and only the kernel: there is no distribution around it. Everything above it is ours, on the phone as well as on a computer. This is the order:

| | What you can do then | State |
| --- | --- | --- |
| A | Start an old computer from the phone, from a stick or [over its network cable](plug.md#over-the-network-cable), look at it from home, install BytesOS on it, start programs and a small AI model there. A computer that has it can start the next one, and its AI comes along | works with virtual computers, a real one comes next |
| B | Use that computer at its own screen, with mouse, keyboard or finger: the same start screen as on the phone, and "Ask" with the model that runs on it | works with virtual computers, with mouse, keyboard and finger. Without a keyboard there are keys on the screen, and on a tablet the picture can be turned |
| C | Set it up there: its name, its Wi-Fi, its home. No second computer and no terminal needed | works with virtual computers: [its disk, its Wi-Fi, its home and an AI from the stick](plug.md#at-its-own-screen-without-a-second-computer). Its name and the right time are there too, and a finger is enough for all of it |
| D | Find the fault of a Windows: plug the phone into one that runs, or start the computer from the phone and [check the one on its disk](plug.md#checking-a-windows-that-does-not-start), [save its files](plug.md#saving-the-files-first), and [repair three things](plug.md#three-repairs) that keep it from starting | tested in parts, [not yet on a real Windows](helper.md) |
| E | Speak to the phone instead of typing | the phone hears and writes down a sentence by itself; next, people speak to it |
| F | [Lights and plugs](lights.md), [TVs](tv.md), and [a stronger model with your own key](../start/README.md#a-stronger-model-with-your-own-key) when the small one is stuck | the key: tested with pretended companies, on [old computers](plug.md#a-stronger-ai-with-your-own-key) as well, not yet on the phone. The lights and the TVs: tested with pretended ones |
| G | [Say what you need, and an AI writes the small program for it](programs.md) | works on the phone and on virtual computers, with a model at home. The phone can give a program to the computer it has started |

The table below has all steps, also those far away.

| | Step | State |
| --- | --- | --- |
| 1 | A phone that starts by itself, does a job and comes back after every crash | works on one phone, in [Second Shift](https://github.com/youngharold/second-shift) |
| K | **[The Bytes Kernel](kernel.md)**, our own from the first instruction. It has [its own roadmap](kernel-roadmap.md), and in the end it carries all the others. **Paused for now:** the steps below come first, on a Linux kernel with our own system on top, so that you can use them soon | starts and draws on one phone. On virtual computers it runs checked programs, and one of them drives a network card |
| 2 | Touch and a landscape [start screen](../start/README.md) on that phone, which turns with it | runs, from the phone's own storage |
| 3 | Widgets: the watcher, a server, the clock | all three work on a real phone. The server's part has not been on a real server yet |
| 4 | Off the cable: battery sign, power button, a screen that sleeps, a lock | all of it works on a real phone, the [lock](lock.md) keeps children and guests out. The button has only had pretended presses so far |
| 5 | Node and hub: a second device joins | first piece: a phone [sees the computers](plug.md#copy-yourself) that got BytesOS from it, asks the small AI on one of them, switches one off and calls it awake. Works with virtual computers |
| 6 | An agent on a local model at home, that the phone can ask and that needs a yes | asking works, and [the first things to do](../start/README.md) after a press: write a program, open one, show or keep a page, charge or rest, start a computer, switch a lamp or a TV, or several of these with one press, with pretended lamps, TVs and computers so far |
| 7 | BytesOS on an old computer: it starts from the phone, gets BytesOS from the phone alone or from home, takes over by itself, and the phone is unplugged, see [the plug](plug.md) | virtual computers do all of it, and the phone shows [how far they have come](plug.md#how-far-it-has-come). One that stands still [starts another way](plug.md#when-it-stands-still) the next time. The USB software of the phone does it too, with a whole [simulated computer](https://github.com/youngharold/second-shift/blob/main/tools/virtual-pc.py) on its cable, from the BIOS to a start without the phone. A real old one comes next |
| 7a | [An old computer that works for you](work.md): home sends a program, it runs there locked in, first of all a small AI model | works with virtual computers: one with a processor of 2008 answers questions with a model of 0.8 billion parameters. The screen says how much of the question it has read, and then its words come one by one |
| 7b | An agent that knows the BIOS of old computers, and [an open book](../computers/README.md) of what it learned | first piece: [when a computer starts by itself](plug.md#an-agent-that-knows-the-bios), with pretended settings |
| 7c | Finding faults in a computer and repairing it after a yes, [your machine, your rules](plug.md#your-machine-your-rules) | on virtual computers it finds what is wrong with a Windows, saves the files and [repairs three things](plug.md#three-repairs) |
| 7d | From phone to phone: a phone with BytesOS puts it on another one over the cable. One model after the other, and first those that let their owner in. The first question is whether the Nexus can play the computer's part on the cable | idea |
| 7e | [Many old phones, one large model](pool.md), over Wi-Fi | first piece: three virtual computers calculate a model together whose file is longer than the memory of each of them, with the same words as one large computer. When one is switched off and on again, the pool comes back by itself. No phone is a member yet, and no real computers have done it |
| 7f | Your TV, your console, your router, your cameras. They are yours, so BytesOS belongs on them if you want it there. What is too small for a system of its own is looked after from outside | first piece: [the phone controls TVs](tv.md) from Roku, LG, Samsung and with Google TV, tested with pretended ones only. BytesOS on a TV itself: idea |
| 7g | The locked and the given up: devices that keep their owner out, or that get no more updates while they still work. We look for the way in, one model at a time. [What you own is yours](goals.md) | idea |
| 7h | Other models, when a job needs a stronger one: the large providers and OpenRouter, with the owner's own key. Local stays the standard, and the device says before anything leaves the house | works in tests with pretended companies, see F above |
| 7i | A provider's own agent program running on a BytesOS device, signed in by the owner with their subscription. This is the way for subscriptions, because providers do not allow every program to use them | idea |
| 7j | **It learns a machine once, for everybody**: finds out by itself what it was plugged into, asks from the small model up to a large one, and turns what worked into a capsule for the next version. [How it learns](learning.md) | first piece: notes kept on the phone |
| 7k | **Plugged into a running Windows**: say on the phone what is wrong. It looks, explains, asks, fixes and reports. [The helper](helper.md) | built, on the phone too. It has never run on a real Windows |
| 7l | **A model on the device itself** answers when nothing stronger can be reached. Next it is taught the work of BytesOS. [Small models](small-models.md) | answers on the Nexus 6P |
| 7m | **Speak to it**: the phone's own microphones, and speech that becomes text on the phone itself. Nothing is sent anywhere, and the screen shows when it listens | built: a microphone to touch on the page for your own words, [on the phone itself](voice.md). It understood recordings there, and its microphone hears the room. No person has spoken to it yet |
| 8 | [A server's screen](https://github.com/youngharold/second-shift/blob/main/docs/server.md), and [an extra display for another computer](display.md) | both work on a real phone. The server's screen with a Mac, a Linux and a copy of the files of an Unraid server, the [display](display.md) with virtual computers |
| 9 | A second phone model, brought by somebody else | planned |
| 10 | Smart home | first piece: [lamps and plugs](lights.md) from Hue, Shelly, WLED and Tasmota, and those with the Matter sign that are in an app already, also behind a box with a Thread radio, without anybody's cloud, and [TVs](tv.md). Tested with pretended ones only. |
| 11 | **"Copy yourself"**: plug the phone into another machine, say it, go away. An hour later BytesOS runs there, drivers included, only where its owner wants it | first piece: [the phone puts BytesOS on a computer alone](plug.md#copy-yourself), gives it the Wi-Fi, and that goes on without anybody. So far with virtual computers. The computer says which of its parts have no driver yet, and home can bring one. That the phone does it, and that it happens without being asked, comes next |
| 12 | Programs that one agent wrote are shared with all, and each kernel checks them itself. The first ones are [small and for one person](programs.md) | first piece: [ten that are ready](programs.md#ten-that-are-ready) come with every device, and yours can be added in the repository |
| 13 | A computer for every day in place of its old system, looked after by the agent | the long-term aim |

## Open questions
- How do we measure useful AI work per watt so that a phone and a computer can be compared? First idea: energy for one finished task, from the question to the answer, including the machine that runs the model. A device [says it for its own model](energy.md) now, and the first comparison with a real meter comes next.
- How much memory does a browser leave on a phone with 3 GB?
- Which model is good enough for simple commands and small enough for the phone itself? The first measurements are in [small models](small-models.md).
- What does an agent need to look after a whole machine, and what must it never be allowed to do?
- Which programs do people need before they can leave their old system?
