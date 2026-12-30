# The start screen

One program without other libraries. It draws straight to the screen, reads the finger from the kernel, and needs no desktop, no browser and no graphics chip.

<img src="../docs/start.png" alt="Sample of the start screen: a large clock, All 37 work, and on the right At home, Websites, This device and Ask" width="640">

- **It draws only what has changed.** Lines of the screen that stay the same are not sent again. When nobody is there it wakes up once a minute, for the clock.
- **Black costs no power** on an OLED screen, so the background is black. Everything moves by a few points now and then, so that nothing burns in. After two minutes without a finger only a dark clock is left.
- **A tap is a click.** A long way to the right goes back, and so does the upper left corner.
- **It knows nothing about one certain device.** Size and direction of the screen, the touch sensor, battery and heat are found out at the start.

## What it shows
- The board of the [watcher](https://github.com/youngharold/second-shift/tree/main/watcher): groups, each check, what happened.
- The device itself: battery, power, heat, memory.
- **Ask:** a question goes to a language model on another computer at home, together with the board. Choose one, or touch the line above them and write your own: there are keys on the screen, and two thumbs can write. Or touch the microphone there and say it: one sentence, turned into text [on the device itself](../docs/voice.md). It is purple for as long as it is on, and what it heard waits for you to read it. In the configuration this is `listen`, a program that prints one line for one sentence. The answer comes back in words. A small model needs a while, so the page shows how much of the question it has read, and then each word as it comes. The agent can only look. Text on the board is given to it as data, not as orders. When that computer cannot be reached, a [small model on the device itself](../docs/small-models.md#a-real-model-on-the-phone) answers, and the page says so. It is started for the question and ends five minutes after the last one. In the configuration this is `own`: the program that starts it, its address and its name.
- **Programs:** say what you need, and the AI at home writes [a small program for it](../docs/programs.md). It opens when it is ready, remembers what it should, and runs in a locked room. For this the settings need `programs`, a folder on storage that lasts.
- **Say what you want:** "I need a timer for my tea", "leave the server on the screen", "I take you to the garden". The model at home hears what this device can do just now, and names what you mean. One or two things appear as a line to press above the answer, in the words of the device and not in those of the model, and **nothing happens before you press it**. The model cannot do anything else, whatever it says and whatever stands on the board. The list is short so far: write a new [small program](../docs/programs.md), open one, show the page of a check, keep a server's page on the screen, show the screen of another computer or become its display, show what happened, start a computer, charge the battery or rest it at half, switch a lamp or one of your computers, rest the screen, and ask whether to switch off. The small model on the device itself and the model of a company only answer.
- **Several things at once:** "lights off, the coffee machine off, and switch off the computer in the living room" becomes a list, and one press does all of it, one after the other. You see the whole list before you press, up to eight things, and afterwards how each of them went. One that fails does not stop the others. You can leave the page meanwhile. Only what is finished by itself can be in such a list: lamps and plugs, a lamp at a set time, the battery, one of your computers off or awake, and the screen at rest, which comes last. A plug is in it only when you have said its whole name, so "everything off" leaves the freezer on. What opens a page or asks something stays a line of its own. Afterwards **Keep it as a button** gives the list a name, for example "Good night". The start page has a line for your buttons, up to eight, and Ask finds them by their name. A button holds only the names of the things, in `/data/settings/buttons.json`, and each is looked up again when you press: what is gone is named and left out. **So far this was tested with pretended lamps and computers only.** [`atonce.go`](atonce.go) does it.
- **Screens:** the screen of another computer on this one, [to look, to work there, or to stay as its display](../docs/display.md). Add one by touch, or in the settings under `screens`.
- **Lights:** [lamps and plugs](../docs/lights.md) of the house, by touch or in your own words.
- **TVs:** [Roku, LG, Samsung and Google TV](../docs/tv.md), with the keys of a remote control, or in your own words. Tested with pretended ones only.
- **Lock:** [a number](../docs/lock.md) for a device that lies where children and guests are.
- **The button at the side:** a short press puts the screen to rest or wakes it. Hold it for a second, and the device asks whether to switch off or to start again. While it is the start drive of a computer, it does not let itself be switched off there.
- **Ask a stronger one:** when the models at home are stuck, a button passes the question on to a model of a company, with your own key. Nothing goes there by itself. The device first shows the whole text that would leave your home, every time, and only the last page of it has the button that sends it. One touch takes everything out but the question. See [the settings](#a-stronger-model-with-your-own-key).
- **Start a computer:** the device becomes [the plug](../docs/plug.md), and shows [how far that computer has come](../docs/plug.md#how-far-it-has-come). When it stands still, the device prepares [another way to start](../docs/plug.md#when-it-stands-still), and says when to switch it off and on. With `door` in the configuration, the key of your home, it can let home work on that computer after a yes. A disk is erased only after a second yes that names it. Then there is **Its screen** too: it shows the screen of that computer here, with keys and a finger, also when [its own is broken](../docs/plug.md#when-its-own-screen-is-broken).
- **Your computers:** the ones that [got BytesOS from this device](../docs/plug.md#copy-yourself). It shows which of them are on in this network and what is in them, asks the small AI on one of them, switches one off after a question, and calls one that is off. It is there as soon as there is one.
- **Help a computer that runs:** the device brings [the helper](../docs/helper.md) to a computer that still starts Windows. Its pages go from "Be the helper" over six digits, the looks and a yes for each repair to the report.

## A stronger model with your own key
Add this to `start.json`, and put the key alone into the file that it names:

```json
"outside": { "company": "openrouter", "key": "/data/settings/outside.key" }
```

| `company` | Where it asks | `model`, when you name none |
| --- | --- | --- |
| `openrouter` | OpenRouter, which has models of nearly all companies | `openrouter/auto`: it picks one itself |
| `anthropic` | Claude, over Anthropic's own interface | `claude-opus-5-6` |
| `openai`, `xai` | OpenAI, Grok | you have to name one |
| leave it out | any other place with the interface that nearly all have: give `url`, up to and with `/v1` | you have to name one |

`name` is what the button calls it. The line is always encrypted, only an address in your own network may do without. If somebody else answers in the place of the company, or sends the question on to another address, nothing is sent. The key is in none of the messages and logs. You pay the company for each question, by its own prices. The code is in [`outside/`](../outside/outside.go).

## On an ordinary computer
<img src="../docs/start-computer.png" alt="The start screen on a virtual computer: BytesOS, Ready, and on the right the computer with its processor and memory, its network, and Switch off" width="640">

The [drive that starts an old computer](../docs/plug.md) shows the same start screen there, with `-computer`. What is different:

- **Every screen will do.** It takes the picture as the computer has set it up at the start, so it needs no driver for the graphics chip. The page is drawn large and made smaller, from 640x480 up, with 16, 24 or 32 bits for each point.
- **A finger, if the screen can feel it.** The first program reads the touch screen and tells this one only where the finger went down and where it left. One that slides off presses nothing. Two at once write on the keys, and press nothing else. Under the questions of the first program there are keys on the screen, see [the plug](../docs/plug.md#at-its-own-screen-without-a-second-computer). `tools/setup-test.sh new touch` puts BytesOS on the disk of a virtual computer with nothing but a finger.
- **Mouse and keyboard.** Arrows or Tab choose, Enter opens, Esc goes back. `O` switches off, `R` restarts, `L` looks at the hardware again, `T` turns the picture of a tablet, `B` sets when a computer starts by itself, `A` asks, and there a question can be typed. A touch or a click on that line opens keys on the screen, for a computer without a keyboard. A letter in the middle of a word is no order.
- **Wake its AI.** If its stick has brought a small model, `A` fetches it into the memory, and the row shows how far it is. After that `A` opens the page for questions.
- **Set it up here.** `I` installs BytesOS on a disk, `W` joins a Wi-Fi, `H` lets a home in, each only when it makes sense. The start screen passes the key on and is ended: [the first program asks everything itself](../docs/plug.md#at-its-own-screen-without-a-second-computer).
- **Ask** goes to the small model that [home has started on that computer](../docs/work.md), the job with the name `ai`. It is told what this screen shows, never the code. Without that job there is no Ask.
- **The code** of a computer that meets its home comes to the screen by itself, large, and goes when a person has said yes.
- **No clock when the time may be wrong.** Windows keeps the time of its own place in the computer's clock, other systems that of Greenwich. So there is a clock only next to a Windows, until BytesOS can ask where it is.
- **It has no rights.** The program that draws is locked in like the [programs of home](../docs/work.md#the-room-of-a-program): its own small room, a user of its own, 160 MB, the screen and the mouse. It is told what to show and says which key means what. It never sees a disk or the network.
- **It may fail.** When it ends or does not answer for 20 seconds, it is taken away and the plain page of text is there again, with the same keys. After three failures in a short time it stays away. A computer with less than 700 MB of memory, with a screen for text only or with a very large one has that page from the start.

`tools/screen-test.sh old|new|secure` starts a virtual computer, uses its keyboard and mouse, and keeps pictures of its screen. With a model as the second word, it also asks it something.

## New versions without a cable
Home can give a phone a newer start screen over the Wi-Fi. This is off until `start.json` on the phone has both lines:

```json
"door": "the name that out/reach name prints", "updates": true
```

**Whoever has the key of your home can then run any program on the phone, with all rights**, and so read what is on it: the key of the Wi-Fi, notes, programs. Leave it off if you do not need it.

```
tools/build-start.sh                             # a newer out/start. The time of the build is in it
out/reach -at ADDRESS -phone KEY phone state     # what runs there. KEY is in the phone's /data/settings/door.name
out/reach -at ADDRESS phone give out/start       # from here on it knows the phone's key
out/reach -at ADDRESS phone use                  # as soon as nobody needs the screen
```

- **Only home gets in.** The phone listens on port 4245, on its Wi-Fi card and not on the cable. Both sides show their keys, as at [the plug](../docs/plug.md). One visitor at a time.
- **It takes only what is on a short list:** `start`, `plug.img` for [the plug](../docs/plug.md), and `llama-pc-v2` and `llama-pc-v3`, the AI programs for the computers that it starts. Each has its sum, and takes the place of the old one only when all of it is there. While the phone is the drive of a computer, it does not take another drive.
- **It waits for you.** The new one begins when the screen rests, or when nobody has touched it for two minutes, and never while the phone is on the cable of a computer, writes a program or copies something. After a restart it begins in any case.
- **It has to prove itself, each time it begins.** Its main loop has to go round for five minutes without standing still. The very first time home also has to look at it (`phone state`, `tools/over-air.sh` of Second Shift does that): one that home cannot reach could never be replaced. After two beginnings without that, the built-in one runs.
- **What happens to one that fails:** if it has never proved itself, the phone does not take it again. It remembers the last twenty. If it has at some time, or if it ran well and home did not look at it for 15 minutes, it is only put aside. The built-in one runs until home gives it again. Two power cuts within five minutes are enough for that, or four ends in a row within six hours each.
- **Nobody has to come.** One that hangs at its beginning is ended after 15 minutes, and one that hangs later ends itself after ten. So a dead screen can last up to three quarters of an hour. Restarting the phone two or three times is faster. That part is [job-start](https://github.com/youngharold/second-shift/blob/main/initramfs/job-start) in Second Shift.
- **It takes no new one while it does not know the date,** as after a start without a network.
- **You see it.** "This device" says where the programs come from and how old they are, and what home has given is under what happened.

It has a test (`tools/over-air-test.sh`), but so far it has run only with pretended phones.

## Try it
```
tools/build-start.sh                  # out/start for a 64-bit ARM device
start -config example.json
```
It needs a screen at `/dev/fb0` with 32 bits per point. `turn` says where the device's own top points: `left`, `right`, `up` or `down`. With `feel`, the picture turns by itself: it names a program that prints one of these words whenever the device is held another way. Leave `agent` out if there is no model. Any program that offers the usual `/v1/chat/completions` will do.

Pictures of all pages, without a device:
```
cd start && PICTURES=/tmp go test ./...
```
