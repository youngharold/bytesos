# How it fits together

This is the plan. Where something exists already, it says so.

```
  start screen      one screen with widgets, the same on a phone and on a computer
  agents            do the work: look, report, act after a yes
  hub               knows all devices, rights and jobs, and keeps the record
  node              one small program on each device: what can it do, what may it do
  base              phone: our kernel and first program     computer: the system that is there
```

- **Base.** On a phone: a current Linux kernel, a first program that looks after battery, heat and crashes, and storage in which everything but its own area is locked. Exists for one phone, in [Second Shift](https://github.com/youngharold/second-shift). On a computer there is no base of ours.
- **Node.** Tells the hub what the device has: processor, memory, screen, battery, sensors, a graphics card. Runs only the jobs it was given. The watcher in Second Shift is the first such job.
- **Hub.** Runs on one device in the house that is always on. That can be an old phone.
- **Agents.** They need a language model. It runs where there is power for it, on a computer at home or at a provider that the owner chooses. [Tightwad](https://github.com/youngharold/tightwad) can share one model over several graphics cards.
- **Start screen.** Widgets are small files that say what to ask and how to show it. One program asks for all of them together, so that the device can sleep in between.

## What belongs to one device stays with it
Kernel, start area, battery limits, screen size and known faults are kept in the folder of the device. Everything above the base knows nothing about them. Whoever brings another phone only has to replace that part.

## Safety
- A device can be stolen. It holds as few keys as possible, and each can be taken back at the hub.
- What an agent reads on a web page or in a message is never an order.
- A desktop or an agent that crashes must not stop the base, the battery care or the watching.
