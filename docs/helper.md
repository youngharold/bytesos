# The helper: the phone looks after a Windows computer

**Begun on December 28, 2026. It has never run on a real Windows.** What is behind each sentence here, and what is only pretended, stands in [What is tried and what is not](#what-is-tried-and-what-is-not).

A computer still starts Windows, but something is wrong with it. You plug the phone in. A drive appears, with one program on it. You start it, Windows asks whether it may, and the phone and the computer show the same six digits. From then on the phone shows what is wrong and proposes repairs. **Nothing is changed before a person has said yes on the phone to exactly this change.** When you pull the cable, the program ends and clears up after itself.

The helper can only know that the *phone* has said yes. So its window on the computer shows every proposal with its way back as well, and somebody who sits there can compare.

It is for somebody who sits at the computer and wants help. It cannot get past a locked screen, reads no passwords, does not start hidden, and stays nowhere.

## How to use it
1. Plug the phone in and choose the helper on it.
2. On the computer, open the drive and start `helper-amd64.exe`. On a computer with an ARM processor it is `helper-arm64.exe`. Nothing is installed.
3. Windows asks whether this program may make changes. It says "unknown publisher", because the program is [not signed](#what-windows-thinks-of-it). Without this yes it cannot look at disks and logs.
4. Both screens show six digits, like "482 113". If they are the same, say yes on both.
5. Look at what the phone shows. For a repair it says first what would happen, how long it takes and what the way back is. Then you decide.
   What the computer shows at each of these steps stands in [What the person at the computer sees](#what-the-person-at-the-computer-sees).
6. Say goodbye on the phone or pull the cable. Do not close the window and do not sign out while a repair runs. If it happens, Windows gives the helper about five seconds. In this time it starts the print service again, puts waiting jobs and settings back, tells Defender to stop, and clears up. A check of the Windows files is then broken off, and a folder can stay, [see below](#what-it-cannot-do). Ctrl and C is different: what cannot be left half done is finished first.

The window on the computer shows every look, every proposal and every change while it happens.

## What it can do
These lists are complete. The phone can only name one of these actions. There is one way to do something that is not in the list, and it is off: [a script](#scripts-the-exception-and-off).

### Looks: they change nothing and need no yes

| Name | What it finds out | Where it looks |
| --- | --- | --- |
| `system` | which Windows, which computer, when it was restarted | WMI, version of Windows, whether a restart is waiting |
| `space` | how full the drives are, how much old temporary files take | WMI, sizes and dates of temporary files |
| `disks` | health of the disks inside | WMI: what the disks say about themselves |
| `errors` | serious errors of the last 14 days | the logs System and Application, only numbers, times and names of programs |
| `updates` | last update, updates that failed | the history of Windows Update |
| `changes` | what was installed or updated in the last 30 days | the list of installed programs in the registry, the history of Windows Update |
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
| `temp` | delete old temporary files | the two folders for temporary files | files and empty folders older than 7 days in them are gone | none, and the plan says so |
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
5. **Back.** What the helper can take back itself, it takes back with a plan and a yes of its own, until it ends. The page "What was done", at the end of the list on the phone, offers this for every repair of the visit.

A look can be broken off at any time and ends by itself after two minutes, a plan after fifteen. While a repair runs the computer does not fall asleep by itself. Closing the lid still sends it to sleep. A repair that has begun is finished, even when the cable is pulled, because half a repair is worse than none. Only the search for viruses and a script can be stopped in the middle.

Three details that are easy to miss:

- **Temporary files** have no way back, and the plan says so. The helper takes only files that are older than seven days, both by their date and by when they were put there. That is the age at which Windows' own cleaning takes them. Empty folders of that age go too. It never follows a link out of the folder, and it leaves the folder alone if the folder itself is a link.
- **Restore points.** Windows makes at most one a day and says "done" even when it has made none. So the helper sets the documented value `SystemRestorePointCreationFrequency` for this moment, puts it back at once, and counts whether there really is a new one. On many computers restore points are switched off. Then the plan says that there is no way back. One visit makes five at most, because new ones push old ones out. After that, repairs that need one are not proposed any more.
- **The print queue.** Services that need the print service, like Fax, are stopped before it and started again after it. If one does not start, the result says so. A job is not put back when a newer one has taken its number.

## When the small model does not know further
The model on the phone is small. When it is stuck, a larger one can think about the problem: a stronger machine at home, or a service on the internet if the owner wants that. The phone's part makes the question and reads the answer. **It sends nothing anywhere itself.**

**1. Everything about the problem, in one text.** The helper does all looks once more, and this time it adds exact numbers: the full version of Windows, the BIOS, the processor, the entries of the log with their numbers and how often they came, the versions of the drivers that are not Microsoft's, the codes of failed updates. The phone adds what the person said, what was tried in this visit, what came of it, and the list of what the helper can do. For the pretended sick computer that is 7 KB. It is never more than 32 KB: first exact numbers go, then the middle of long outputs.

Names, serial numbers and places of the owner's files are taken out twice. The helper takes out the names it finds on this computer: accounts, owner, computer, networks, drives, serial numbers. Then the phone takes out everything that has the form of something private: places of files outside of Windows and its programs, addresses, mail addresses, account numbers, keys, and lines that look like "password: …". **This is a net and has holes.** A name that stands nowhere on the computer as a name cannot be recognized, and neither can the names in a plain list of files. So the phone shows the text, all of it, letter by letter as it would go, and it goes only when a finger says so. The record notes that and to whom.

**2. The answer: known steps.** The larger model answers in a fixed form: what it thinks, what the person has to do, and up to 20 steps. Each step is one of the actions above, or a look. A look as a step means "go on only if this is good". Steps that follow each other are proposed together, up to eight.

- The helper checks and plans every step itself, as if a person had asked for it alone. One wrong step, and the whole list is refused.
- The phone and the computer show every step with what it changes and its way back. One yes counts for exactly this list.
- Before a repair the helper looks, and afterwards it looks again at the same thing. It stops when a step did not work, when something looks worse than before, when it was not good and is not better, when Windows does not answer, and when a restart is needed first. `files`, `point` and `report` have no look of their own. The plan says so, and what counts then is what Windows says about the repair itself.
- What is done stays, each step with its own number, and each can be taken back alone, with its own yes. The helper takes nothing back by itself.
- "Stop" on the phone counts between two steps. When the cable is pulled, the step that runs is finished and the next is not begun.
- `undo` and scripts cannot be in such a list.

### Scripts: the exception, and off
For what no known action covers, the larger model may write a script for PowerShell. That is another kind of thing than everything above, because nobody has tried it before and it can change everything on the computer. So it has rules of its own:

- **Off at the start of every visit.** Two people switch it on, or one person at both ends: a yes on the phone, and the word `SCRIPTS` typed at the keyboard of the computer. The helper can only know that the phone has said yes, so for this it asks the computer's side as well.
- **Shown word for word**, on both screens, marked as a script, with who wrote it and what it is meant for. The phone compares what the computer wants to run with what it has sent, and refuses if one letter differs.
- **Its own yes, every time.** It is never part of a list. The script that takes it back, if its writer has made one, is shown and needs its own yes as well.
- **A limit of time**, 30 minutes at most. When it is over, when somebody says stop or goodbye on the phone, when the cable is pulled, and with Ctrl and C at the computer, the script ends, and with it the programs that it has started. What it was doing may then be half done.
- **It counts as done only if it says so.** An error code stops everything that would follow, and so does anything that Windows reports as an error on the way.
- **Its output is kept**, up to 12 KB, in the record on the phone and for the larger model. Names and places are taken out as above, with the same holes: a script that lists files brings their names into the record. The computer's window shows the output as it is, up to 4,000 letters.
- **A restore point first**, where Windows allows them, once in a visit.
- **Only short and plain text**: 8,000 letters, 200 lines, 200 columns a line, plain ASCII without gaps. Other letters can look like something else than they are, and PowerShell takes curly quotation marks for its own.
- **The usual words for some things are refused**: running text that is not shown, another PowerShell, passwords, switching protections on or off, deleting logs or restore points, dividing or erasing drives, changing who may use the computer, something that starts by itself later, something hidden, a restart. Other things are allowed and marked for the reader: deleting, the registry, services, starting another file, loading something from the internet.

**These refusals are a net for mistakes and not a wall.** Whoever wants to can write around such a list, and no mark does not mean that a script is harmless. What protects is that a person reads the script. Somebody who cannot read one should not allow one.

**Where a script can come from.** The phone's part takes scripts only out of an answer of the larger model that the owner has asked. Text from a file, a web page, a pack of knowledge or from the computer is never run as a script. But the larger model reads what the computer says, and a bad program on it could try to talk to the model through the name of a program or the output of a script. All that comes from the computer is marked as facts and not orders in the text for the model. That helps and is no proof. It is one more reason for the yes to each script.

The script goes to the PowerShell of Windows, as a file in a folder that only administrators can open, with the setting `RemoteSigned`. A stricter rule of a company wins, and then the script does not run. Defender reads it as always. PowerShell loads its own parts only from the two places that administrators can change, because it would otherwise also look into the documents of the person, where every ordinary program can put something. It has all rights of an administrator. Running it with fewer rights is possible and not made yet.

What a script leaves behind when it is broken off the helper cannot know. What it asks Windows to do, through WMI, the installer, a service or a planned task, goes on after it.

## What stays private
- Serial numbers and account numbers are left out of every finding. The helper looks up the names of the accounts, of the computer, its networks and drives, only to take them out of everything that it says. A person's name that Windows does not know as one, in the name of a program for example, stays.
- Addresses, places of files and commands are sometimes needed to help. They are sent separately, for the phone's screen only. They go neither into the record nor to a model.
- The same goes for names that people give: files in the Startup folders, phones, headphones and other Bluetooth devices, printers. Everywhere else they are called "File 1a2b3c4d in the Startup folder" or "A Bluetooth device". Of a script that starts with Windows only the name of its entry is told.
- Names of programs, updates, parts of the computer and viruses are in the findings, because without them nobody could decide.
- A test runs all looks and all repairs on a computer full of marked private names: once when they work, once when the repair itself fails, and once when nothing answers. It looks for them in the findings, plans, results, errors, the report, the record, and in what a model gets.
- Besides talking to the phone, the look `network` sends two things: one ping to each router that a network card names, and one visit to the page `msftconnecttest.com` with which Windows itself tests the internet. It sends no word about itself. Windows Update, DISM and Defender talk to Microsoft when a repair needs them.
- The report goes onto the desktop of the computer only as a repair of its own, with a yes.

## The record on the phone
The phone writes down each look, each plan, each yes, each no and each result, one line of JSON each, at once and safely on its storage. After the visit the file is packed with gzip. The program can only add to it. One visit can take 1 MB at most, all together 16 MB or 1,000 visits; then the oldest go. When the record is full or cannot be written, the phone begins no new repair. What was done can then still be taken back, up to 1.5 MB.

Why gzip: the phone's part uses nothing but Go's own library, and that writes neither xz nor zstd. For files as small as these it makes no difference. The record of a visit with twelve looks and six repairs has 7,283 bytes. Packed it has 2,251 bytes with gzip, 2,230 with zstd and 2,292 with xz.

## Phone and helper talk
**Only over the cable.** The phone is a network card for the computer, and both ends of this cable have fixed addresses, the same on every phone. They say nothing about whose phone it is.

| | Card | Address |
| --- | --- | --- |
| Computer | `02:62:79:74:65:01` | whatever Windows gives it |
| Phone | `02:62:79:74:65:02` | `fe80::62:79ff:fe74:6502`, and no other |

The helper looks for the card with the first address and uses no other. The network of the house is never used.

**The phone has no address of the old kind (IPv4) on this card.** Its other pages, such as the one for the house, have only that kind, so a strange computer cannot reach them over the cable. The price: a computer whose owner has switched IPv6 off for all cards cannot call the phone. Windows has it on unless somebody changes that. The helper knows `169.254.98.121` as well, and the phone does not use it.

**Port 4243 on the phone** is open on this card only. An address alone would not be enough: Linux answers on every card for the addresses of all its cards, so a neighbour in the Wi-Fi could have reached it. So the port is tied to the card itself (`SO_BINDTODEVICE`), and it takes only callers whose address cannot come through a router. A card that does not have the phone's address above is refused. When the cable is out, or the plug is switched off, the port is closed within three seconds, and every talk over it ends. `helper/port-test.sh` tries all of this with two networks, from the Wi-Fi and from the cable. With the tie to the card taken out, as a trial, the neighbour did get through, and the test noticed.

**The helper calls, the phone listens.** The other way round Windows would ask about its firewall, and the hole in it would stay after the visit.

**Six digits**, the same as at [the door](plug.md). This is the numeric comparison that Bluetooth uses. Both make a fresh key (X25519). The phone first sends a promise about its random number (SHA-256), then the computer sends its number, then the phone shows its own. The digits follow from both keys and both numbers. Somebody in between has one try with a chance of 1 in a million, and the people see it when it fails. Who calls again and again gets eight codes. Then the phone listens no more until a person taps. Both have to say yes. Until then nothing else is understood.

**After that** every message is encrypted and numbered (AES-256-GCM, one key for each direction, from HKDF). A message that was changed, repeated or left out ends the talk.

**Every message has a limit.** 64 KB at most, one JSON value of a known form, unknown fields are an error. 40 lines, 60 things to choose from, 240 bytes a line. Both sides clean what they get: control characters go, long lines are cut. Fifteen seconds without a word, and the other side counts as gone.

What the phone can say:

| `do` | with | meaning |
| --- | --- | --- |
| `list` | | what can you do |
| `look` | `name` | one look |
| `plan` | `name`, `with` | what would this repair do |
| `steps` | `steps`: up to 8 times `look` or `fix` with `name` and `with` | what would these do, one after the other |
| `everything` | | all looks, with exact numbers |
| `scripts` | | ask the person at the computer whether scripts may be used in this visit |
| `script` | `script`: what for, by whom, the text, the way back, minutes, a look | what would this do. Refused while scripts are off |
| `yes` | `plan` | do it, the number of the plan |
| `stop` | | break off a look, a search for viruses or a script, or a list between two steps |
| `still there` | | every three seconds |
| `end` | | goodbye |

Except in a script there is no word for a command, a path or a program. A value in `with` has to be one of the words that the action lists, or the number of something that a look of this visit has found. The helper checks both again.

What the helper says: `still there`, `step` with percent and a line while a repair runs, `part` for each look of `everything` and each finished step of a list, and `answer` with `actions`, `found`, `plan`, `done`, or with `why` when it did not work.

## A model may propose, not agree
A small model on the phone or at home can choose what to look at next. It gets a menu, made of the phone's own list of actions and not of words that a computer sends. Then it writes one line: `look disks`, `fix temp`, or `say` and up to three sentences. Anything else is an error and nothing happens. **It has no word for yes**, so a yes can only come from a finger, and none for a script. What the computer says is given to the model as facts and not as orders, because names on a computer are chosen by whoever wrote a program, and that can be a virus.

## What the person at the computer sees
So that nobody is surprised. The third column says how sure this is: *read* means in Microsoft's documentation or in a published test, *tried* means seen by us in Wine.

| When | What is on the screen | |
| --- | --- | --- |
| The phone is plugged in | Windows makes its sound for a new device. A new drive is in the Explorer, perhaps with a small message about it. A new network card is there as well; on Windows 10 perhaps after a short "setting up a device". Windows may show "Unidentified network" or "No internet" for this card. The way to the internet does not change. Nothing starts by itself | read |
| `helper-amd64.exe` is started | The screen goes dark, and only a yellow window is bright: "Do you want to allow this app from an unknown publisher to make changes to your device?" with the name of the file and "Publisher: Unknown". An administrator chooses Yes or No. Somebody without these rights has to type the name and password of an administrator, into Windows and not into the helper | read |
| or, with Smart App Control on | "Smart App Control blocked an app that may be unsafe". There is no button to start it anyway. That is the end of it, and it is noted in Windows Security under Protection history | read |
| The helper runs | A black window with text. It says who it is, that it changes something only after a yes on the phone, how to stop it, and not to close it while a repair runs. Pulling the cable or Ctrl and C ends a look, a search for viruses, a script, or a list between two steps; every other repair is finished first | tried |
| It has found the phone | Six digits, and the question whether the phone shows the same. `Y` and Enter for yes. Nothing goes on without it. It waits five minutes | tried |
| The phone asks for a look | One line: "Looking: how full the drives are, …" | tried |
| The phone asks for a repair | "Proposal 1 from the phone, nothing is done yet:", what it would do, and the way back. For a list all steps, for a script every line of it | tried |
| Yes on the phone | "A yes on the phone to proposal 1:" and the name of the repair, then what came of it | tried |
| The phone wants to use scripts | A warning in plain words. Only the word `SCRIPTS` allows them | tried |
| A repair takes long | The window stands still between two lines. The percents are on the phone | tried |
| A restart is needed | The phone says so. The helper never restarts the computer | tried on the pretended computer |
| The end | "Finished. Nothing of me stays here." If something went wrong, it says what. Five seconds later the window closes. The drive goes when the cable goes | tried |

No question about the firewall may appear: the helper only calls and never listens. If one appears, that is a mistake in the helper: say no and tell us.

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

### A signature: what there is, what it costs, whose name everybody sees
A signature is the honest way out. All of these need an account, terms or money, so **it is a decision for the owner of this project**. Nothing is ordered or signed up for. Prices looked up in December 2026.

| Way | Cost | The name that everybody sees in the question of Windows | Conditions |
| --- | --- | --- | --- |
| None | nothing | "Unknown publisher" | works wherever Smart App Control is off and no company forbids it |
| [SignPath Foundation](https://signpath.org/terms) | nothing | **"SignPath Foundation"**, not the owner | code public under an open license, built by an automatic service, a person who approves each release, a line about them on the project's page, no program made for hacking. The project applies and may be refused |
| [Microsoft Artifact Signing](https://learn.microsoft.com/en-us/azure/artifact-signing/faq) | 9.99 dollars a month for 5,000 signatures | **the checked legal name** of the company, or of the person | an Azure account. Companies in the USA, Canada, the EU, the United Kingdom and some other countries; single persons only in the USA and Canada |
| [Certum for open source](https://certum.store/open-source-code-signing-code.html) | from 49 euros a year, with the key in their cloud | **"Open Source Developer" and the person's real name** | a check of identity |
| A normal certificate | about 150 to 300 dollars a year | **the checked legal name** of the company or person | a check of identity. Since February 27, 2026 no certificate lasts longer than 459 days |

- **A person's real name in the certificate cannot be hidden or chosen**, and it stands in every copy of the program for ever. Who does not want that has two ways: SignPath, or a company with a name of its own.
- With a valid signature from one of these, Smart App Control lets a program run even when Microsoft does not know it yet. The question of Windows then shows the name and is no longer yellow.
- SmartScreen can still warn about a signed program that is new, but only where the file carries the mark of a download.

**What works without a signature:** everything in this text, on a Windows 10 or on a Windows 11 where Smart App Control is off. It is off on computers that were upgraded, and on many others: Windows switches it off by itself when it is in the way of what somebody uses. **What does not work without one:** computers where it is on, and those of companies that allow only signed programs. The phone can then still help in other ways: with what the person reads to it from the screen.

## How it is made so that little can go wrong
- **No command lines from outside.** It starts five programs of Windows and Defender's, each by its full place, with words that are written in this program: `dism`, `sfc`, `wevtutil`, `ipconfig`, `powercfg`, `MpCmdRun`. Never `cmd`, and PowerShell only for [a script](#scripts-the-exception-and-off) that a person has allowed.
- **Every language.** It asks Windows for numbers and names that are the same everywhere (WMI, XML of the log, the interface of Windows Update). DISM can speak English. For SFC it reads the log, which is always English, and knows Microsoft's sentences in English, German, French and Spanish as a second way.
- **Not good without having seen it.** If a part of the log of Windows cannot be read, or there is more of it than the helper reads (300 entries of each log), it says so and does not say "good". Only an update of Windows itself counts as its last one, not drivers, Office, programs of the Store or the daily lists of viruses. It is known by [the form of its title](https://support.microsoft.com/en-US/servicing/os/windows/2025/10/simplified-windows-update-titles), which Microsoft may change again.
- **Nothing from ordinary programs.** (For a script this holds only as far as said above.) The helper has more rights than the programs of the person at the screen, and one of those may be bad. So it throws away the environment it was started with and takes that of the computer. It finds the folders of the person from a place that only administrators can change. What programs of Windows write for it goes into a folder that only administrators can open. It opens no place on the network, because it would sign in there. For that it looks at each part of the way to a folder of the person, and leaves the folder alone if one part leads somewhere else.
- **Nothing half.** All programs that it has started end with it. Only one helper can run at a time. The part of the drive it runs from is loaded whole, so pulling the cable does not break it.
- **Autostart** is switched off the way the Task Manager does it. The entry stays, and Windows notes that it is off. So everybody can switch it on again without the helper. Entries of a virus scanner cannot be switched off. What counts is where their program lies, not their name. If Windows does not say which scanner is there, the helper switches nothing off. An empty list is no answer either, because Defender is on it too.
- **Whoever sits at the screen** may not be the administrator whose password was typed. The helper finds the person at the screen and takes their temporary files, their autostart and their desktop.

## Build and test
```
helper/build.sh
```
builds everything into `out/helper`: the two programs for Windows (7.5 and 6.9 MB), the phone's program (3.5 MB) and the pretended helper. It needs Go 1.25.6. The helper uses `golang.org/x/sys` besides Go's own library, the phone's part uses nothing.

Try it without a phone and without Windows, in two windows:
```
cd helper/phone && go run ./try
cd helper && go run .
```
The second one pretends to be a sick computer. `-pretend testdata/healthy.json` is a healthy one.

**All pages of a real phone, without Windows.** Plug the phone into a Mac or a Linux computer, tap "Be the helper", then:
```
out/helper/pretend -cable
```
It finds the phone's card by its address and calls over it, like the helper on Windows, and answers as the pretended computer. On Linux the card has to be switched on first, which most systems do by themselves. This is tried in a virtual computer, not yet with a phone.

| Test | What it shows |
| --- | --- |
| `go test ./...` in `helper` and in `helper/phone` | whole visits with a pretended phone and a pretended computer: each look, each repair, no yes, a yes that is too old, a pulled cable, a window that is closed at the worst moment, somebody in between, a computer that does not answer, private things |
| `helper/fuzz.sh` | eleven targets get broken and random input: messages, the log of Windows, words of programs in any language, answers of WMI, lines of a small model, answers of a larger one, scripts, texts full of private things |
| `helper/wine-test.sh` | the tests of the helper as a program for Windows, in Wine. 14 of them ask the real Windows interface |
| `helper/cable-test.sh` | the finished program for Windows, in Wine, calls the finished phone program over a network card with the real addresses. Looks, everything for a larger model, a list, a script |
| `go test -run Help ./...` in `start` | the pages, from the first tap to the report, upright and landscape. `PICTURES=folder` keeps a picture of each. With `PRETEND=…/out/helper/pretend` they talk to the real helper on a pretended computer |
| `helper/phone/gadget/usb-test.sh` | the script on a real USB stack: a virtual computer with both ends of a pretended cable. The drive, the card, what Windows asks, a visit over it, a killed script, the way home |
| `helper/port-test.sh` | who can reach port 4243: a phone with two network cards, a neighbour in the Wi-Fi, a cable that is pulled, a plug that is switched off |

State on December 28, 2026: all 96 tests of the helper and the phone's side pass, also with Go's race detector, and the 14 of the pages. In Wine 75 pass with the ARM program; two cannot run there, the one that needs PowerShell and the one that reads these notes. The visit over the cable works with both programs, and the port stays shut for the Wi-Fi.

An independent reviewer read the first version completely and found 25 things. The worst were an environment that a bad program could have changed, folders that others could open, and a window that is closed in the middle of a repair. A second look at the corrections found 11 more, the worst that signing out did not reach the helper, and that a search for viruses went on after the window was closed. A third reading, of everything around the larger model, the lists, the scripts and the port, found 20 points. The worst were that PowerShell would have loaded parts of itself from a folder that every program can change, that pulling the cable did not stop a script, and that a computer whose WMI hangs could have held a finished repair for ever. All of them were worked in, and most have a test of their own. A fourth reading, by another reader and with the pages and the script for the cable, found nothing serious and 15 smaller things. The worst were that a repair could be taken back only from the page with its result, and that one broken entry in the log of Windows hid all older ones. These are worked in too, each with a test. A fifth look, at these corrections only, found five small things, worked in as well. While the pages were tested, one more fault came up: when the result of a repair and the goodbye arrived at the same moment, the phone sometimes said that it does not know how the repair ended.

## What is tried and what is not
**This program has never run on a real Windows.** Nobody has seen it there, not even once.

| | How it was tried |
| --- | --- |
| Six digits, encryption, messages, plans, the yes, the record, lists, the rules for scripts | the real code, on real computers with macOS and Linux |
| The pages on the phone | the real code draws them and takes the taps, on a Mac. **Not yet on a phone** |
| The drive, the network card, the answer for Windows 10, the way home | the real script on Linux 6.12 in a virtual computer. **Not yet on the phone's own USB, and no Windows has seen it** |
| Finding the cable's card, calling the phone, WMI, registry, services, folders, rights, signing out, ending a script with all its children | the real program in Wine. Wine imitates Windows and is not Windows |
| **What Windows says about disks, updates, Defender, devices, errors, the battery** | **only pretended.** The answers in `testdata` are made up from Microsoft's documentation and from examples that people have published |
| **DISM, SFC, a search with Defender, installing an update, restore points** | **only pretended.** Wine has none of them. That the helper calls them rightly is only checked against the documentation |
| **PowerShell** | **only pretended.** Wine has an empty one that says yes to everything. That the script gets there, with its limits, is tried |
| The question of Windows about rights, SmartScreen, Smart App Control, what is on the screen when the phone is plugged in | not tried, only read |
| Windows 10's driver for the cable | not tried. The phone's descriptors for it are [planned](plug.md) |
| Port 4243 | the real program for the phone, on Linux in a container with two network cards. Not on the phone yet |
| A larger model that answers | not tried. The answers in the tests are written by hand |

So the first visit to a real computer will find mistakes. Until then this is a program that is ready to be tried, and not one to give to somebody.

## What it cannot do
- That the helper does not follow a link out of the temporary files is tested on another system. Wine cannot make such links.
- That Windows waits those five seconds when somebody closes the window or signs out comes from Microsoft's documentation. For signing out the helper has a window that nobody sees, because Windows tells a program like this nothing otherwise. In Wine it was tried that this window hears the word, and that the helper clears up after Ctrl and C.
- Windows 10 and 11, 64 bit. Windows 7, 8 and all 32-bit versions cannot run it.
- Autostart shows the Run keys and the Startup folders. Services, planned tasks and apps from the Store are not shown.
- The wear of a disk is often not told by Windows, above all for disks behind a RAID or on USB.
- It installs no drivers of makers. For a device without a driver it can only point to Windows Update.
- An update that wants its terms accepted, or asks something, is left to the owner.
- The sentences are in English only.
- **Windows itself remembers** that a program was started and that a device was plugged in, as with every program and every USB stick. The helper does not touch these traces, and it should not.
- If the computer loses its power, or somebody ends the helper in the Task Manager, it can clear up nothing. Folders called `bytesos-kept-…` can then stay in `Windows\Temp` and next to the print queue. The next helper deletes them, and with them print jobs that were waiting. The print service stays stopped until the next start of Windows. If it happened while a restore point was made, `SystemRestorePointCreationFrequency` stays 0. Windows then allows more than one restore point a day, and nothing else is different.
- If the window is closed while DISM works, Windows may not let go of the folder in `Windows\Temp` in time. Then it stays until the next helper.
- If a virus scanner has not told Windows clearly where it lies, the helper switches off no program at all that starts with Windows.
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
v.Did()                              // the repairs so far, Undo says which can be taken back
v.Report(); v.End()                  // <-v.Gone() when the cable is out

// with a larger model
b, err := v.Everything(problem, percent)  // show b.Text, all of it
text := b.Agreed("the machine at home")   // from the finger on "send" only
a, err := v.ReadProposal(answer, "name of the model") // show a.Cause and a.Tell
for w := v.Begin(a); ; {
	p, err := w.Next() // nil when all is done, an error when it stopped
	// show p as above, and every one of p.Steps, or p.Script word for word. Then p.Yes or p.No
}
err = v.AllowScripts(func() bool { … })   // the finger. Then the computer is asked too
```
For the small model: `v.Menu()`, `phone.ForModel(f)`, `v.Choose(answer)`.

All of this has its pages in `start/helper.go`, see [the pages on the phone](#the-pages-on-the-phone). The larger model and scripts have none yet, except that a plan with steps or a script would be shown whole.

A plan of the larger model also has `p.Why`. One plan takes one yes or no; a second tap is an error and changes nothing. `w.Next()` gives the same plan again until it is answered.

`Listen` ends by itself when the cable is out or the plug is switched off; `Accept` then says `net.ErrClosed`. Call `Listen` again until it works. `ReadProposal` is the only door for scripts: give it only what the model has answered that the owner has asked.

What the phone does on the cable is in one script, `helper/phone/gadget/helper`: `helper on`, `helper off`, `helper home`.

1. The network card has the two addresses above. No router and no name server on it, so that the computer keeps its own way to the internet.
2. Windows 11 has the driver for this card (NCM). For Windows 10 the phone says in its USB descriptors that it is `WINNCM`. Windows remembers this answer for each maker, product and version, so the helper has another version than the plug.
3. The drive with the two programs is for reading only and counts as removable. Only then Windows loads the program whole. `helper/phone/gadget/make-drive.sh` makes it.
4. The same USB serial number on every phone and every time. Windows keeps a note about every new one.
5. The phone's own USB shell goes away first, and it stays away until a person says that the phone is off that computer. That also holds after a restart, or when the script is killed.
6. It ends by itself after a quarter of an hour without a computer, or after twelve hours.

## The pages on the phone
"Help a computer that runs" is a row on the start screen when the drive is there. "Be the helper" begins it. Then the pages follow: what to do at the computer; the six digits with yes and no; the thirteen looks with their states, all started by one tap; one look with what it says and the repairs that fit; what a repair would do, with "Yes, do it" and "No, leave it"; the work; the result with its way back; the report; goodbye.

- **Yes is at a place where no other page of the helper has anything**, except the yes for the digits, and it does not count in its first second. A finger that touches one page and leaves the next one does nothing.
- **Yes comes only after the last page** of what a repair would do. Nothing in it is shortened: long lines go on below, and a script has numbers at its lines.
- **Nobody gets many digits.** Each call counts, also one that breaks off at once. After eight the phone listens no more until a person taps "Again". While a computer is connected, nothing listens.
- A repair that must not be left half done has no button to stop it. When the cable goes out in the middle, the page and the report say that the end is not known.
- Letters that the screen does not have are shown as others. Names that a computer sends are only text.
- The record is in `/data/helper` on the phone. When it cannot be written, there is no visit.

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
- Protections: [Smart App Control](https://learn.microsoft.com/en-us/windows/apps/develop/smart-app-control/overview), [questions about it](https://support.microsoft.com/en-us/windows/security/threat-malware-protection/smart-app-control-frequently-asked-questions), [switching it on again](https://textslashplain.com/2026/04/28/smart-app-control/), [SmartScreen](https://textslashplain.com/2023/08/23/smartscreen-application-reputation-in-pictures/), [UAC](https://learn.microsoft.com/en-us/windows/security/application-security/application-control/user-account-control/how-it-works), [rules of companies](https://learn.microsoft.com/en-us/defender-endpoint/attack-surface-reduction-rules-reference), [the firewall](https://learn.microsoft.com/en-us/windows/security/operating-system-security/network-security/windows-firewall/rules), [ways to sign](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/code-signing-options), [what a blocked program looks like](https://www.itechtics.com/smart-app-control/).
- Scripts: [rules of PowerShell for files](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_execution_policies), [how it is started](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_powershell_exe), [its quotation marks](https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.core/about/about_quoting_rules), [why letters that nobody sees are dangerous](https://trojansource.codes/), [a box that ends with everything in it](https://learn.microsoft.com/en-us/windows/win32/procthread/job-objects).
- The phone's port: [`SO_BINDTODEVICE`](https://man7.org/linux/man-pages/man7/socket.7.html), and [why Linux answers for all its addresses](https://en.wikipedia.org/wiki/Host_model).
- [The form of a program](https://learn.microsoft.com/en-us/windows/win32/debug/pe-format), with the marks that let Windows load it whole from a drive that can be pulled out.
- [The description of the network card for Windows 10](https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git/commit/?id=793409292382) in Linux.

Used from outside: `golang.org/x/sys` 0.45.0 (BSD license). For the tests only: Wine 10.0 from Debian (LGPL). Nothing of Wine is in the helper.
