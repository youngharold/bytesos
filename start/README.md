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
- **Ask:** a question goes to a language model on another computer at home, together with the board. The answer comes back in words. The agent can only look. Text on the board is given to it as data, not as orders. When that computer cannot be reached, a [small model on the device itself](../docs/small-models.md#a-real-model-on-the-phone) answers, and the page says so. It is started for the question and ends five minutes after the last one. In the configuration this is `own`: the program that starts it, its address and its name.
- **Start a computer:** the device becomes [the plug](../docs/plug.md). With `door` in the configuration, the key of your home, it can let home work on that computer after a yes. A disk is erased only after a second yes that names it.
- **Help a computer that runs:** the device brings [the helper](../docs/helper.md) to a computer that still starts Windows. Its pages go from "Be the helper" over six digits, the looks and a yes for each repair to the report.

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
