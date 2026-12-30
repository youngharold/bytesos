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
- **Say what you want:** "I need a timer for my tea", "leave the server on the screen", "I take you to the garden". The model at home hears what this device can do just now, and names one or two of it. They appear as a line to press above the answer, in the words of the device and not in those of the model, and **nothing happens before you press it**. The model cannot do anything else, whatever it says and whatever stands on the board. The list is short so far: write a new [small program](../docs/programs.md), open one, show the page of a check, keep a server's page on the screen, show the screen of another computer or become its display, show what happened, start a computer, charge the battery or rest it at half, rest the screen, and ask whether to switch off. The small model on the device itself and the model of a company only answer.
- **Screens:** the screen of another computer on this one, [to look, to work there, or to stay as its display](../docs/display.md). Add one by touch, or in the settings under `screens`.
- **Lights:** [lamps and plugs](../docs/lights.md) of the house, by touch or in your own words.
- **Lock:** [a number](../docs/lock.md) for a device that lies where children and guests are.
- **The button at the side:** a short press puts the screen to rest or wakes it. Hold it for a second, and the device asks whether to switch off or to start again. While it is the start drive of a computer, it does not let itself be switched off there.
- **Ask a stronger one:** when the models at home are stuck, a button passes the question on to a model of a company, with your own key. Nothing goes there by itself. The device first shows the whole text that would leave your home, every time, and only the last page of it has the button that sends it. One touch takes everything out but the question. See [the settings](#a-stronger-model-with-your-own-key).
- **Start a computer:** the device becomes [the plug](../docs/plug.md). With `door` in the configuration, the key of your home, it can let home work on that computer after a yes. A disk is erased only after a second yes that names it. Then there is **Its screen** too: it shows the screen of that computer here, with keys and a finger, also when [its own is broken](../docs/plug.md#when-its-own-screen-is-broken).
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
