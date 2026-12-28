# The plug: BytesOS for an old computer, out of your pocket

**Designed on December 28, 2026. The phone side can be built with what is there, the computer side comes next.**

You plug one thing into an old computer and switch the computer on. It starts BytesOS from there, without touching its own disk. A minute later the agent at home can look at it, say what it is good for, and begin to work on it after a yes.

## Two kinds of plug

| | An old phone with our system | A USB stick with a small Wi-Fi adapter |
| --- | --- | --- |
| What the computer sees | first a USB drive to start from, then a network card | a drive and a Wi-Fi adapter |
| Drivers the computer needs for the network | one that is part of every Linux kernel | the one for that adapter, and the software its maker wrote for it |
| Who knows the Wi-Fi password | only the phone | the stick |
| What it can show | code, progress and questions, on its own screen | nothing |
| For whom | whoever has one: the phone comes first here | everybody else, with the same system on it |

The phone wins on the point where most live systems fail: the Wi-Fi chip in an old computer often needs a driver or a file that is not there. With the phone as the network card it does not matter which chip is inside, or whether there is one at all.

## What happens
1. The phone is told "be a plug". It shows itself to the computer as a USB drive with one small system on it, and shows a code.
2. The computer starts from USB. The whole system goes into its memory. From here on it does not need the drive any more, and its own disks are locked against writing.
3. The phone turns from a drive into a network card. Computer and phone find each other over the cable alone.
4. The computer shows the same code. The owner compares the two and says yes on the phone.
5. The agent at home reaches the computer through the phone, and only through it. It looks at processor, memory, disks and their health, and writes a short report: what works, what is worn out, what this computer could still do.
6. Everything that changes something needs a yes, on the phone or at home: copying files away, repairing a start, or installing BytesOS for good.
7. Pull the plug and switch the computer off, and it is as it was before.

## Rules
- **Looking comes first.** Disks are locked in the kernel before anything else runs. Opening one for writing is a right of its own, for one disk and one job.
- **No key to the house in the computer.** It gets neither the Wi-Fi password nor a login. The way in goes from home to the phone to the computer, never the other way.
- **A new key for every start.** It lives in memory and is gone when the computer is switched off.
- **The model is not on the plug.** The agent runs on a machine at home. An old computer that turns out to be strong enough can run a model of its own later.
- **Small.** The aim is less than 64 MB for everything, so that it starts quickly from a slow port and fits into a computer with 512 MB.

## Limits known today
- Secure Boot starts only signed systems. It has to be switched off in the computer's settings, until there is a signed version.
- Computers from before about 2012 start the old way (BIOS), later ones the new way (UEFI). The drive needs both.
- Very old ones cannot start from USB at all, and those with a 32-bit processor need a kernel of their own. Neither is planned for the first version.
- How many computers accept a phone as a drive has to be tried. Others have done it for years with Android, for example [phonestick](https://github.com/JinbaIttai/phonestick). [kintsugi-usb](https://github.com/jmagly/kintsugi-usb) shows the other way: a large stick that carries several agents and models itself.

## Steps
Each one is finished when it has run and its result is written down.

| | Step | Checked by |
| --- | --- | --- |
| 1 | The phone shows a drive and turns into a network card | another computer sees both, the bytes on the drive are right |
| 2 | A small system for computers: kernel, first program, locked disks, a report | a virtual computer, started in the old and in the new way |
| 3 | Code, yes, and the way from home through the phone | a wrong code and a second computer are both refused |
| 4 | The first real old computer | its disk has the same checksum before and after |
| 5 | Repairs and copies after a yes | on a disk that may break |
| 6 | The same on a stick with a Wi-Fi adapter | a computer without the phone |
| 7 | Install for good | the long-term aim |
