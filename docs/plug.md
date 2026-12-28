# The plug: BytesOS for an old computer, out of your pocket

**Begun on December 28, 2026. The first two steps run: the phone is the drive, the keyboard and the network card, and virtual computers start BytesOS from it. No real old computer has tried it yet.**

You plug an old phone into an old computer and switch the computer on. It starts BytesOS from the phone, without touching its own disk. The agent at home can then look at it, say what it is good for, and set BytesOS up on it after a yes. When the computer can start and get online by itself, it takes over. **You unplug the phone and use it for the next one.**

## Two kinds of plug

| | An old phone with our system | A USB stick with a small Wi-Fi adapter |
| --- | --- | --- |
| What the computer sees | first a USB drive to start from, then a network card | a drive and a Wi-Fi adapter |
| Drivers the computer needs for the network | one that is part of every Linux kernel | the one for that adapter, and the software its maker wrote for it |
| Who knows the Wi-Fi password | only the phone | the stick |
| What it can show | code, progress and questions, on its own screen | nothing |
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

The phone presses keys only after a tap on its own screen, only while the computer starts, and shows each key it presses.

## What happens
1. The phone is told "be a plug". It shows itself to the computer as a USB drive with one small system on it, and shows a code.
2. The computer starts from USB. The whole system goes into its memory. From here on it does not need the drive any more, and its own disks are locked against writing.
3. The phone turns from a drive into a network card. Computer and phone find each other over the cable alone.
4. The computer shows the same code. The owner compares the two and says yes on the phone.
5. The agent at home reaches the computer through the phone, and only through it. It looks at processor, memory, disks and their health, and writes a short report: what works, what is worn out, what this computer could still do.
6. Everything that changes something needs a yes, on the phone or at home: copying files away, repairing a start, or installing BytesOS for good.
7. Without that yes, nothing stays: pull the plug, switch the computer off, and it is as it was before.

## The computer takes over
The phone is the loader, not a part of the computer. It stays plugged in until the computer has shown that it does not need it.

1. **Ask.** The owner sees what is on the disk, what would be lost and what can be copied away first. Then comes the yes, for this one disk.
2. **Install.** BytesOS goes onto the disk with its start area, twice: a version that runs, and room for the next one, so that a bad update can go back.
3. **Its own network.** The agent looks for a way online that belongs to the computer: a cable, or its own Wi-Fi chip with the driver and files it needs. The owner enters the Wi-Fi password at the computer or allows the phone to hand it over. If there is no such way, the phone says so, and names what is missing.
4. **Rehearsal.** The computer restarts from its own disk with the phone still plugged in, but silent: no drive, no network. It has to come up, get online, find the house and answer the agent, three times in a row, once of them after the power was cut.
5. **Hand over.** Only then the phone says "you can unplug me". The computer is a device of the house of its own, with a key of its own, and the key of the plug is void.
6. **Way back.** If the rehearsal fails, the phone takes over again by itself, and the agent goes on from there. The same plug also rescues a computer that does not start one day.

## Finding faults and repairing
The same plug helps a computer that is broken and is meant to keep its own system. Nothing is installed then: the agent looks, explains, repairs after a yes, and leaves.

1. **Look.** Disk health, memory test, heat, fans, battery, the logs of the installed system, files that are missing or damaged, a full disk. All of it without changing anything.
2. **Explain.** One page in plain words: what is wrong, how sure the agent is and what it saw, what can be done, what each way costs, and what could be lost.
3. **Save first.** Before a repair, everything the repair could harm is copied to a place the owner names. No room for a copy, no repair without a second yes.
4. **Repair one thing.** Then look again whether it helped. If not, take it back.
5. **Hand over a record.** What was found, what was done, how to undo it.

What it learns about a fault goes into the book of computers as well: the sign, the cause, what helped. Never anything that belongs to the owner.

## While Windows is running
**State, December 28, 2026: planned.** Often the computer starts, and only something in it is wrong. Then nobody wants to restart it. You visit your family, plug the phone in, and tell the phone what is wrong.

1. **You plug it in.** To the running system the phone is a drive with one small program on it, the helper, and a network card that leads to the phone and nowhere else.
2. **Somebody at the computer says yes twice:** they start the helper, and Windows asks whether it may change things. Both screens show the same four digits, so that the right two have found each other. The phone never gets past a locked screen and never guesses a password.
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

- **Yours, or you were asked.** At the first start of every computer BytesOS asks whose it is, and writes the answer into the record.
- **A person's lock stays a person's lock.** Passwords, accounts and encrypted disks belong to somebody. BytesOS does not guess or break them. Their owner types the password, on that computer.
- **No looking at private things.** To find a fault it needs health, logs and system files, not photos, messages or saved passwords. If a repair needs more, it asks and says why.
- **Nothing hidden.** The screen of the computer and of the phone show what is happening. Nothing stays behind that the owner was not told about.
- **No break-ins, no theft.** It does not scan or enter other people's machines or networks, and it carries nothing away.
- **A record that the agent cannot change.** Every look, every key and every change is in it, and the owner keeps it.

## Rules
- **Looking comes first.** Disks are locked in the kernel before anything else runs. Opening one for writing is a right of its own, for one disk and one job.
- **No key to the house in the computer.** While it runs from the plug, it gets neither the Wi-Fi password nor a login. The way in goes from home to the phone to the computer, never the other way.
- **A new key for every start from the plug.** It lives in memory and is gone when the computer is switched off. A computer that has taken over makes its own.
- **The model is not on the plug.** The agent runs on a machine at home. An old computer that turns out to be strong enough can run a model of its own later.
- **Small.** The aim is less than 64 MB for everything, so that it starts quickly from a slow port and fits into a computer with 512 MB.

## Limits known today
- Some computers accept only Microsoft's own systems under Secure Boot, or have a password on their start menu. There you have to change the setting once by hand.
- Whether every BIOS accepts the phone as a keyboard in the first seconds has to be tried. Old ones are known to be picky.
- Computers from before about 2012 start the old way (BIOS), later ones the new way (UEFI). The drive needs both.
- Very old ones cannot start from USB at all, and those with a 32-bit processor need a kernel of their own. Neither is planned for the first version.
- How many computers accept a phone as a drive has to be tried. Others have done it for years with Android, for example [phonestick](https://github.com/JinbaIttai/phonestick). [kintsugi-usb](https://github.com/jmagly/kintsugi-usb) shows the other way: a large stick that carries several agents and models itself.

## What we test with
First a virtual computer, because it can be broken and started again a hundred times. Then a few real old laptops and desktops that nobody uses any more: no virtual one shows how the BIOS of a real maker behaves. The order is the same for each:

1. Only look: does it take the phone as a keyboard and as a drive, does it start, are its disks untouched?
2. Then the BIOS settings: read, change one, change it back.
3. Then, on those whose disks hold nothing of value, install and hand over.

Each one becomes the first real entry of its model in the book.

## Steps
Each one is finished when it has run and its result is written down.

| | Step | Checked by | State |
| --- | --- | --- | --- |
| 1 | The phone shows a drive and turns into a network card | another computer sees both, the bytes on the drive are right | works: another computer sees drive, keyboard and network card after 5 seconds, all files are right, writing is refused |
| 2 | A small system for computers: kernel, first program, locked disks, a report | a virtual computer, started in the old way, the new way and with Secure Boot on | works: three virtual computers, 13 to 15 seconds, the disks are the same before and after |
| 2b | Starting without the BIOS menu: the file for Windows and Linux, the phone as a keyboard | a virtual computer first, then real ones of several makers | the phone presses keys, no BIOS has seen them yet |
| 2c | BIOS settings: read all, copy, change one, change it back | the first Dell, HP or Lenovo we get | planned |
| 2d | The same by looking at the screen | the virtual computer first, its BIOS has a menu too | planned |
| 3 | Code, yes, and the way from home through the phone | a wrong code and a second computer are both refused | planned |
| 4 | The first real old computer | its disk has the same checksum before and after | planned |
| 4b | Find a fault that we made on purpose, explain it, repair it, take the repair back | the virtual computer, with ten different faults | planned |
| 5 | Install on the disk after a yes, in the virtual computer | power cut at any moment: it starts, or the plug can finish the job | planned |
| 6 | Its own network, rehearsal and handover | three starts without the phone, one after a power cut | planned |
| 7 | The same on the first real old computer, then the phone is unplugged | it does its job for a week without help | planned |
| 8 | A stick with a Wi-Fi adapter, for people without such a phone | a computer without the phone | planned |
