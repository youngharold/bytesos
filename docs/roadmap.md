# Roadmap

Each step is finished when it has run on real hardware and its results are written down.

| | Step | State |
| --- | --- | --- |
| 1 | A phone that starts by itself, does a job and comes back after every crash | works on one phone, in [Second Shift](https://github.com/youngharold/second-shift) |
| 2 | Touch and a landscape [start screen](../start/README.md) on that phone | first version runs, from memory |
| 3 | Widgets: the watcher, a server, the clock | watcher and clock work, a server's disks and heat are next |
| 4 | Off the cable: battery sign, power button, a screen that sleeps, a lock | planned |
| 5 | Node and hub: a second device joins | planned |
| 6 | An agent on a local model at home, that the phone can ask and that needs a yes | asking works, doing is planned |
| 7 | BytesOS on an old computer: it starts from the phone, is set up from home, takes over by itself, and the phone is unplugged, see [the plug](plug.md) | designed |
| 7b | An agent that knows the BIOS of old computers, and [an open book](../computers/README.md) of what it learned | designed |
| 7c | Finding faults in a computer and repairing it after a yes, [white hat only](plug.md#white-hat-only) | designed |
| 7d | From phone to phone: a phone with BytesOS puts it on another one over the cable. Only on phones that their owner has unlocked, and one model after the other. The first question is whether the Nexus can play the computer's part on the cable | idea |
| 7e | [Many old phones, one large model](pool.md), over Wi-Fi | calculated |
| 7f | TVs and game consoles whose maker allows other systems, routers, cameras and sensors. What is too small for a system of its own is looked after from outside | idea |
| 7g | Other models, when a job needs a stronger one: the large providers and OpenRouter, with the owner's own key. Local stays the standard, and the device says before anything leaves the house | idea |
| 7h | A provider's own agent program running on a BytesOS device, signed in by the owner with their subscription. This is the way for subscriptions, because providers do not allow every program to use them | idea |
| 8 | A server's screen, and an extra display for another computer | planned |
| 9 | A second phone model, brought by somebody else | planned |
| 10 | Smart home | planned |
| 11 | A computer for every day in place of its old system, looked after by the agent | the long-term aim |

## Open questions
- How do we measure useful AI work per watt so that a phone and a computer can be compared? First idea: energy for one finished task, from the question to the answer, including the machine that runs the model.
- How much memory does a browser leave on a phone with 3 GB?
- How smooth is an extra display over Wi-Fi on four small cores?
- Which model is good enough for simple commands and small enough for the phone itself? The first measurements are in [small models](small-models.md).
- What does an agent need to look after a whole machine, and what must it never be allowed to do?
- Which programs do people need before they can leave their old system?
