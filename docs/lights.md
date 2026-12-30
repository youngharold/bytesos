# Lights and plugs

Your lamps hang on your wall and use your power. So the device in your hand switches them itself, over your own network. No account, no company in between, and it also works while the internet is down.

**So far this has only switched pretended lamps.** They answer the way their makers describe it. Real ones come next, and whoever has some can help: say what happened, also when it just worked.

## How it works
1. Touch **Lights** on the start page, then **Look for them**. The device asks its network who is there, and shows what it knows.
2. Touch **Add**. A Hue bridge wants somebody to press its round button. A device with a password asks for it. All others are there at once.
3. One with the **Matter** sign stays in the app that it is in. Look there for a way to share it with another app: it shows a code of 11 digits for some minutes. Here, touch **Type a Matter code**. From then on both can switch it.
4. Each lamp is one line: touch its name for on or off, touch the bar to say how bright. **Lights off** makes the house dark.

You can also say it in your own words on the page Ask, for example "it is too dark at my desk". The model at home then offers a line such as "Switch on Desk lamp". Nothing is switched before you touch that line. For "turn all lamps off every night at eleven" it offers the page for set times with that filled in, and it counts once you touch **Keep it**. Several things in one sentence become a list with one button, see [the start screen](../start/README.md). There a plug says that it is one, and it is in the list only when you have said its whole name, in a plain English sentence. A room is not enough, and with "except", "not" or any word that the device does not know, the plug is a button of its own.

**At set times.** Below the lamps, touch **At set times**: a lamp goes on or off by itself every day, from Monday to Friday, at the weekend or once, and "All lamps off" makes the house dark at bedtime. This also works while the screen rests or is locked. When a lamp does not answer just then, it is asked again for three minutes, and looked for at another address. When somebody has touched it on this screen in the meantime, that counts. If the device was off at that time, it catches up for ten minutes and not later. What was set for once and missed stays in the list and says so. At the same minute a single lamp is the exception: "all lamps off" and "hall on" together leave the hall on. The times lie in `/data/settings/lamp-times.json`, and [`start/times.go`](../start/times.go) does it.

**Plugs are never switched with all the others.** What hangs on a plug can be a lamp, and it can be the freezer. The same goes for a relay in a wall, and for a lamp on a Hue bridge that has no brightness: bridges call some plugs a lamp. "Lights off" and "All lamps off" leave all of these as they are, and you switch each of them by itself.

## What it knows

| | How it is found | What it needs |
| --- | --- | --- |
| **Philips Hue**, and what else is joined to its bridge | by itself | one press on the bridge |
| **Shelly**, both generations | by itself | its password, if you have set one. A roller shutter is left alone. With another user name than `admin` on one of the first generation, type `name:password` |
| **WLED** | by itself | nothing |
| **Matter**, the common language of newer lamps, plugs and bridges of nearly all makers | with its code | the code from the app that it is in now |
| **Tasmota**, on plugs and lamps of many makers | mostly by its address: touch "Type an address". Few of them say that they are there | its password, if you have set one. The relays of a roller shutter are left alone |

What only works through its maker's cloud is not on this list. [What you own is yours](goals.md), so we look for the way in there, one kind at a time.

## What it keeps
The file `/data/settings/lights.json` holds the addresses, the names, the passwords, and the key that a bridge has given. Only the system can read it, and it never leaves the device. "Take it away" forgets the device there. A Hue bridge remembers the key until you delete "bytesos" in its own app.

- **Another address.** Routers give out new addresses, and then a freezer can have the one that a lamp had. So before it switches anything, the device asks who is there, and compares the number that each of them has from its maker, unless that one has answered in the last 15 seconds. The right one is looked for in the network by that number, while somebody looks at the page or when a set time has come. A Tasmota with a password tells nobody its number: when it has moved, take it away and add it again.
- **The same bridge.** The device remembers the certificate that the bridge had when you pressed the button, and gives its key to no other one. Should a bridge ever get a new certificate, take it away and add it again.
- **Shelly of the first generation and Tasmota** want their password as plain text, whoever speaks to them. Somebody in your network could read it, or pretend to be the lamp to get it. Better use one for them that you use nowhere else.
- **Only the house.** The device speaks to addresses inside the house and to no others, whatever somebody types or a lamp answers.

- **The keys for Matter** are made on this device, before the first lamp joins, and lie in `/data/settings/matter.json`. "Take it away" tells the lamp to forget them. When it does not answer just then, its other app can take this device away. Should that file ever be lost, the page says so: take these lamps away and let them join again.
- **Who made it?** A Matter device shows certificates of its maker. BytesOS does not compare them with a list of makers, so a name of a maker is only what the device says about itself.

They are asked how they are only while somebody looks at the page. At a set time only those are asked that are to be switched.

## What Matter cannot do here yet
- **A new lamp cannot begin here.** It learns the Wi-Fi from another app first, over Bluetooth.
- **Lamps with Thread**, a radio of its own, are reached through a box of some maker that has this radio, a speaker or a TV box for example. The box says to the whole network which small network lies behind it. Anybody in the network could say such things, and the kernel's own way to listen takes all of it, up to a full memory. So BytesOS [listens itself](../start/roads.go), and only when it opens a new line to a lamp that has no other address. It takes the way to the small network of this lamp and one address for itself. Both end after half an hour, and are asked for again when they are needed. There is no way out of your house in it. Somebody in your network can still say that the way leads to them. Then the lamp does not answer, but they cannot switch it: a lamp and BytesOS know each other by their keys. `tools/roads-test.sh` looks for a lamp with a real kernel, a pretended box and somebody who shouts false ways and addresses. Two things are open: a box can also give its lamps addresses of the whole world, when the provider hands out several networks, and lamps that have only such an address are not reached yet. And **no real box and no real lamp of this kind have been tried yet.**
- **Relays in a wall** are left alone by "Lights off" when they say what they are. Some call themselves a lamp, and then nobody can tell.
- BytesOS is not certified for Matter, and uses a number that is kept free for tests. A lamp that is strict about that may refuse.

## For programmers
[`matter/`](../matter) speaks Matter: joining with a code, on and off, and how bright. It was written after the published standard, from the standard library of Go alone, and compared with published examples. Its [own page](../matter/README.md) says what that proves and what not.

[`lights/`](../lights) is a small Go module without anything from outside. `Which` turns answers from the network into places, `Pair` gets the key of a bridge, and a `Place` has `Lamps`, `Switch` and `Dim`. Its tests are the pretended lamps. The pages are in [`start/lamps.go`](../start/lamps.go) and [`start/matter.go`](../start/matter.go).

The makers' own descriptions that this was written after:
[Hue](https://developers.meethue.com/develop/hue-api-v2/) and [openhue](https://github.com/openhue/openhue-api),
[Shelly, second generation and later](https://shelly-api-docs.shelly.cloud/gen2/),
[Shelly, first generation](https://shelly-api-docs.shelly.cloud/gen1/),
[WLED](https://kno.wled.ge/interfaces/json-api/),
[Tasmota](https://tasmota.github.io/docs/Commands/).
