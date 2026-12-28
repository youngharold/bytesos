# The helper: the phone looks after a Windows computer

**Begun on December 28, 2026. Both programs run, and every look and every repair works on a pretended computer. The real program ran in Wine, over a network like the one on the cable. Nobody has started it on a real Windows yet.**

A computer still starts Windows, but something is wrong with it. You plug the phone in. A drive appears, with one program on it. You start it, Windows asks whether it may, and the phone and the computer show the same four digits. From then on the phone shows what is wrong and proposes repairs. **Nothing is changed before a person has said yes on the phone to exactly this change.** When you pull the cable, the program ends and clears up after itself.

The helper can only know that the *phone* has said yes. So its window on the computer shows every proposal with its way back as well, and somebody who sits there can compare.

It is for somebody who sits at the computer and wants help. It cannot get past a locked screen, reads no passwords, does not start hidden, and stays nowhere.

## How to use it
1. Plug the phone in and choose the helper on it.
2. On the computer, open the drive and start `helper-amd64.exe`. On a computer with an ARM processor it is `helper-arm64.exe`. Nothing is installed.
3. Windows asks whether this program may make changes. It says "unknown publisher", because the program is [not signed](#what-windows-thinks-of-it). Without this yes it cannot look at disks and logs.
4. Both screens show four digits. If they are the same, say yes on both.
5. Look at what the phone shows. For a repair it says first what would happen, how long it takes and what the way back is. Then you decide.
6. Say goodbye on the phone or pull the cable. Do not close the window and do not sign out while a repair runs. If it happens, Windows gives the helper about five seconds. In this time it starts the print service again, puts waiting jobs and settings back, tells Defender to stop, and clears up. A check of the Windows files is then broken off, and a folder can stay, [see below](#what-it-cannot-do-and-what-nobody-has-tried). Ctrl and C is different: a repair is finished first.

The window on the computer shows every look, every proposal and every change while it happens.

## What it can do
These lists are complete. The phone can only name one of these actions. What is not in the list the helper cannot do, whoever asks.

### Looks: they change nothing and need no yes

| Name | What it finds out | Where it looks |
| --- | --- | --- |
| `system` | which Windows, which computer, when it was restarted | WMI, version of Windows, whether a restart is waiting |
| `space` | how full the drives are, how much old temporary files take | WMI, sizes and dates of temporary files |
| `disks` | health of the disks inside | WMI: what the disks say about themselves |
| `errors` | serious errors of the last 14 days | the logs System and Application, only numbers, times and names of programs |
| `updates` | last update, updates that failed | the history of Windows Update |
| `devices` | devices without a driver or with a fault | WMI: the list of the Device Manager |
| `autostart` | programs that start with Windows | the Run keys of the registry and the Startup folders |
| `virus` | is the protection on, what did it find | WMI: Microsoft Defender and the Security Center |
| `network` | address, router, names of websites, internet, proxy | WMI, one ping to the router, the page with which Windows itself tests the internet |
| `load` | how busy processor and memory are, and with what | WMI: the numbers of the Task Manager |
| `battery` | how worn the battery is | WMI, or the battery report of Windows |
| `print` | does the print service run, is a job stuck | the service, number and age of the waiting jobs |

A look says how things are in short plain sentences, with one of four words: good, careful, bad, unknown. It names repairs that may help.

### Repairs: each one needs its own yes

| Name | What it does | Reads | Changes | Way back |
| --- | --- | --- | --- | --- |
| `temp` | delete old temporary files | the two folders for temporary files | files older than 7 days in them are gone | none, and the plan says so |
| `print` | restart a stuck print queue | the print service and its folder | waiting jobs leave the queue, the service is restarted | the jobs can be put back until the helper ends |
| `network` | new address from the router, forget remembered names | the network cards, never the phone's | the address may be another one | none is needed |
| `files` | check and repair the files of Windows, with DISM and SFC | the files of Windows | damaged ones are replaced by Microsoft's originals | a restore point is made first, if they are switched on |
| `scan` | search for viruses with Microsoft Defender | files, as Defender does it | Defender locks away what it finds | Protection history in Windows Security |
| `autostart` | switch off one program that starts with Windows, or on again | the look autostart | one note in the registry, the same that the Task Manager writes | it is switched back, also at a later visit or by hand |
| `update` | try a failed update again | what Microsoft offers for this computer | the update is loaded and installed | a restore point is made first, if they are switched on; many updates can be removed |
| `point` | make a restore point | whether they are switched on | there is one more restore point | none is needed |
| `report` | leave a report for the owner | what was done in this visit | a text file on the desktop | the file is deleted |
| `undo` | take a repair of this visit back | what the helper has kept for it | it is as before the repair | do the repair again |

Every repair goes the same way:

1. **Plan.** The helper looks at what it would do, now, on this computer: how many files, which update, which entry. It changes nothing.
2. **Yes.** The plan has a random number. The yes names that number. It counts once, and only for ten minutes.
3. **Do.** Where a restore point is promised, it is made first. If Windows does not make it, the repair does not begin.
4. **Look again.** Where there is a look for the same thing, the helper repeats it and shows the result, also when it did not help. After a repair that was broken off it does not look again.
5. **Back.** What the helper can take back itself, it takes back with a plan and a yes of its own, until it ends.

A look can be broken off at any time and ends by itself after two minutes, a plan after fifteen. While a repair runs the computer does not fall asleep by itself. Closing the lid still sends it to sleep. A repair that has begun is finished, even when the cable is pulled, because half a repair is worse than none. Only the search for viruses can be stopped in the middle.

Three details that are easy to miss:

- **Temporary files** have no way back, and the plan says so. The helper takes only files that are older than seven days, both by their date and by when they were put there. That is the age at which Windows' own cleaning takes them. It never follows a link out of the folder, and it leaves the folder alone if the folder itself is a link.
- **Restore points.** Windows makes at most one a day and says "done" even when it has made none. So the helper sets the documented value `SystemRestorePointCreationFrequency` for this moment, puts it back at once, and counts whether there really is a new one. On many computers restore points are switched off. Then the plan says that there is no way back. One visit makes five at most, because new ones push old ones out. After that, repairs that need one are not proposed any more.
- **The print queue.** Services that need the print service, like Fax, are stopped before it and started again after it. If one does not start, the result says so. A job is not put back when a newer one has taken its number.

## What stays private
- Names of people and computers, serial numbers and account numbers are not read, or are left out at once.
- Addresses, places of files and commands are sometimes needed to help. They are sent separately, for the phone's screen only. They go neither into the record nor to a model.
- The same goes for names that people give: files in the Startup folders, phones, headphones and other Bluetooth devices, printers. Everywhere else they are called "File 1a2b3c4d in the Startup folder" or "A Bluetooth device". Of a script that starts with Windows only the name of its entry is told.
- Names of programs, updates, parts of the computer and viruses are in the findings, because without them nobody could decide.
- A test runs all looks and all repairs on a computer full of marked private names: once when they work, once when the repair itself fails, and once when nothing answers. It looks for them in the findings, plans, results, errors, the report, the record, and in what a model gets.
- Besides talking to the phone, the look `network` sends two things: one ping to each router that a network card names, and one visit to the page `msftconnecttest.com` with which Windows itself tests the internet. It sends no word about itself. Windows Update, DISM and Defender talk to Microsoft when a repair needs them.
- The report goes onto the desktop of the computer only as a repair of its own, with a yes.

## The record on the phone
The phone writes down each look, each plan, each yes, each no and each result, one line of JSON each, at once and safely on its storage. After the visit the file is packed with gzip. The program can only add to it. One visit can take 1 MB at most, all together 16 MB or 1,000 visits; then the oldest go.

Why gzip: the phone's part uses nothing but Go's own library, and that writes neither xz nor zstd. For files as small as these it makes no difference. The record of a visit with twelve looks and six repairs has 7,283 bytes. Packed it has 2,251 bytes with gzip, 2,230 with zstd and 2,292 with xz.

## Phone and helper talk
**Only over the cable.** The phone is a network card for the computer, and both ends of this cable have fixed addresses, the same on every phone. They say nothing about whose phone it is.

| | Card | Address |
| --- | --- | --- |
| Computer | `02:62:79:74:65:01` | whatever Windows gives it |
| Phone | `02:62:79:74:65:02` | `fe80::62:79ff:fe74:6502`, and `169.254.98.121` for computers without IPv6 |

The helper looks for the card with the first address and uses no other. The phone listens on port 4243, on this card only. The network of the house is never used.

**The helper calls, the phone listens.** The other way round Windows would ask about its firewall, and the hole in it would stay after the visit.

**Four digits.** This is the numeric comparison that Bluetooth uses. Both make a fresh key (X25519). The phone first sends a promise about its random number (SHA-256), then the computer sends its number, then the phone shows its own. The four digits follow from both keys and both numbers. Somebody in between has one try with a chance of 1 in 10,000, and the people see it when it fails. Both have to say yes. Until then nothing else is understood.

**After that** every message is encrypted and numbered (AES-256-GCM, one key for each direction, from HKDF). A message that was changed, repeated or left out ends the talk.

**Every message has a limit.** 64 KB at most, one JSON value of a known form, unknown fields are an error. 40 lines, 60 things to choose from, 240 bytes a line. Both sides clean what they get: control characters go, long lines are cut. Fifteen seconds without a word, and the other side counts as gone.

What the phone can say:

| `do` | with | meaning |
| --- | --- | --- |
| `list` | | what can you do |
| `look` | `name` | one look |
| `plan` | `name`, `with` | what would this repair do |
| `yes` | `plan` | do it, the number of the plan |
| `stop` | | break off the look |
| `still there` | | every three seconds |
| `end` | | goodbye |

There is no word for a command, a path or a program. A value in `with` has to be one of the words that the action lists, or the number of something that a look of this visit has found. The helper checks both again.

What the helper says: `still there`, `step` with percent and a line while a repair runs, and `answer` with `actions`, `found`, `plan`, `done`, or with `why` when it did not work.

## A model may propose, not agree
A small model on the phone or at home can choose what to look at next. It gets a menu, made of the phone's own list of actions and not of words that a computer sends. Then it writes one line: `look disks`, `fix temp`, or `say` and up to three sentences. Anything else is an error and nothing happens. **It has no word for yes**, so a yes can only come from a finger. What the computer says is given to the model as facts and not as orders, because names on a computer are chosen by whoever wrote a program, and that can be a virus.

## What Windows thinks of it
The program is not signed. We do not try to get around any protection of Windows.

| Protection | What it does with the helper | What the owner can do |
| --- | --- | --- |
| The question about changes (UAC) | shows "unknown publisher" | say yes or no |
| SmartScreen | normally silent: it checks files that carry the mark of a download, and a drive like the phone's cannot carry it | |
| Smart App Control, on some new installations of Windows 11 | **blocks it.** There is no exception for one program | leave it on and do without the helper, or switch it off in Windows Security. Since April 2026 a current Windows 11 can switch it on again; before that only a new installation could |
| S mode | blocks every program that is not from the Store | |
| A company's rule against programs from USB | blocks it, as it should | ask the company |

The helper never tells anybody to switch a protection off. If it does not start, the phone can only say why.

The honest way out is a signature. All of these cost money or need an account and terms, so **it is a decision for the owner of this project**:

- A foundation for open source, SignPath, signs for free. The publisher shown is then the foundation. It wants the program built by an automatic service from public code.
- Microsoft's own signing service, about 10 dollars a month, for companies, and for persons in the USA and Canada.
- A certificate from a certificate company, about 150 to 300 dollars a year.

With a valid signature from one of these, Smart App Control lets a program run even when Microsoft does not know it yet.

## How it is made so that little can go wrong
- **No command lines from outside.** It starts five programs of Windows and Defender's, each by its full place, with words that are written in this program: `dism`, `sfc`, `wevtutil`, `ipconfig`, `powercfg`, `MpCmdRun`. No PowerShell and no `cmd`.
- **Every language.** It asks Windows for numbers and names that are the same everywhere (WMI, XML of the log, the interface of Windows Update). DISM can speak English. For SFC it reads the log, which is always English, and knows Microsoft's sentences in English, German, French and Spanish as a second way.
- **Nothing from ordinary programs.** The helper has more rights than the programs of the person at the screen, and one of those may be bad. So it throws away the environment it was started with and takes that of the computer. It finds the folders of the person from a place that only administrators can change. What programs of Windows write for it goes into a folder that only administrators can open. It opens no place on the network, because it would sign in there. For that it looks at each part of the way to a folder of the person, and leaves the folder alone if one part leads somewhere else.
- **Nothing half.** All programs that it has started end with it. Only one helper can run at a time. The part of the drive it runs from is loaded whole, so pulling the cable does not break it.
- **Autostart** is switched off the way the Task Manager does it. The entry stays, and Windows notes that it is off. So everybody can switch it on again without the helper. Entries of a virus scanner cannot be switched off. What counts is where their program lies, not their name. If Windows does not say which scanner is there, the helper switches nothing off.
- **Whoever sits at the screen** may not be the administrator whose password was typed. The helper finds the person at the screen and takes their temporary files, their autostart and their desktop.

## Build and test
```
helper/build.sh
```
builds everything into `out/helper`: the two programs for Windows (7.3 and 6.7 MB), the phone's program (3.2 MB) and the pretended helper. It needs Go 1.25.6. The helper uses `golang.org/x/sys` besides Go's own library, the phone's part uses nothing.

Try it without a phone and without Windows, in two windows:
```
cd helper/phone && go run ./try
cd helper && go run .
```
The second one pretends to be a sick computer. `-pretend testdata/healthy.json` is a healthy one.

| Test | What it shows |
| --- | --- |
| `go test ./...` in `helper` and in `helper/phone` | whole visits with a pretended phone and a pretended computer: each look, each repair, no yes, a yes that is too old, a pulled cable, a window that is closed at the worst moment, somebody in between, a computer that does not answer, private things |
| `helper/fuzz.sh` | eight targets get broken and random input: messages, the log of Windows, words of programs in any language, answers of WMI, lines of a model |
| `helper/wine-test.sh` | the tests of the helper as a program for Windows, in Wine. 13 of them ask the real Windows interface |
| `helper/cable-test.sh` | the finished program for Windows, in Wine, calls the finished phone program over a network card with the real addresses |

State on December 28, 2026: all 66 tests pass, also with Go's race detector. In Wine all tests of the helper pass with the ARM program. The amd64 program passes the 13 that ask the real Windows interface, and the visit over the cable. The emulator that it had to run in broke down in the others under load. The fuzz targets found one look that said nothing when no drive told its size. After that nothing broke in 41 million runs, and in another 23 million with the program as it is now.

An independent reviewer read the first version completely and found 25 things. The worst were an environment that a bad program could have changed, folders that others could open, and a window that is closed in the middle of a repair. A second look at the corrections found 11 more, the worst that signing out did not reach the helper, and that a search for viruses went on after the window was closed. All of them were worked in, and most have a test of their own. Nobody else has read those last corrections.

## What it cannot do, and what nobody has tried
- **It has never run on a real Windows.** The recorded answers in `testdata` are made up from Microsoft's documentation and from examples that people have published. They were not recorded on one computer.
- Wine has no Defender, no Windows Update, no restore points, no DISM, no SFC and no health of disks. The code for these is only checked against the documentation.
- That the helper does not follow a link out of the temporary files is tested on another system. Wine cannot make such links.
- That Windows waits those five seconds when somebody closes the window or signs out comes from Microsoft's documentation. For signing out the helper has a window that nobody sees, because Windows tells a program like this nothing otherwise. In Wine it was tried that this window hears the word, and that the helper clears up after Ctrl and C.
- The phone's side has run on a computer, not on the phone yet. The network card with the fixed addresses is [planned](plug.md).
- Windows 10 and 11, 64 bit. Windows 7, 8 and all 32-bit versions cannot run it.
- Autostart shows the Run keys and the Startup folders. Services, planned tasks and apps from the Store are not shown.
- The wear of a disk is often not told by Windows, above all for disks behind a RAID or on USB.
- It installs no drivers of makers. For a device without a driver it can only point to Windows Update.
- An update that wants its terms accepted, or asks something, is left to the owner.
- The sentences are in English only.
- **Windows itself remembers** that a program was started and that a device was plugged in, as with every program and every USB stick. The helper does not touch these traces, and it should not.
- If the computer loses its power, or somebody ends the helper in the Task Manager, it can clear up nothing. Folders called `bytesos-kept-…` can then stay in `Windows\Temp` and next to the print queue. The next helper deletes them, and with them print jobs that were waiting. The print service stays stopped until the next start of Windows. If it happened while a restore point was made, `SystemRestorePointCreationFrequency` stays 0. Windows then allows more than one restore point a day, and nothing else is different.
- If the window is closed while DISM works, Windows may not let go of the folder in `Windows\Temp` in time. Then it stays until the next helper.
- The helper cannot tell that a program is a virus scanner if the scanner has not told Windows its place.
- Temporary files that somebody has moved to another folder are not found.

### First time on a real Windows
With the owner of that computer next to it, in this order:

1. `helper-amd64.exe -look` in a window that was opened as administrator. It prints what it finds and changes nothing, except for a folder of its own in `Windows\Temp` that is gone at the end, and folders that an earlier helper has left there.
2. The tests against the real Windows. They write and delete one key of their own, `HKLM\SOFTWARE\BytesOS helper test`:
   `GOOS=windows go test -c -o helper-test.exe .`, then `helper-test.exe -test.v -test.run Real`
3. A visit with the phone program, first only looks, then `point`, `network`, `print`, and then the longer repairs.
4. Things to look at on the way: the window closed and somebody signed out in the middle of `print`; the names of the waiting files in the print queue; a person at the screen who is not the administrator; a desktop in OneDrive; a folder that is a junction.

## What the start screen needs
```go
import "bytesos/phone" // in go.mod: replace bytesos/phone => ../helper/phone

l, err := phone.Listen("usb0")       // the card on the cable. Try again while it has no address yet
conn, err := l.Accept()
rec, err := phone.NewRecord(dir)     // nil works as well
v, err := phone.Meet(conn, rec)      // now show v.Code
err = v.Same(func() bool { … })      // what the finger says. Then v.Actions is the list
f, err := v.Look("space")            // f.State, f.Lines, f.Fix, f.Screen
p, err := v.Plan("temp", nil)        // show p.Lines, p.Screen, p.Back, p.Minutes
d, err := p.Yes(func(percent int, line string) { … }) // from the finger only
v.Report(); v.End()                  // <-v.Gone() when the cable is out
```
For a model: `v.Menu()`, `phone.ForModel(f)`, `v.Choose(answer)`.

What the phone itself has to do:

1. Its network function gets the two addresses above: `host_addr` for the computer, `dev_addr` for the phone. No router and no name server on this card, so that the computer keeps its own way to the internet.
2. Windows 11 has the driver for this card (NCM). For Windows 10 the phone has to say in its USB descriptors that it is `WINNCM`. Linux can do that.
3. The drive with the two programs counts as removable. Only then Windows loads the program whole.
4. The same USB serial number every time, or none. Windows keeps a note about every new one.

## Where this comes from
The ways to ask and to repair are Microsoft's own, as far as Microsoft documents them:

- Repairing Windows, first [DISM](https://learn.microsoft.com/en-us/windows-hardware/manufacture/desktop/repair-a-windows-image), then [SFC](https://support.microsoft.com/en-us/windows/experience/backup-recovery/use-the-system-file-checker-tool-to-repair-missing-or-corrupted-system-files) with its log, also in [German](https://support.microsoft.com/de-de/windows/experience/backup-recovery/use-the-system-file-checker-tool-to-repair-missing-or-corrupted-system-files), [French](https://support.microsoft.com/fr-fr/windows/experience/backup-recovery/use-the-system-file-checker-tool-to-repair-missing-or-corrupted-system-files) and [Spanish](https://support.microsoft.com/es-es/windows/experience/backup-recovery/use-the-system-file-checker-tool-to-repair-missing-or-corrupted-system-files). [Codes of failed updates](https://learn.microsoft.com/en-us/troubleshoot/windows-server/installing-updates-features-roles/fix-windows-update-errors).
- [Searching and installing updates](https://learn.microsoft.com/en-us/windows/win32/wua_sdk/searching--downloading--and-installing-updates), and [what their results mean](https://learn.microsoft.com/en-us/windows/win32/api/wuapi/ne-wuapi-operationresultcode).
- [Restore points](https://learn.microsoft.com/en-us/windows/win32/sr/createrestorepoint-systemrestore), with the rule of one a day and the value that lifts it.
- [Print jobs that are stuck](https://support.microsoft.com/en-us/windows/hardware/printer/fix-print-job-stuck-in-queue-errors-in-windows). [A new address from the router](https://learn.microsoft.com/en-us/windows/win32/cimwin32prov/renewdhcplease-method-in-class-win32-networkadapterconfiguration). [How Windows tests the internet](https://learn.microsoft.com/en-us/windows-server/networking/ncsi/ncsi-overview).
- Disks: [health](https://learn.microsoft.com/en-us/windows-hardware/drivers/storage/msft-physicaldisk) and [wear](https://learn.microsoft.com/en-us/windows-hardware/drivers/storage/msft-storagereliabilitycounter). Devices: [what the codes mean](https://learn.microsoft.com/en-us/windows-hardware/drivers/install/device-manager-error-messages).
- The log: [wevtutil](https://learn.microsoft.com/en-us/windows-server/administration/windows-commands/wevtutil), and [event 41](https://learn.microsoft.com/en-us/troubleshoot/windows-client/performance/event-id-41-restart), a computer that went off without being shut down.
- Defender: [its state](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/defender/msft-mpcomputerstatus), [what it found](https://learn.microsoft.com/en-us/previous-versions/windows/desktop/defender/msft-mpthreatdetection), [its command line](https://learn.microsoft.com/en-us/defender-endpoint/command-line-arguments-microsoft-defender-antivirus).
- Autostart: [how Windows notes that an entry is switched off](https://windowsir.blogspot.com/2022/07/does-autostart-really-mean-autostart.html).
- Protections: [Smart App Control](https://learn.microsoft.com/en-us/windows/apps/develop/smart-app-control/overview), [questions about it](https://support.microsoft.com/en-us/windows/security/threat-malware-protection/smart-app-control-frequently-asked-questions), [switching it on again](https://textslashplain.com/2026/04/28/smart-app-control/), [SmartScreen](https://textslashplain.com/2023/08/23/smartscreen-application-reputation-in-pictures/), [UAC](https://learn.microsoft.com/en-us/windows/security/application-security/application-control/user-account-control/how-it-works), [rules of companies](https://learn.microsoft.com/en-us/defender-endpoint/attack-surface-reduction-rules-reference), [the firewall](https://learn.microsoft.com/en-us/windows/security/operating-system-security/network-security/windows-firewall/rules), [ways to sign](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/code-signing-options).
- [The form of a program](https://learn.microsoft.com/en-us/windows/win32/debug/pe-format), with the marks that let Windows load it whole from a drive that can be pulled out.
- [The description of the network card for Windows 10](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/commit/?id=793409292382) in Linux.

Used from outside: `golang.org/x/sys` 0.45.0 (BSD license). For the tests only: Wine 10.0 from Debian (LGPL). Nothing of Wine is in the helper.
