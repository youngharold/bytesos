# The plug: BytesOS for an old computer, out of your pocket

**Begun on December 28, 2026. The first three steps run: the phone is the drive, the keyboard and the network card, virtual computers start BytesOS from it, and home can work on them. No real old computer has tried it yet.**

You plug an old phone into an old computer and switch the computer on. It starts BytesOS from the phone, without touching its own disk. The agent at home can then look at it, say what it is good for, and set BytesOS up on it after a yes. When the computer can start and get online by itself, it takes over. **You unplug the phone and use it for the next one.**

## Two kinds of plug

| | An old phone with our system | A USB stick with a small Wi-Fi adapter |
| --- | --- | --- |
| What the computer sees | first a USB drive to start from, then a network card | a drive and a Wi-Fi adapter |
| Drivers the computer needs for the network | one that is part of every Linux kernel | the one for that adapter, and the software its maker wrote for it |
| Who knows the Wi-Fi password | only the phone | the stick |
| What it can show | code, progress and questions, on its own screen | nothing, but [the computer can](#at-its-own-screen-without-a-second-computer) |
| For whom | whoever has one: the phone comes first here | everybody else, with the same system on it |

The phone wins on the point where most live systems fail: the Wi-Fi chip in an old computer often needs a driver or a file that is not there. With the phone as the network card it does not matter which chip is inside, or whether there is one at all.

## Nobody has to open the BIOS
The BIOS, or UEFI in newer computers, is the first program a computer runs. Nothing on a cable can come before it. But its menu is a thing for keys, and the phone can be a keyboard as well. So the owner does one of these, and the plug does the rest:

1. **The computer still starts Windows or Linux.** Plug the phone in, open the one file on its drive and say yes. The computer restarts straight into BytesOS. Windows has its own way to start from USB once, and so has Linux.
2. **It does not, or its disk is empty.** Tap the maker's name on the phone and switch the computer on. The phone presses that maker's key for the start menu at the right moment, F12 for a Dell, F9 for an HP. When the menu shows, the phone's screen has the arrows and Enter. It remembers what worked for this model.
3. **It starts from USB by itself.** Many do when they find nothing else.

The key for one start comes first, because it changes nothing in the computer. The order in the BIOS is changed only if that key does not work, or when BytesOS stays on this computer.

This is needed once. As soon as BytesOS runs, it tells the computer itself where to start from the next time.

Computers with Secure Boot start only signed systems. For them the plug uses the signed start files and the signed Linux kernel of Debian, with our system on top, so that this setting can stay as it is. This is scaffolding until the [Bytes Kernel](kernel.md) runs on computers.

### An agent that knows the BIOS
Every maker hides the same few settings in another place. The agent learns them, one computer at a time, and every computer after that is easier.

- **From the inside, as text.** Once BytesOS runs, many business computers from Dell, HP and Lenovo let Linux read and change their BIOS settings directly. The drivers are part of the kernel. The agent reads all settings, keeps a copy, and changes only what BytesOS needs: where to start from, starting again after a power cut, waking up over the network, saving power.
- **From the outside, by looking.** Where that does not work, somebody has to look at the screen. A camera in front of it is enough: the model at home reads the picture, and the phone presses the keys. One step, one look, one step, and it leaves without saving when it is not sure where it is.
- **It remembers.** What worked is written into [the book of computers](../computers/README.md): maker, model, version of the BIOS, keys, names of the settings. The book is open. A computer that somebody else has met before starts at the first try.

It never tries to get around a BIOS password, never writes a new BIOS, and asks before it changes a setting that protects the computer, Secure Boot first of all.

**What works so far: when a computer starts by itself.** On a computer whose BIOS shows its settings, "Switch off" has one more line, "Start by itself", and `B` opens it too. There are two settings:

| | Dell | Lenovo | HP |
| --- | --- | --- | --- |
| After a power cut | `AcPwrRcvry` | `After Power Loss`, on a ThinkPad `OnByAcAttach` | `After Power Loss` |
| When home wakes it | `WakeOnLan` | `Wake on LAN`, `WakeOnLAN` | `Wake On LAN` |

BytesOS shows what is set and what the BIOS offers, in the words of its maker. It writes only a value from that list, only these two settings, and only after somebody has typed yes at that screen. If the BIOS has a password, it changes nothing. The names come from the documents of the makers and the drivers of the kernel. So far this has run with pretended settings only, never with a real BIOS.

**Off until there is work.** An old computer that waits takes much more power than one that is off. Home can switch off a computer on which BytesOS is installed, and start it again over the network cable:

```
reach -on "Kitchen laptop" off
reach wake "Kitchen laptop"
```

Before it goes off, its network card is told to listen for its own number. If it has none that can do that, it stays on and says so, because then only its button could start it again. Home calls this number on every network it is on, and waits until the computer answers. That needs a cable, a card that can do it, and the setting above. `tools/wake-test.sh` tries it with a virtual computer whose network card is a pretended one while it is off. Whether a real card gets power then, only a real computer can show.

While the computer starts, the phone presses keys only after a tap on its own screen, and shows each key it presses. Later it does so only while it [shows that computer's screen](#when-its-own-screen-is-broken), and only those that somebody taps.

### When a BIOS does not see the drive
**The size.** Many BIOSes from the years around 2005 to 2012 take every USB drive with less than 530 MB for a floppy disk. It stands in the manuals of ASUS, Tyan and Acer boards, under "Emulation Type". Our system has 50 MB. So the phone makes the drive look like 1 GB. The rest is empty and takes no room on the phone. Its one partition ends with a full cylinder, because old BIOSes work out the shape of a drive from that.

**The company it keeps.** Some BIOS programs get confused by a thing that is a drive, a keyboard and a network card at once. They look only at the first part, or they give up. The phone notices when a computer keeps asking and never gets further, and becomes **only a drive**, the plainest thing there is. There is a button for it too: "I am not in its menu".

**Nobody has to hurry.** After the tap on its maker the phone waits up to five minutes until the computer begins to talk to it, and only then presses the key, for half a minute. An old computer can count its memory first. If the computer was still on, the page asks to restart it, and the phone presses the key again then.

**Does it hear the phone?** A BIOS that looks only at the first part finds the drive and never hears the keyboard. The phone sees whether anybody takes its keys. If nobody does for three seconds, its page says which key to press on the computer's own keyboard, and it stays with that when the old system starts and takes them. If nothing has taken the phone anew since the computer was switched on, that is still its BIOS, only a slow one, and the page changes by itself. Otherwise only a person sees whether it is the old system or a menu, so there is a button for it: "A menu shows". If the BIOS does take them, the page has Up, Down and Enter, to choose BytesOS in the menu without a keyboard at the computer. In a simulated computer with UEFI that works. A key counts as heard only when the computer fetches what comes after it as well, and at once: when it takes the phone anew, what waits is thrown away, and that alone looks the same. The phone lets go of the key as soon as the computer starts from it, and keeps in mind for the next one like it which key its BIOS took.

Once BytesOS runs on the computer, it ejects the drive like a CD. That is the sign for the phone to be everything again, and the network card is there.

### How far it has come

Between "a computer sees me" and "it runs BytesOS" a computer says nothing. But it reads, and always in the same order: the beginning of the drive, the start program, its menu, the kernel, the system. The phone sees which parts of its drive lie in its memory because they have just been read, and throws them out again, so that a second start shows as well. Nothing on the computer is needed for this, and nothing about the computer is kept. A start counts as a new one when a whole start program is read again after four seconds in which nothing new came.

So the page shows how much is loaded, and when nothing goes on any more it says where it stopped and what helps:

| It has read | The page says |
| --- | --- |
| the beginning, and perhaps the start program | it looked at the drive and started something else. Some old Linux systems read as much of every new drive, so this row cannot tell the two apart |
| the menu, and nothing after it | the start program runs and loads nothing. This is what a 32-bit processor looks like |
| part of the kernel and the system | it stopped after so many percent: try another port or another cable |
| the same, and nothing is on the cable any more | the cable is out, or the computer is off |
| all of it, but it says nothing for three minutes | look at its own screen, or [switch it off and on](#when-it-stands-still) |

"Once more" begins anew and presses the same start key again, if the computer takes our keys. Tap it before the computer is switched on. Only then does the phone judge whether its BIOS takes keys: what still stands there from the last time hears nobody.

`tools/howfar-test.sh` proves it with the real start programs: virtual computers with an old BIOS, a new one, Secure Boot, a 32-bit processor, one that is switched on twice, one whose cable is pulled out, and a Linux that only looks. It has not been tried with a real computer yet.

### When it stands still

Old boards have old faults: a timer that stops, an interrupt that never comes, a card whose driver waits for ever. People who know Linux type a word or two into the start menu then. Nobody should have to know such words, so the phone tries them.

**It hears where it stopped.** Before its network works a computer cannot talk to the phone. But the phone sees which places of its drive are read. So BytesOS reads one certain place, far behind its own files, for each thing that it wants to say: "I run", "I wake the part with this driver", "it came back", "I have looked at everything". Nothing is written for that, on neither side. The page then says what the computer is doing, by name.

**The next start goes another way.** There are three:

| | What it does | Taken when |
| --- | --- | --- |
| 1 | everything, as always | at first |
| 2 | a careful way: simple timers, no deep sleep of the processor, interrupts of the old kind, no IOMMU, a small picture | nothing was heard for two and a half minutes after all was loaded, or for 100 seconds between two signs, or three starts in a row came to nothing, wherever they ended |
| 3 | as little as possible: one processor core, no ACPI, interrupts looked for by hand, only text | the second way did not help either |

Whoever sits there only switches the computer off and on. The phone has prepared the next way by then. When the computer was only slow and says something after all, it takes that back. While the computer is off, no time counts: its USB port sleeps then, and that of a computer that hangs does not. Before the first sign both look the same, so somebody who switches a good computer off right then, for some minutes, gets the careful way without need. It works too. After the third way the page says honestly that the two do not get along yet, and the first way comes again, with all drivers.

A start came to nothing when BytesOS did not look at the whole computer there, or when the computer fell over in the 100 seconds after that. After one that went well, the first silent one does not count by its time: somebody may just have switched the computer off for the night.

As soon as the computer talks to the phone over the cable it says itself how it has started, and that counts more than what the phone has heard. The next computer begins with the first way: the phone takes it for another one when the cable was out for a minute after a start that went well, or for five minutes after one that did not. "Stop being the plug" does the same at once.

**One driver that does not come back** is left behind after a minute, and BytesOS goes on without it. The kernel often lets the others wait for that one, so BytesOS gives them ten seconds each then, and blames only the first. If all of the computer stands still at a driver for 100 seconds, or falls over there twice in a row, the next start leaves that one out, up to eight of them. The computer's page of text says which, and so does what home hears about it. If a good computer is switched off twice at exactly the same driver, that one is left out too, until the first way comes again.

**Speaking costs little time.** If a drive takes the first command and then never answers, BytesOS gives up on it after half a minute, or a little more, and starts without a word.

**It stays like that.** An installation on the disk starts the way that has worked, and so does every new system after it.

The second way is close to the start called "Failsafe" that openSUSE offered for many years. It also turns off what goes wrong most often on boards from 2005 to 2012. The third is close to the "failsafe" of Debian Live. From a stick there is no phone that notices anything: tap `2` or `3` while the computer starts.

`tools/howfar-test.sh signs frozen driver falls late slow careful least` lets virtual computers stand still before the first sign and at a driver, or fall over there, and starts them once more. `tools/virtual.sh` in [Second Shift](https://github.com/youngharold/second-shift) runs the other side: the phone's own kernel and its script, in a virtual machine, with a computer that only pretends. With the word `whole@old`, `whole@new` or `whole@secure` it is a whole simulated computer, from its BIOS to BytesOS on its own disk, on the USB device that the phone's kernel really makes. They are made to stand still: no real board with a real fault has been tried yet.

## What happens
1. The phone is told "be a plug". It shows itself to the computer as a USB drive with one small system on it, and shows a code.
2. The computer starts from USB. The whole system goes into its memory. From here on it does not need the drive any more, and its own disks are locked against writing.
3. The phone turns from a drive into a network card. Computer and phone find each other over the cable alone.
4. The computer shows the same code. The owner compares the two and says yes on the phone: [the door](#the-door) opens.
5. The agent at home reaches the computer through the phone, and only through it. It looks at processor, memory, disks and their health, and writes a short report: what works, what is worn out, what this computer could still do.
6. Everything that changes something needs a yes, on the phone or at home: copying files away, repairing a start, or installing BytesOS for good.
7. Without that yes, nothing stays: pull the plug, switch the computer off, and it is as it was before.

## The door
Home can reach a computer that was started from the plug only through the phone, and only after a yes there. The computer itself trusts the phone that it was started from: whoever holds the start drive decides anyway what runs.

- **Every one has a key of its own.** Home has one, the phone has one, the computer makes a new one at every start. They know each other by these keys and by nothing else. There is no password that could be guessed or stolen.
- **The code** is made of the computer's key, the phone's key, and one random number from each. The computer first commits itself to its number, then the phone says its own, and only then the computer shows what it had. So somebody in between cannot try until a code fits. They have one chance in a million, and after five talks that broke off the phone stops. If both screens show the same six digits, computer and phone are talking to each other.
- **The computer listens on the cable only,** and to the first phone that knocks. The phone listens at home only to the one key of home in its settings, and for this door only while it is open. With `"updates": true` it also listens on port 4245 all the time, for [new programs for the phone itself](../start/README.md#new-versions-without-a-cable). Home can then also replace the program that asks you for the yes, so that yes no longer protects you from your own home.
- **The phone itself may do the same without the code:** it hangs on the cable, says nothing secret, and [puts BytesOS on a disk](#copy-yourself) after a yes. The code is there for home, which is further away.
- **What may go through is a short list:** read what the kernel knows about the machine, read its messages, start another BytesOS in its memory, put BytesOS on one disk, and give it a [small program](programs.md#from-the-phone-to-a-computer), which it tries in a locked room and which only somebody at its own screen can open. Everything else is refused. The computer also refuses what says which one of many it is, and what other programs have in their memory. Files on the disks are not on the list.
- **A disk needs a yes of its own.** The phone shows which disk home means and what the computer itself says is on it. The yes counts once, for ten minutes, for this one disk.
- **It is written down on the phone,** everything home does, before it is done. What cannot be written down is not done. Only the question whether the door is open leaves no line.
- **It closes by itself** two minutes after the plug was pulled, when the phone stops being the plug, when another computer is on the cable, and after four hours.

**Another BytesOS in its memory** is how a missing driver gets there. Home builds a new kernel and system, sends them through the door, and the computer changes to it without its BIOS, about twenty seconds later. It keeps its key, so nobody has to walk back and say yes again. Before the change, the network cards and the USB ports are stopped: a network card that still listens writes the next packet into memory that belongs to the new system by then, and the new system breaks in its first seconds. We found that in our tests, see `plug/letgo.go`. With Secure Boot on, its kernel accepts only a signed kernel. The system that comes with it is not signed, so Secure Boot says nothing about it.

One thing must be clear before anybody taps yes: **a new system can do everything, also unlock the disks.** The lock belongs to the system that runs, not to the hardware. So the yes on the phone means that you trust the home whose key is in it.

### Using it
```sh
tools/build-plug.sh                  # builds out/plug.img and out/reach
out/reach name                       # who home is: put it into the phone's start.json as "door"
export BYTESOS_PHONE=192.0.2.7:4244  # where your phone is
out/reach hello                      # the first time it tells you the phone's key: compare it with
                                     # /data/settings/door.name on the phone, over its cable
out/reach -phone KEY hello           # answers BytesOS: this phone is remembered now
out/reach report                     # what the computer says about itself
out/reach file /sys/class/net        # look around
out/reach log                        # the messages of its kernel
out/reach system KERNEL SYSTEM       # start another BytesOS there
out/reach install sda out/plug.img   # put BytesOS on that disk, after a yes on the phone
```

### When its own screen is broken
Many old laptops are thrown away because of their screen, and an old desktop often has none any more. The phone can be the screen: on its page about the computer, press **Its screen**. (It is there when the phone knows a home, `door` in its settings, because the two then know each other by their keys.) It shows what the computer shows, and a finger, or **Keys**, does there what the mouse and the keyboard would do. So everything that works [at its own screen](#at-its-own-screen-without-a-second-computer) works on the phone: look, check Windows, save files, install BytesOS.

- **A computer without any graphics chip works too,** and one whose old way of drawing is too simple for the start screen. BytesOS then makes a screen in its memory, 1280 x 800 points, as soon as the phone asks for it. From then on even the letters go there, and a real screen on it stands still.
- **Only over the cable,** and only for the phone that the computer met first. Home has no way to it, and no other network has one. A person with the phone in the hand could press every key before, because the phone is the keyboard. Now they see what they do.
- **The code:** with a broken screen nobody can compare the six digits. What the phone shows of the computer is no second opinion, because it comes over the same cable.
- **What it cannot show:** the BIOS and its start menu, because BytesOS has to run first. So on a computer whose screen is dark, the hard part is the start: somebody has to choose the phone in a menu that nobody can see. Another screen on its socket helps for this one minute. Without one, take its disk out: many computers then start from USB by themselves.
- **What is sent** is only what changed, packed. When nothing moves the computer looks five times a second, and nothing goes over the cable.

It works with virtual computers: started the old way, the new way and with Secure Boot on, and two without a graphics chip. The picture on the pretended phone was the same as on the screen, to the last point: `tools/show-test.sh old|secure|none|oldnone`. A real phone has been the screen of a pretended computer over a real cable, and the taps on it arrived at the right points. No real old computer has been shown this way yet.

### Over the network cable
Without the phone, and without a stick. Almost every computer with a socket for a network cable can take its system from there. BytesOS needs one with a 64-bit processor, which most have since about 2007. Home gives it to them, and the router needs no change:

```
sudo setcap cap_net_bind_service=+ep out/reach    # only on Linux, once after each build
out/reach start out/plug.img
```

A firewall on the machine at home has to let this through. A Mac asks about it when its firewall is on.

Put the old computer on a network cable, switch it on, open its start menu, often with `F12`, and choose the network. The next computer that asks gets BytesOS, and only that one. If another one in your house starts from the network by itself, it could be the first to ask, so name the card of the right one, see below. The rest is as with a stick: `reach new`, and both sides show the same six digits. Its disks are locked, and nothing on them is changed. For half an hour home keeps the whole drive ready, so that you can also choose "Install BytesOS" at the screen of the old computer. If you know the number of its network card, `reach start out/plug.img 00:11:22:33:44:55` waits for this one only.

Take a stick with an AI on it in place of `out/plug.img`, as `tools/make-stick.sh - ai-stick.img MODEL.gguf` makes it, and the old computer can fetch its AI over the cable as well. Its start line knows the sum of the list, and the list knows the sums of the files, so it does not matter who sends them.

**When it stands still** at its first start, switch it off and on, and choose the network once more. BytesOS tells the one that has started it as soon as it runs. One that asks for a system again without ever having said that gets it once more, and goes [the next of the three ways](#when-it-stands-still), without anybody choosing anything. It has half an hour for each. When the third way does not help either, it gets nothing more, and the first computer says so. That can also mean that BytesOS runs, but does not know its network card: its own screen shows that. The drivers that made a computer stand still are left out only at a start from the phone, because over the network nobody hears where it stopped.

**One computer starts the next.** A computer on which BytesOS is installed can do the same, without anybody at home. At its own screen choose "Start another computer", or press `N`. The other one goes on a cable of the same router and starts from the network. It can put BytesOS on its own disk, has the same home, and can then start the next one. It gets the BytesOS that the first one was installed with, and nothing that the first one keeps for itself: not its key, not its Wi-Fi and not its files. If the small AI works on the first one, the next one can get it too: somebody there wakes it with `A` or installs BytesOS. For a processor of another kind the first one needs both programs, and the AI of a stick has them. For this the first computer asks the router for an address, and a helper answers there that sees nothing but the copy and the files of the AI. That ends when you say so, after 20 minutes in which no computer has come, or half an hour after the start.

**Without a router.** Two computers and one network cable between them are enough. Choose "Start another computer" on the first one, as above. When no router answers, it asks where the cable goes. Say 1 when it goes straight to the other computer: then the first one does what a router would do, on its network cards for a cable only, and gives an address to the one computer that wants to start and to nobody else. Nobody in its Wi-Fi gets anything. If a router answers after all, it stops. Has the first computer two cables, one into a router and one straight, then take the one of the router out first. Afterwards a home can reach the other one only when it is on a router or in a Wi-Fi. If no light comes on at the two sockets, both may have old cards for 100 Mbit: a small switch in between helps, and 1 is still the right answer.

`tools/net-test.sh old|new|secure` does all of it in a pretended house with a router of its own: with an old BIOS, with UEFI, and with Secure Boot switched on. `tools/net-test.sh next-old|next-new` lets one computer start the next, `direct-old|direct-new` does that without a router, and `ai-old|ai-new MODEL.gguf` sends the AI along, also from a newer processor to an older one. The virtual computers showed their start screen after about half a minute. No real computer has started that way yet. Three things to know:

- **Only in a network that you trust.** A computer that starts from its network takes the first answer it gets, and cannot know who gave it. The six digits tell you afterwards whether you are talking to the right one.
- **It needs a cable.** Hardly any computer can do this over Wi-Fi.
- **Some have it switched off.** In the BIOS it is called PXE, network boot or LAN boot.

### The first try of our own kernel
The drive also carries the [Bytes Kernel](kernel.md), to find out what a real old computer does with it. Nobody meets it by accident: without a key, BytesOS starts as always, and nothing waits.

1. Choose the drive in the start menu of the computer, press nothing else, and **hold B down until the picture changes**. The loader looks at one key only, the first one. If the computer complains about a stuck key, tap it quickly instead.
2. The logo comes, below it the outline of a button, and in the lower half what the kernel has to say.
3. Space, Enter or a click fills the button, and a line counts how often it was pressed. That is the whole test of keyboard and touchpad.
4. **Take a photo of the text.** It is the only report: a real old computer rarely has a serial port.
5. Esc ends it, or 60 seconds do. Then the computer starts again.

If it goes wrong, the text begins with FAULT and stays for a while before the computer starts again. If it cannot start at all, the computer starts again after ten seconds. If nothing moves any more, hold the power button for ten seconds. This kernel has no code for disks, so it cannot change one.

With Secure Boot on it cannot start, because it is not signed. Then a line says so, and BytesOS starts after five seconds. `tools/first-try-test.sh` does all of this in five virtual computers. **No real computer has started it yet.**

## The computer takes over
The phone is the loader, not a part of the computer. It stays plugged in until the computer has shown that it does not need it.

1. **Ask.** The owner sees what is on the disk, what would be lost and what can be copied away first. Then comes the yes, for this one disk.
2. **Install.** BytesOS goes onto the disk with its start area. Behind it is room for two newer versions, so that a bad update can go back.
3. **Its own network.** The agent looks for a way online that belongs to the computer: a cable, or its own Wi-Fi chip with the driver and files it needs. The owner gives it the Wi-Fi from home, or through the phone while it is still plugged in. If there is no such way, the phone says so, and names what is missing.
4. **Rehearsal.** The computer restarts from its own disk with the phone still plugged in, but silent: no drive, no network. It has to come up, get online, find the house and answer the agent, three times in a row, once of them after the power was cut.
5. **Hand over.** Only then the phone says "you can unplug me". The computer is a device of the house of its own, with a key of its own.
6. **Way back.** If the rehearsal fails, the phone takes over again by itself, and the agent goes on from there. The same plug also rescues a computer that does not start one day.

### "Copy yourself"
The phone does the first two steps with nobody's help: no second computer, no terminal, and no home that has to be let in.

1. When the computer runs BytesOS from the phone, press **Put BytesOS on it** on the phone's page about it. You can also say "copy yourself" where you [say what you want](../start/README.md).
2. The phone shows the disks that BytesOS can go on, what the computer says is on each, and which one is ill or belongs to a RAID. Choose one.
3. It asks once more, with the disk's name, the last letters of its number and what will be lost: two disks of the same kind look the same otherwise. Those letters go only to a page that asks which disk, and stand in no report. If BytesOS is on that disk already, it says so, and that the computer would forget its home and its small programs. The yes counts only after a second, and lies where no other page has anything. Before a byte is written, the phone looks at that disk again. If anything about it is different from what you have read, nothing happens.
4. If the computer has a Wi-Fi card that BytesOS can use, the phone asks before that whether it shall join the phone's Wi-Fi. A laptop far from any network cable needs this. What it gets, and what that means, is in [its own Wi-Fi](#its-own-wi-fi).
5. The phone sends its own drive. The computer writes it, reads every byte of it again, and says who it is from now on: it has a new key of its own. The phone writes all of it into its record.
6. The phone's small AI goes along when the computer can use it: it needs a processor with SSE4.2, which Intel's have had since about 2009 and AMD's since about 2011, and about 2 GB of memory for the smallest model, of which 1.4 GB must be free. The phone looks at both before it asks, and says on the page with the question whether its AI goes along. The computer keeps the model on its disk, and starts it [locked in](work.md) each time. From then on you can ask the computer something at its own screen, also without any network. If the AI does not get there, BytesOS is on the computer all the same, and the phone says why.
7. Then the phone stops being a drive, also while it is still on the cable. The computer sees that, waits 15 seconds, and starts again from its own disk. A key or a finger there stops this. **Nobody has to come back for it.**
8. When the computer has started from its own disk and answers in the network of the house, the phone says so. That is the proof that it needs the phone no more.

**Whom does it obey?** The home that stands in the phone's settings, with everything a home may do. A phone without a home is the home itself.

**Give it to your home.** When you set up a home later, or a computer obeys the phone for another reason, press **Give it to my home** on the page of that computer. Its name, its Wi-Fi, its AI and its programs stay as they are, and the phone keeps the small right below. Home takes that away again with `reach -on NAME phone-off`, for example before you give the phone to somebody.

**The phone keeps a small right.** Under **Your computers** it shows the ones that a person has put BytesOS on with it. When home does that through the phone, the phone gets nothing. When there are two of the same model, both get a number, and the phone tells you which is which. There you see which are on and what is in them, ask the small AI on one of them, [send one a small program](programs.md#from-the-phone-to-a-computer), switch one off, and call one that is off. More it cannot do when they obey another home: no disk, no files, no clock, no log, and nothing that starts without somebody there. Whoever holds the phone could do as much at the computer itself. The phone asks for its computers only while somebody looks at that page. Only from then on, and only when there are such computers, its Wi-Fi also has an address of the kind that works inside the house and nowhere else.

**Ask its AI.** On the page of such a computer, when a small AI runs there. Your question goes to that computer with what stands on its page, and nothing about your home goes along. It answers one question at a time. An old computer needs its time for that: a simulated one of 2008 took four minutes until the first word. Meanwhile the phone shows how much of the question has been read there, and then the words as they come.

**Home gets to know it** with the key that the phone shows on the computer's page. It is no secret, but it says which one is meant:

```sh
out/reach find                          # says "new here" and the first ten letters of its key
out/reach add KEY "Kitchen laptop"      # when they are the same as on the phone
out/reach -on kitchen report            # from here on as always
```

`tools/setup-test.sh old|new copy` does all of it with a virtual computer that nobody touches, `tools/setup-test.sh old copy air` with one that has no cable, only a simulated radio, and `tools/setup-test.sh old copy mind MODEL.gguf` with the AI.

## Finding faults and repairing
The same plug helps a computer that is broken and is meant to keep its own system. Nothing is installed then: the agent looks, explains, repairs after a yes, and leaves.

1. **Look.** Disk health, memory test, heat, fans, battery, the logs of the installed system, files that are missing or damaged, a full disk. All of it without changing anything.
2. **Explain.** One page in plain words: what is wrong, how sure the agent is and what it saw, what can be done, what each way costs, and what could be lost.
3. **Save first.** Before a repair, everything the repair could harm is copied to a place the owner names. No room for a copy, no repair without a second yes.
4. **Repair one thing.** Then look again whether it helped. If not, take it back.
5. **Hand over a record.** What was found, what was done, how to undo it.

What it learns about a fault goes into the book of computers as well: the sign, the cause, what helped. Never anything that belongs to the owner.

### Checking a Windows that does not start
Press `C` at the old computer, or choose "Check its Windows". It reads what that Windows has written down about itself, and says it in plain sentences:

- a disk that has said itself that it will fail soon. That always comes first
- blue screens: how many, when, what their numbers mean, and where to look first
- the last 30 days of its log: bad places on a disk, a disk that did not answer, a computer that went off by itself, faults of the processor or the memory, a damaged file system, updates that failed
- whether the disk is nearly full, wants to be checked, or is only asleep because Windows was not shut down completely
- which Windows it is, until when it gets updates, and which programs start for everybody

Home can ask for the same: `out/reach windows`. The small AI on the computer knows it too when you ask it something. A stronger one that you have chosen gets it together with your next question, and as always you see all of it before anything leaves the computer.

- **It only reads.** The disk is locked and is opened for reading. The reader is our own, in [windows/](../windows). The driver of the kernel is not used for it: it stopped for ever when it read one of our packed files.
- **Whatever lies on the disk is a stranger.** So the first program does not read it. A helper does, that belongs to nobody, sees no files, no network and no other program, gets this one part of the disk, and has limits for memory and time. If a damaged disk makes it fall over, the computer goes on.
- **Damage does not stop it.** What can still be read is told, and what cannot is named. A disk that hardly answers is given up after two minutes, with the advice to save the files first.
- **Nothing about people.** It opens no documents and no folder of a user, and reads neither names nor passwords. The names of the programs that start for everybody are in the text, so read them before you send it.
- **What it cannot do:** look into a disk that BitLocker has encrypted (it says so), read the logs of Windows XP, see what only one user has chosen to start, or see changes that Windows had not yet written to the registry itself when it stopped. It can repair [three things](#three-repairs) so far.

### Three repairs
They come after the pages of the check, and only when they are needed. Each says first what it would write and where, and does it when somebody at the computer types the word `repair`. Nobody can do it from afar.

**The first sector is gone.** A disk says "You need to format the disk before you can use it", or Windows does not start any more, and all the files are still there. Often only the very first sector of that part of the disk is gone. Windows cannot open it without that one, but keeps a copy at the very end.

BytesOS can put it back:

- **One sector is written,** 512 bytes on most disks, and nothing else. No file and no other setting is touched.
- **Only when it is sure.** Parts of a disk get another use, and the copy of an old Windows may survive that for years. So what lies behind the first sector must be the start code of Windows or nothing at all, and no other system may have its mark there. The copy must fit this part of the disk exactly, and the table of all files and the copy of its beginning must lie where it says. When the table of the whole disk is gone as well, it does nothing.
- **It reads it again,** past every memory in between. When the disk has not kept it, what was there before goes back.
- **Not on a dying disk.** When the disk itself warns that it will fail soon, it only says so: save the files, and put in another one.
- **What was there before is in the log,** so it can be taken back by hand: `out/reach log`. The log lives only until this computer restarts.

`tools/setup-test.sh old repair` does it on a virtual computer and then compares every byte of the disk with the one before the damage. `dying repair` has a disk that cannot keep the sector.

**The computer has forgotten its Windows.** After an empty battery or a new BIOS it can say that there is nothing to start, and Windows is still there with all that it needs. Newer computers (UEFI) keep a list of what they can start, and Windows is not in it then. BytesOS looks whether its start files are on a disk, and puts its line back at the top:

- **Nothing is written on a disk.** The list is in the computer itself.
- **Only when nothing else can start.** An old disk may still have a Windows that nobody wants back. So BytesOS offers nothing when a line in use leads to a part of any disk, also of one that is not there. Many computers have lines for whole disks, too. Those count unless it has read all disks and found nothing on them that starts that way. And some start a disk without any line.
- **Only when it sees everything.** With the setting RAID some computers hide their fast disk. Its first page says so. (AHCI instead of RAID in the BIOS shows that disk, but Windows does not start until it is back. Leave it alone when the computer has Optane memory, or several disks that were joined to one.) Then it offers nothing, also when a disk is a part of such a RAID, and neither when it cannot read a disk or when BytesOS is on one.
- **What stands there already stays,** below it. A line for this Windows that was switched off is used again.
- **The first program does not read those files.** It reads the table of the disk, and the helper that belongs to nobody looks for the names.

`tools/setup-test.sh new list` does it on a virtual computer, which then starts the file of Windows by itself.

**The file system has errors.** Files or folders cannot be opened any more, and Windows writes down that its file system is damaged. Nobody can mend that better than Windows itself, and it does so before it starts, when it finds a certain mark on the disk. BytesOS can set this mark when a folder is damaged, or when the log says that this very disk had errors and not that it is well since then:

- **One bit is written,** and the same one in the copy that Windows keeps of that place. Nothing else is changed.
- **Two look at the place.** The helper finds it. The first program writes only when all that lies around it is what belongs there.
- **Not while any Windows on that computer sleeps.** When it was not shut down completely, it remembers all disks as they were, and a change from outside would do harm. When BytesOS cannot look into a part or a whole disk, because it is encrypted, damaged or of a kind that it does not know, nobody knows whether one sleeps there. Then the mark is not offered either.
- **Not on a dying disk,** because such a check reads and writes a lot. A disk that has lost places and does not tell how well it is counts as one.
- **Windows has to get that far.** It checks early in its start. When it does not even come to that, nothing is checked.
- **Save the files first.** Windows may remove what it cannot mend, and it can take hours.

`tools/setup-test.sh old mark` does it on a virtual computer and compares every byte of the disk. `tools/windows-test.sh awake` asks the driver of the kernel, which we have not written: it sees the mark, too.

**No real Windows has been repaired yet.** Next come start files that are gone.

### Saving the files first
When a disk is dying, or before you erase one, get what people have on it. There are two ways, and both need no Windows that starts.

**Onto a USB drive.** Press `F` at the old computer, or choose "Save its files", and put in a drive with exFAT or FAT32, as most sticks have. It says which drive it has found, and begins when you type yes. The files go into a new folder there, and what is on the drive already stays. At the end it reads everything again and compares it. Only when all of it is the same does it write the last file and say that you can take the drive out. This page stays until somebody has pressed a key, and it says clearly when something is missing.

**To your home,** over the network:

```
out/reach save pictures-of-dad       # into a new folder. Somebody at that computer has to say yes
```

- **Each time somebody types yes at that computer.** Letters and pictures are private, so no earlier permission counts for it, and Esc stops it at any moment.
- **The important things first:** desktop, documents, pictures, videos, music and downloads of everybody who uses the computer, then what they share, and then everything else that does not belong to Windows or its programs. An older Windows that was moved to `Windows.old` counts too, and so does what a check of the disk has rescued (`found.000`).
- **Letters** of Outlook, Windows Mail and Thunderbird come along from their usual places. Passwords, programs, settings and the trash do not.
- **A place that cannot be read does not stop it.** Not even when it is the very first sector, without which Windows cannot open the disk any more: Windows keeps a spare one at the end. 64 KB around it are empty in the copy, and the file goes on after that. No bad place is asked for twice, and two minutes of waiting are enough for one file, because a dying disk may not have many hours left.
- **The last file says what is missing.** "About this copy.txt" names each file that could not be copied, and why: Windows has encrypted it, it was only online, or the disk is damaged. It also names the parts of the disks that nobody could read. As long as the copy is not complete, "This copy is not complete.txt" lies beside the files instead, also when the power went off in the middle.
- **Nothing on the disks of the computer is changed,** and nobody can put BytesOS onto one of them until the copy has ended. While it writes to the USB drive, this drive is the only one that is not locked. The part that writes sees nothing but the drive, and the part that reads sees nothing but the disks.
- **What it cannot do yet:** go on where a broken copy has stopped, write to a drive that is formatted with NTFS, or put a file of 4 GB or more onto FAT32. Such a file is named in the last file, and exFAT has no such limit. A folder with too many names for FAT32 goes on in a second one beside it, like `Photos (2)`.

`tools/windows-test.sh` compares the reader with two others that we have not written: the driver of the kernel and the one of GRUB. `tools/setup-test.sh old windows` checks a pretended Windows with troubles on a virtual computer, `tools/setup-test.sh old files` copies its files to a home, and `tools/setup-test.sh old usb` puts them onto a USB drive. `tools/setup-test.sh dying usb` does the same with a disk that has dead places, the very first sector among them. **No real Windows has been read yet.**

## While Windows is running
**State, December 29, 2026: built, and tried only with a pretended Windows.** What it can do today, and what has never run, stands in [the helper](helper.md). Often the computer starts, and only something in it is wrong. Then nobody wants to restart it. You visit your family, plug the phone in, and tell the phone what is wrong.

1. **You plug it in.** To the running system the phone is a drive with one small program on it, the helper, and a network card that leads to the phone and nowhere else.
2. **Somebody at the computer says yes twice:** they start the helper, and Windows asks whether it may change things. Both screens show the same six digits, so that the right two have found each other. The phone never gets past a locked screen and never guesses a password.
3. **You say what is wrong,** in your own words, on the phone.
4. **It looks first.** Reading needs no further question: free space, health of the disks, what starts with Windows, the last errors, updates that failed, drivers, what the virus scanner found.
5. **It says what it found and how to fix it,** in two or three sentences, with what could go wrong. You say yes on the phone. For a list of small harmless things one yes is enough.
6. **It keeps a way back:** a restore point, or a copy of what it changes, before it changes it.
7. **It reports.** What was wrong, what it did, how to undo it, what it could not fix. The report can stay on the computer for its owner.
8. **It cleans up after itself.** When the phone is pulled out, the helper ends and nothing of it stays.

What the small model on the phone cannot solve goes to a stronger one, if you have switched that on. See [how it learns](learning.md).

## Your machine, your rules
This tool can start any computer it is plugged into and look into its disks. That is a lot of power, and it belongs to one person: the owner of that machine.

**On your own device, you decide.** A maker's lock that keeps you out of what you bought is not a law of nature. If you want BytesOS on it, we look for the way.

**Other people's machines are theirs.** The same idea, seen from the other side. So the tool has limits that no agent and no message can lift:

- **Yours, or you were asked.** Nothing opens on a computer before somebody has compared the digits there, and nothing is erased without a yes to that very disk. BytesOS will also ask whose computer it is and write the answer into the record; that is not built yet.
- **A person's lock stays a person's lock.** Passwords, accounts and encrypted disks belong to somebody. BytesOS does not guess or break them. Their owner types the password, on that computer.
- **No looking at private things.** To find a fault it needs health, logs and system files, not photos, messages or saved passwords. If a repair needs more, it asks and says why.
- **Nothing hidden.** The screen of the computer and of the phone show what is happening. Nothing stays behind that the owner was not told about.
- **No break-ins, no theft.** It does not scan or enter other people's machines or networks, and it carries nothing away.
- **A record that the agent cannot change.** Every look, every key and every change is in it, and the owner keeps it.

## Rules
- **Looking comes first.** Disks are locked in the kernel before anything else runs. Opening one for writing is a right of its own, for one disk and one job.
- **No key to the house in the computer.** While it runs from the plug, it gets neither the Wi-Fi nor a login. An installed one can [be given the Wi-Fi](#its-own-wi-fi), and even then not the password, only the key that is made from it. The way in goes from home to the phone to the computer, never the other way.
- **A new key for every start from the plug.** It lives in memory and is gone when the computer is switched off. A computer that has taken over makes its own.
- **The plug works without a model.** The agent runs on a machine at home. An old computer that turns out to be strong enough [works for its home](work.md) and can run a model there, from home or [from the stick](#at-its-own-screen-without-a-second-computer).
- **Small.** The aim is less than 64 MB for everything except a model, so that it starts quickly from a slow port and fits into a computer with 512 MB.

## On the disk
Whatever started a computer from the plug starts it from its own disk too, so the disk gets the same bytes. Behind them is a small part for what this computer keeps: its own lasting key, and the key of the home it obeys. Then come two places for newer systems, and the [jobs](work.md) that it keeps for its home.

- **The first sector is the switch.** It is cleared before anything else, and written last, when everything behind it was read back and is right. After a power cut the disk either starts BytesOS or nothing at all, and the plug finishes the job.
- **One disk, one job.** The kernel unlocks this disk and no other, and locks it again when the job is done or has failed.
- **What it keeps is there twice,** each with a sum, and written in turns. A power cut can only hit the copy that is not in use, and one that cannot be read any more does no harm.
- **An installed computer locks its disks at every start,** like one that runs from the plug.
- **A yes is for one disk at one start.** The computer gives every disk a number that is worth nothing after the next start. If a disk was swapped or the computer runs another system since the question, the yes is void. The phone reads what is on the disk from the computer itself, through the door, and shows that.

**Without the phone at all: a stick.** The drive that the phone shows also works from an ordinary USB stick. It is the same drive with one more line in it: whose it is. An old computer that starts from it opens its door on its own network cable, to this one home, and stays silent to everybody else.

```sh
tools/make-stick.sh "$(out/reach name)" stick.img
tools/write-stick.sh stick.img disk7                # on a Mac: looks first, and erases the stick only with --write
out/reach new                                       # when the computer has started: compare the six digits
out/reach -on latitude report                       # from here on as always
out/reach -on latitude install sda out/plug.img     # it asks here before it takes the disk
```

**Without a cable** the stick brings the Wi-Fi along:

```sh
out/reach wifi-file "Name of the Wi-Fi" wifi.cpio   # asks for the password, the file gets only the key
tools/make-stick.sh "$(out/reach name)" stick.img wifi.cpio
```

The computer joins, waits there for its home, and stays in this Wi-Fi when BytesOS is on its disk. Whoever finds such a stick can use your Wi-Fi, so erase it when you are done.

The line on the stick is no secret, it is only the name of your home. The computer has another key at every start, so the digits have to be compared each time, until BytesOS is on its disk. What a stick cannot do is press the keys: you choose it in the start menu of the computer yourself. Take the stick out after the installation: as long as it is in and starts first, the computer is a stranger again. `tools/stick-test.sh` does all of it with a virtual computer.

### At its own screen, without a second computer
Write `out/plug.img` onto a stick as it is, with no name in it. The old computer starts from it and does the rest itself, with a keyboard, or with a finger where the screen feels one:

| Key | What happens |
| --- | --- |
| `I` | **It puts BytesOS on one of its disks.** It lists the disks and what is on them. Everything on the chosen one will be gone, so it wants the word `erase`. Before that it asks what you call this computer. The system comes from the stick, not from the internet. |
| `W` | **It joins a Wi-Fi.** It lists the networks it hears and asks for the password. The new network counts only when it works, otherwise the computer goes back to the one before. The password is not kept, only the key that is made from it. |
| `A` | **You say what you want,** if a small AI runs there or has come on the stick. "Nothing may get lost" or "it takes ten minutes to start": when this computer can do something about it, it [offers that](small-models.md#its-first-job-what-does-somebody-want), and you press it or not. Otherwise the AI answers in words. |
| `N` | **It starts another computer** [over its network cable](#over-the-network-cable). This one needs BytesOS on its disk. |
| `K` | **It gets a stronger AI,** of a company or at home, with your own key. [More about it](#a-stronger-ai-with-your-own-key). |
| `S` | **It asks the stronger AI,** after it has shown you all of what would be sent. |
| `P` | **It shows your programs,** and lets the stronger AI write a new one for you. [More about them](programs.md). |
| `H` | **It lets a home in.** For ten minutes it answers whoever types `reach new` in the same network. Both sides show six digits, and both have to say yes. |

**With a finger** you choose the same things on the start screen. Under each question there are keys on the screen, and a tap on a line of a list chooses it. The word `erase` has to be typed with a finger, too. A key counts when the finger leaves it, or when the next one lands on the keys. So two thumbs can write, you can still slide away, and the second of two quick taps does nothing on the page that follows.

**On a tablet** the screen is often built in on its side. The kernel knows about sixty models by their names, and then picture, mouse and finger are turned from the start. On any other tablet tap "Switch off" and there "Turn the picture", or press `T`. Every time it turns to another side, until it is right. After an installation the tablet remembers it. `tools/setup-test.sh left|right|tall touch` tries all of that with virtual tablets. No real one has started BytesOS yet.

The order is up to you. A computer without a home is nobody's: no door is open, and nobody on the network hears from it. Only when another computer has started it over the network cable, that one hears a single word: BytesOS runs here.

**The AI can come along.** A stick has room for a small model, so the old computer answers questions with no internet and no second computer:

```sh
tools/make-stick.sh - stick.img small.gguf          # the "-" is a stick without a name
```

`A` brings the model from the stick into the memory, and then opens the page for questions. When BytesOS goes onto a disk, the model goes there too, and from then on it is ready after every start. The model lies behind the partition of the stick, where other systems see nothing. The start menu knows the sum of a list, and the list knows the sums of the files, so nothing else is ever started from there. It needs a processor from about 2009 on, and about 1.3 GB of memory for a model of 0.5 GB.

- **The first program asks, and nobody else.** The start screen only says that somebody pressed a key. Then it is ended, and the questions come on the plain page of text. No other program can draw that page, answer it or read what is typed there.
- **A stranger who is faster gets nothing.** In the window for a home, the first one to come can only compare digits. If the person at the computer types no, that one is sent away and does not come in again. Whoever comes and shows no digits takes nobody's place.
- **The stick stays shut otherwise.** Its driver is loaded only while the system or the AI is read from it, and taken out again.
- **A disk does not become a stick.** What belongs only on a stick, its mark, the name of a home and the key of a Wi-Fi, is wiped from the copy before it goes onto the disk. So is everything in the places that no file has.
- **Two equal disks can be told apart.** The list shows the end of the number that is printed on each of them. A disk that has BytesOS already is the only choice, because a computer can have it only once.
- **The system comes from the drive that started the computer.** Each drive has a number of its own in the start menu, so a second stick in the same computer is not mistaken for it.

`tools/setup-test.sh` does all of it with virtual computers. No real one has done it yet.

**Try it without an old computer.** This starts a virtual one and shows its screen in your browser. The keyboard and the mouse work there, and on a phone your finger and the text field under the screen:

```sh
tools/try.sh stick.img                        # then open http://localhost:4180
AT=0.0.0.0 tools/try.sh stick.img             # other devices in your house may open it too
WINDOWS=1 tools/try.sh stick.img              # with a pretended broken Windows on its disk, and a USB drive for its files
```

Its disk is a file, so you can type `erase` without fear. "Start without it" shows whether BytesOS starts from that disk. On a computer with another kind of processor, like a new Mac, every instruction is imitated: it takes about a minute to start, and the AI needs minutes for an answer. The virtual computer has no way into your network.

**An update can go wrong without harm.** The system that the phone put on the disk is never changed from afar. A newer one goes into a place behind it and is tried once. If home does not reach it within 15 minutes, or it does not even start, the one before comes back by itself. A newer one that was fine and later fails three starts in a row makes room for the first system.

**It comes back by itself.** When the kernel has a fault, the computer starts again after half a minute. When everything stands still, a small clock in the chipset does the same: most computers since about 2004 have one, and BytesOS winds it every five seconds. It stops winding when there is no first report ten minutes after the start, because then some part of the start hangs. `tools/freeze-test.sh` stops a virtual computer in this way.

**A new owner begins with the phone.** When the phone or a stick has started a computer, the home it had until then finds no open door until the next start without them, also if the cable is loose for a moment. So start it that way: a phone that comes to a computer that already runs does not shut its home out. BytesOS belongs on one built-in disk only, and an installation on a second one is refused. After an installation for another home the jobs of the one before end and nothing it says counts any more. Until the next start the new home can look at the computer, start another system and restart it, but it cannot keep anything on the disk.

**Without the phone** it belongs to one home. Home asks on its own network who is there, and only a computer that belongs to it answers. It opens the door to this one key and stays silent to everybody else: no other port is open. It takes no address from the router and knows no way to the internet, unless you choose [a stronger AI](#a-stronger-ai-with-your-own-key) or let it [start another computer](#over-the-network-cable). The address that every network card gives itself is enough for two machines on the same network. It is there over a network cable, or [over Wi-Fi](#its-own-wi-fi).

```sh
out/reach find                       # which of your computers are there now
out/reach -on latitude report        # speak to one of them by a piece of its label
out/reach -on latitude system KERNEL SYSTEM   # try another BytesOS in its memory
out/reach -on latitude update KERNEL SYSTEM   # the same, and keep it when it is fine
```

A new system in the memory is gone after the next start. The first system comes onto a disk only when the phone, a stick or somebody at its keyboard is there, and always with a yes.

`tools/install-test.sh` does all of it with three virtual computers.

### Its name and its time
**A name** helps when you have more than one old computer. Type it when BytesOS goes onto the disk, or give it from home. Its screen shows it, and home finds the computer by it:

```sh
out/reach -on latitude call "Kitchen laptop"
out/reach -on kitchen report
```

The name stays between the computer and its home. A stronger AI hears the maker and the model, and not this name. It is not in a description of the machine or in a capsule either.

**The time comes from home.** An old computer often does not know it: Windows keeps the clock of a computer on the time of the place, others keep it on the time of Greenwich, and with an empty battery it starts years ago every time. So home says with everything it wants what time it is where home is. The computer notes how far its own clock is behind that, shows the right time from then on, and remembers the difference on its disk. Its own clock is not touched, so a Windows on another disk finds it as it was.

- Without a home, a computer that has or had a Windows trusts its own clock, and any other shows no time.
- With an empty battery it shows no time after a start until home has spoken.
- When summer time begins, it is an hour off until home speaks to it the next time.

### A stronger AI with your own key
A small model knows a lot, but not everything. When it is stuck, the old computer can ask a large one: at OpenRouter, Claude, OpenAI or Grok with a key that you have from there, or any other that speaks the interface of OpenAI, such as one on your own strong machine. Press `K`, choose, and type the key. The computer asks one test question that has nothing of yours in it, and keeps the key only if an answer comes.

- **You see everything first, every time.** `S` asks for your question and then shows the whole text that would go out, page by page: the question, what the computer says about its parts, and the last two answers. Only `yes` on the last page sends it. `short` takes out what the computer says about itself. Numbers of disks and network cards are never in it.
- **There is no way into the internet before that.** A computer with BytesOS has no address there and asks for none. It asks the router for one when a stronger AI is chosen, and stops using it when you choose `0`. Nothing there waits for strangers, and it does not even answer a ping.
- **Two locked rooms.** One helper asks the router for the address, another one carries the question. Both see no files, no disks and no other programs, both have a list of the few things they may ask the kernel for, and the second one has no rights at all. The first program has all rights, so it never speaks to a stranger itself.
- **An answer is only text.** Everything in it that is no plain letter is taken out before it is shown. The computer never does what an answer says. You do.
- **An old clock is no problem.** Many old computers think that it is the year 2009, because their battery is empty. Then no certificate can be checked. So for that question the helper asks the router, or a public clock, for the time. Nobody can turn the time back that way to make an old certificate count again. The clock of the computer stays as it is.
- **The key lies on its disk and is not encrypted,** like the one of the Wi-Fi. Give it a key of its own with a small limit, which most companies offer. `0` wipes it. On a stick nothing is kept: the key is gone when the computer is switched off, unless you put BytesOS on the disk before that. And a stick does not touch the choice of a BytesOS that is on the disk already, nor use its key.

`tools/setup-test.sh old strong` does all of it with a virtual computer in a pretended internet. No real company has been asked by an old computer yet.

### Its own Wi-Fi
Many old laptops stand where no network cable is. So an installed computer can join the Wi-Fi of its home:

```sh
out/reach wifi "Name of the Wi-Fi"               # through the phone, before you unplug it
out/reach -on latitude wifi "Name of the Wi-Fi"  # or later, over a network cable
out/reach -on latitude wifi                      # has it joined, and if not, why?
out/reach -on latitude wifi-off                  # leave it, and erase the key from the disk
```

A phone with BytesOS can do it alone: when it [puts BytesOS on a computer](#copy-yourself), it asks whether that shall join its own Wi-Fi.

`reach` asks for the password and keeps it. The computer gets the key that is made from name and password, as every Wi-Fi device has it. The phone has only this key itself. This key lies on its disk and is not encrypted: who takes the disk out can use your Wi-Fi. It goes only to an installation that belongs to the same home, and the next installation on this disk erases it. A guest network that lets its devices see each other is a good place for such computers.

**On the Wi-Fi the same rules count as on a cable.** Only its own home gets an answer. It has no address there before the network has proved that it knows the password as well, and it takes none from the router.

**A new network is on trial.** If the computer is in a Wi-Fi and gets another one, that one counts only when it has joined there and its home comes to it through this very Wi-Fi. A question over a cable proves nothing, because the cable may be gone tomorrow. Only while the phone hangs on the computer it is enough to have joined, since somebody stands there. After two refusals or three minutes it goes back to the one before. So a wrong letter in the password does not lose a computer that stands in the attic.

**The station is our own,** about 700 lines in [wifi/](../wifi), in a language that does not let a wrong length write over memory. It knows WPA2 with AES and nothing weaker. A network that allows only WPA3 has to allow WPA2 as well for now. It runs as a process of its own that belongs to nobody, sees no file and no other process, and has a limit for memory and processor time. Of the rights over the whole computer it has two: to set up network cards, and to send and receive bare packets. That is still a lot. If somebody took it over through the air, they could disturb every network of this computer and speak on it. They could not read a file, start a program, or open the door, because that needs the key of its home.

**What we cannot prevent yet:** the messages with which an access point says goodbye are not protected. Anybody within reach can forge one and throw the computer out for a few seconds, also in the middle of an update. An update that breaks off changes nothing and has to be sent again.

**Which chips:** out of the box those that need no file of their maker: most of Atheros from about 2005 to 2014, and the oldest of Ralink and Realtek. The others of Intel, Realtek, Broadcom and Ralink need such a file. It is not ours, so it is not in this repo. Who unpacks the firmware packages of Debian into `build/firmware` gets a drive with these chips as well.

`tools/wifi-test.sh` tries the station against a pretended router. `tools/wifi-home-test.sh` does it with a whole computer that has no cable at all, begun with the phone or with a stick. Both use simulated radios. **No real Wi-Fi chip has tried it yet.**

## Limits known today
- Some computers accept only Microsoft's own systems under Secure Boot, or have a password on their start menu. There you have to change the setting once by hand.
- [The three ways to start](#when-it-stands-still) have only helped computers that we made stand still ourselves. Which real boards they help has to be tried.
- Whether every BIOS accepts the phone as a keyboard in the first seconds has to be tried. Old ones are known to be picky. The two that we have in simulated computers already differ: OVMF, a UEFI, hears it, and SeaBIOS, an old BIOS, does not.
- An installed computer that starts the new way (UEFI) gets a line "BytesOS" at the top of the start list that its BIOS keeps. The lines of others stay behind it. Without this line most would find the disk as well, by a file name that every BIOS should look for. How real ones behave we will see on the first ones.
- Some computers start only a file with the name that the one of Windows has, whatever their start list says. Owners of HP laptops from about 2012 on report that. So a disk that BytesOS has for itself carries its start files under that name too, `EFI/Microsoft/Boot/bootmgfw.efi` and the ones it needs beside it. `tools/stubborn-test.sh` tries it with a virtual computer that knows no other name. No real one of that kind has started like that yet.
- Some old BIOSes use even a newer socket only at the speed of USB 1.1. In a simulated computer it then takes about a minute to load BytesOS, and one more to put it on the disk. The phone shows how long it will take. An old USB hub, as in some keyboards and monitors, is as slow, and works in a simulated computer too.
- Computers from before about 2012 start the old way (BIOS), later ones the new way (UEFI). The drive needs both.
- Very old ones cannot start from USB at all, and those with a 32-bit processor need a kernel of their own. Neither is planned for the first version. A 32-bit computer says so on its screen and changes nothing.
- How many computers accept a phone as a drive has to be tried. Others have done it for years with Android, for example [phonestick](https://github.com/JinbaIttai/phonestick). [kintsugi-usb](https://github.com/jmagly/kintsugi-usb) shows the other way: a large stick that carries several agents and models itself.

## What we test with
First a virtual computer, because it can be broken and started again a hundred times. Then a few real old laptops and desktops that nobody uses any more: no virtual one shows how the BIOS of a real maker behaves. The order is the same for each:

1. Only look: does it take the phone as a keyboard and as a drive, does it start, are its disks untouched?
2. Then the BIOS settings: read, change one, change it back.
3. Then, on those whose disks hold nothing of value, install and hand over.

Each one becomes the first real entry of its model in the book.

`tools/zoo-test.sh` starts the drive on very different virtual computers at once. On December 29, 2026 it found the disks and the network card of all these, locked the disks, and left them as they were:

| Like | Processor, memory | Disks | Network card | Start |
| --- | --- | --- | --- | --- |
| a desktop of 2004 | the first 64-bit kind, 1 GB | IDE | RTL8139 | USB 1.1 |
| an AMD desktop of 2004 | Opteron, 768 MB | IDE | Tulip | USB 1.1, OHCI |
| a laptop of 2005 | Opteron, 512 MB. Too little for the start screen, so there is the page of text | IDE | Intel PRO/100 | USB 1.1 |
| an office computer of 2007 | Core 2 Duo, 2 GB | IDE | PCnet | USB 2.0 |
| an AMD desktop of 2008 | Phenom, 3 GB | IDE | Intel PRO/1000 | USB 2.0 |
| a workstation | Core 2 Duo, 1 GB | two kinds of MegaRAID SAS | Intel 82576 | USB 2.0 |
| a VMware machine | Core 2 Duo, 1 GB | PVSCSI and IDE | VMXNET3 | USB 2.0 |
| an old workstation | Opteron, 1 GB | two old SCSI cards, LSI 53C895A and AM53C974 | NE2000 | USB 1.1 |
| a small one without a network card | Core 2 Duo, 1 GB | an SD card and IDE | a USB network adapter | USB 1.1 |

The drive carries 481 drivers: for disks, RAID and SCSI cards, card readers, network cards, USB network adapters, keyboards, touchpads and touch screens. They need 18 MB together with the rest of the system.

Some of them need another one first, and a computer with a large system has a program that brings it when the kernel asks. BytesOS has none, so the drive says it in its own list: the driver for the network chips of Realtek, which very many boards have, gives up when the one for the second half of the chip is not there yet. Until December 30 the drive did not do that. No virtual computer has such a chip, so none of our rehearsals showed it. Since then every new drive has to pass `tools/drivers-test.sh`: a virtual computer loads all drivers, each in the order in which BytesOS does it, and all of them have to work. The network socket of a real computer with such a chip has not been tried yet.

**What has no driver yet stands on the page.** Under "Not used yet" the computer names each part that BytesOS would use and cannot: a Wi-Fi chip, a network card, a disk controller, a card reader, a USB controller or something on USB. It says who made it and its number, for example "Wi-Fi by Broadcom (14e4:4315)", and adds when its driver is there and does not run: for a Wi-Fi chip that mostly means that it needs a file of its maker. With that number anybody can look up what it needs, and the next version can bring it. Sound, cameras, graphics chips and Bluetooth are not on the list, because BytesOS has no use for them on such a computer so far.

**Home can bring a driver.** Every build of the drive also makes `out/drivers.zip`: about 500 more drivers, for rarer parts, all for the same kernel. It stays at home. When a computer lacks one, home looks it up, adds it and all that it needs to a copy of BytesOS, and starts that in the memory of the computer. Then it asks whether the part works:

```sh
out/reach drivers out/drivers.zip                     # through the phone
out/reach -on latitude drivers out/drivers.zip keep   # BytesOS is installed there: it stays
```

The driver runs in the memory first, always. Without `keep` it is gone after the next start. With it, what has helped goes onto the disk, together with what home brought before and is in use. A computer that needs such a driver gets its next version the same way, with `drivers` and `keep` and the new `drivers.zip`: `update` alone would leave the driver out. A driver that wants a file from the maker of its chip, as most for Wi-Fi do, does not get far: these files are not in the store yet, and home says which one it would be. `tools/bring-test.sh` does all of it with a virtual computer that has a network card from the nineties. No real computer has got a driver this way yet.

Most had started after half a minute there, those with USB 1.1 of the Intel kind after about two minutes. A netbook with a 32-bit processor cannot run this system. It says so on its screen, and nothing on it is changed. Virtual parts behave better than real ones, so this list promises nothing about a real computer. A pretended LSI SAS1068 was not a success: its driver is on the drive and finds it, but the disk behind it does not show up.

## Steps
Each one is finished when it has run and its result is written down.

| | Step | Checked by | State |
| --- | --- | --- | --- |
| 1 | The phone shows a drive and turns into a network card | another computer sees both, the bytes on the drive are right | works: another computer sees drive, keyboard and network card after 5 seconds, all files are right, writing is refused |
| 2 | A small system for computers: kernel, first program, locked disks, a report | a virtual computer, started in the old way, the new way and with Secure Boot on | works: five virtual computers, the disks are the same before and after. The first report comes after 13 to 30 seconds |
| 2a | Only a drive, for a picky BIOS, and everything again when BytesOS runs | a pretended picky BIOS, a virtual computer that gets nothing but the drive, and another real computer on the cable | works |
| 2b | Starting without the BIOS menu: the file for Windows and Linux, the phone as a keyboard | a virtual computer first, then real ones of several makers | the phone presses keys. In a [simulated computer](https://github.com/youngharold/second-shift/blob/main/tools/virtual-pc.py) with UEFI, also with Secure Boot, it opens the settings with them, and the buttons of its page, pressed by a test program, choose BytesOS there. Nobody touches the computer. The old BIOS there does not hear it. No real one has seen them yet |
| 2c | BIOS settings: read all, copy, change one, change it back | the first Dell, HP or Lenovo we get | two settings work with pretended ones, see [above](#an-agent-that-knows-the-bios) |
| 2d | The same by looking at the screen | the virtual computer first, its BIOS has a menu too | planned |
| 3 | Code, yes, and the way from home through the phone | strangers, a second phone, another computer and somebody in between are refused; another BytesOS starts in the memory and has the same key | works with virtual computers, also with Secure Boot on |
| 3b | [The phone is the screen](#when-its-own-screen-is-broken) of a computer whose own is broken | the picture on the phone is the same to the last point, keys and a finger there do something | works with virtual computers and a pretended phone, also without a graphics chip, and with a real phone and a pretended computer |
| 4 | The first real old computer | its disk has the same checksum before and after | planned |
| 4b | Find a fault that we made on purpose, explain it, repair it, take the repair back | the virtual computer, with ten different faults | planned |
| 5 | Install on the disk after a yes, in the virtual computer | power cut at any moment: it starts, or the plug can finish the job | works: 400 power cuts on a pretended disk, and three virtual computers whose power went in the middle of the work. The plug finished it, and they started from their own disk, also with Secure Boot on. Their other disk was as before |
| 6 | Its own network, rehearsal and handover | three starts without the phone, one after a power cut | works with virtual computers: home finds it by its name, strangers hear nothing, a new system starts in its memory over the network, and it comes back after three power cuts. The rehearsal is not yet done by BytesOS itself |
| 6a | [Copy yourself](#copy-yourself): the phone alone puts BytesOS on the computer and is a drive no more | nobody touches the computer. It starts from its own disk, answers in the house, goes off and comes back when the phone wants it. One without a cable gets the phone's Wi-Fi | works with virtual computers, a simulated radio and a pretended phone |
| 6b | Two places for a system on the disk, updates over the network | power cut at any moment of an update: the old one or the new one starts | works with virtual computers: an update runs after half a minute, a broken one makes room for the one before after about a minute, and with a damaged place the first system stays |
| 6c | It [works for its home](work.md): programs that home sends run there, locked in | a program that tries everything to get out | works with virtual computers: about 70 ways out are shut, and a program that eats all of the memory, has thousands of children or never rests leaves the others alone |
| 6d | [Its own Wi-Fi](#its-own-wi-fi) | a computer without any cable: a wrong password, a restart, a new network that does not work | works with simulated radios |
| 6e | [A stronger AI with the owner's own key](#a-stronger-ai-with-your-own-key), and the way into the internet that it needs | nothing goes out before a yes, a wrong clock, a restart, and the key is gone after `0` | works with virtual computers and pretended companies |
| 7 | The same on the first real old computer, then the phone is unplugged | it does its job for a week without help | planned |
| 8a | Over the network cable, with neither | a computer on a cable | works with virtual computers: old BIOS, UEFI and Secure Boot |
| 8b | One computer starts the next, and that one puts BytesOS on its own disk | two computers on the cables of one router, or one cable straight between them | both work with virtual computers |
| 8 | A stick, for people without such a phone | a computer without the phone | works with virtual computers over a network cable: only its own home finds it, and installs after a yes. With simulated radios also without any cable: the stick brings the Wi-Fi along. No real computer has started from it yet |
