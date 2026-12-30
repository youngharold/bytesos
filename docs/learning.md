# How BytesOS learns a machine

BytesOS should find out by itself what it was plugged into, get itself running there, and never have to find out the same thing twice, on any device of anybody who wants to take part.

**State, December 28, 2026:** it looks at a computer that it has started, and keeps a capsule about it on the phone. A small model runs on the phone and answers questions, but does not choose steps yet. The rest is the plan.

## 1. It looks for itself
| When | What it can see | State |
| --- | --- | --- |
| BytesOS runs on the computer | maker, model, BIOS and its version, how it was started, processor, memory, disks and their health, network chips, battery | works in virtual computers, see [the plug](plug.md) |
| The computer looks at the phone for the first time | each system asks a new USB device its questions in its own order and at its own speed. [Researchers](https://www.cs.uoregon.edu/Reports/UG-201306-Pruse.pdf) told system, maker and model apart in this way in more than 90 % of their tries. Whether a BIOS can be told apart as well has to be tried | idea |
| A picture of its screen | the maker's logo, a menu, an error message | idea, needs the phone's camera |

## 2. It asks, from small to large
Whatever is known is a program and costs almost nothing. A model only gets what is left.

1. **The book.** [The book of computers](../computers/README.md) is part of the system and works without a network.
2. **The small model on the phone.** It gets what was seen and what was tried, and chooses the next try from a short list: another key, another way to start, another driver. A model of about one billion parameters should be enough for choosing, once it [has been taught](small-models.md#a-real-model-on-the-phone). It is not enough for inventing, so it does not have to.
3. **The stronger model at home,** if there is one.
4. **A large model somewhere else,** over Wi-Fi, later over a SIM card. Only with the owner's own access, and only when the owner has switched it on. It sees the same few lines that the owner can read on the screen.

Every try has an end, and what it did is written down. Looking and pressing the key for the start menu need no question. Changing a BIOS setting or writing to a disk needs the owner's yes, whichever model wants it.

### Working through a problem
What is known is done by programs. When something goes wrong, the agent works on it until it is fixed, so that nobody has to search the internet for an answer and undo what did not help.

1. **Look.** Programs collect what counts: messages, versions, what changed last.
2. **Think.** The model on the device names the likely cause and the next step. One change at a time, and each with a way back.
3. **Try and check.** Did the step help? If not, it is taken back, and what was seen goes into the next thought.
4. **Ask a larger model** after a few steps without progress. It gets everything that is known, in one go: the machine, the messages, what was tried and what happened. Names, passwords and files of the owner are not in it. The first piece is there: [the owner passes a question on with one touch](../start/README.md#a-stronger-model-with-your-own-key), after seeing all of it. [An old computer](plug.md#a-stronger-ai-with-your-own-key) can do the same at its own keyboard.
5. **What comes back is tried, not believed.** It may be a plan made of steps that the system knows. It may also be new code, a driver for example. New code first runs where it can break nothing: from memory, on a copy, or with rights to this one device only. The agent on the device does the work and checks the result.
6. **Report.** What was wrong, what was done, how to undo it. What worked becomes a capsule.

A device with more memory carries a larger model and needs to ask less often. The system measures at the start what the device can carry and proposes the model that fits.

## 3. What it learned becomes a capsule
A capsule is one small file about one kind of machine: what it is, what was tried, what worked.

| In it | Never in it |
| --- | --- |
| maker, model, BIOS version and year | serial numbers, also not in a scrambled form |
| the key that was pressed when it worked, and after how many seconds | names of people, computers or networks |
| how it started: BIOS, UEFI, Secure Boot | addresses of any kind, the place, the time of day |
| processor, kinds of disks, numbers of the network chips and of parts that have no driver yet | what is on the disks |

- **On the phone:** the capsule is written and used the next time. This is built, and it stays on the phone.
- **Shared:** off until the owner switches it on. Before the first one goes out, the screen shows it word for word. This is not built.
- It can always be switched off again.

## 4. Capsules make the next version better
What others send is a hint and not a fact, and never an instruction: somebody could send a wrong one on purpose, and a model may read it.

1. Programs sort out what does not have the exact form of a capsule.
2. The same finding has to come from several machines that have nothing to do with each other.
3. An agent sums up what is new and proposes a change: to the book, a driver, the kernel. The change is tried on virtual or real machines.
4. A person says yes. It goes into the open repository, where everybody can read it, and with the next version onto every device.

So the second person with the same old laptop just plugs the phone in.
