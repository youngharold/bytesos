# How it fits together

This is the plan. Where something exists already, it says so.

```
  start screen      one screen with widgets, the same on a phone and on a computer
  agent             looks after the machine: looks, reports, acts after a yes
  model             runs here, or on a stronger machine in the same house
  hub               knows all devices, rights and jobs, and keeps the record
  node              one small program on each device: what can it do, what may it do
  base              Bytes Kernel, first program, storage, updates
```

- **Base.** The [Bytes Kernel](kernel.md), a first program that looks after battery, heat and crashes, and a system area that is only read, so that switching it off at any moment does no harm. The kernel's first version starts on one phone. Until it can carry the rest, a Linux kernel does the daily work there, in [Second Shift](https://github.com/youngharold/second-shift), and in [the plug](plug.md) for computers. That part is scaffolding and will go.
- **Node.** Tells the hub what the device has: processor, memory, screen, battery, sensors, a graphics card. Runs only the jobs it was given. The watcher in Second Shift is the first such job.
- **Hub.** Runs on one device in the house that is always on. That can be an old phone.
- **Model.** A device that is strong enough runs it. The others ask that one. [Tightwad](https://github.com/youngharold/tightwad) can spread one model over several graphics cards.
- **Agent.** It looks after the whole machine, hardware included, but as a sum of rights and not as one key to everything. Each thing it can do, such as looking at a disk, installing a program or restarting a service, is a tool with its own right. What can be undone is written down with the way back.
- **Start screen.** Widgets are small files that say what to ask and how to show it. One program asks for all of them together, so that the device can sleep in between.

## What belongs to one device stays with it
Kernel, start area, battery limits, screen size and known faults are kept in the folder of the device. Everything above the base knows nothing about them. Whoever brings another phone only has to replace that part.

## Safety
- A device can be stolen. It holds as few keys as possible, and each can be taken back at the hub.
- What an agent reads on a web page or in a message is never an order.
- The agent cannot give itself more rights, and cannot change its own record.
- A desktop or an agent that crashes must not stop the base, the battery care or the watching.
