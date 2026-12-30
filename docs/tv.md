# TVs

The remote control is always under some cushion, and the device is in your hand. So it switches the TVs of your house itself, over your own network. No account, no company in between, and it also works while the internet is down.

**So far this has only controlled pretended TVs.** They were written after what others have found out about the real ones, and no real TV has been asked yet. Whoever has one of these can help: say what happened, also when it just worked.

## How it works
1. Switch the TV on. Touch **TVs** on the start page, then **Look for them**. The device asks its network who is there. It never does that by itself.
   Some TVs do not answer such a search. Then touch **Type an address**: the TV shows its address in its network settings.
2. Touch **Add**. An LG or a Samsung asks on its own screen whether BytesOS may control it: say yes there with its remote control. A Google TV shows a code of six signs, and you type it here. A Roku asks nobody.
3. Each TV has a page with large buttons: off and on, louder, quieter, mute, the arrows with OK, back and home, play and pause, and its apps and inputs when it tells which ones it has.
4. **Change** on that page gives it another name, or takes it away.

You can also say it on the page Ask: "turn off the TV", "louder please", "put on Netflix in the living room". The model at home then offers a button, and nothing happens before you touch it. "Turn off the TV and the lights" becomes a list with one button, see [the start screen](../start/README.md). "Lights off" never touches a TV. A TV is switched off or on in such a list only when you have named it, in a sentence of which the device knows every word. With "everything off but the TV" or "leave the TV on" it is no part of the list, at most a button of its own. "The TV" is name enough while there is only one; with more of them say the room as well.

## What it knows

| | What it needs | Apps and inputs |
| --- | --- | --- |
| **Roku**, boxes and TVs | on the Roku: Settings, System, Advanced system settings, Control by mobile apps, Network access, and there not "Limited" or "Disabled". It says so here when it refuses | both |
| **LG** with webOS | your yes on the TV | both |
| **Samsung**, smart ones from 2016 on | your yes on the TV | apps, when it lists them, and a button for the source |
| **Google TV** and **Android TV**, from many makers | the code on the TV | it does not list them. There is a button for the source |

Left out: Samsung TVs before that, and those that only have the older way in without a key. Fire TV, Apple TV, Vizio and others are not here yet.

## On and off
**Off counts only when the TV says so, or when it has answered, was told, and then stops answering twice.** One that does not answer from the start is "maybe off already", and that is not called done. Samsung and Google TV have one key for both, so the device looks right before it presses that, and presses it once at most.

**Some Samsung TVs do not tell whether they are on.** Those are never switched blindly: "off" could switch them on. Their page has one button **Power** instead of Off and On, for somebody who sees the TV.

**The other keys do nothing while the TV is off**, because some wake up as soon as somebody speaks to them.

**On** is harder, because many TVs leave the network when they are off:
- An LG only comes with a call to its network card. Allow in its settings that it is turned on over Wi-Fi or by a mobile phone.
- A Samsung wants that call as well, and the same kind of setting. It can say "standby" for a while although it wakes up, so the device waits 15 seconds before it presses the key.
- A Roku needs "Fast TV start" to hear anything while it is off.
- A Google TV does not tell the number of its network card. When it has left the network, only its own remote control brings it back.

## What it keeps
The file `/data/settings/tvs.json` holds the names, the addresses, the numbers of the network cards, the lists of apps, and the keys that the TVs have given. Only the system can read it. The model hears the names, and which are on when somebody has just looked. It hears no address, no key, and not which apps you have.

- **The same TV.** Certificates of TVs are signed by nobody. The device remembers the one that the TV had when you said yes, and gives its key to no other one. Should a TV get a new certificate, take it away and add it again. A Roku has no key and no encryption: there the device compares its serial number, and everybody in your network can control it anyway. Some old LG TVs cannot encrypt, and then somebody in your network could read their key.
- **Another address.** When the router has given a TV a new address, touch **Add a TV**: the search finds it by its number, and the certificate still has to be the same.
- **Only the house.** The device speaks to addresses inside the house and to no others, whatever somebody types or a TV answers.
- **"Take it away"** forgets the key here, and ends what is still at work for that TV. The TV can still have BytesOS on its own list of devices, and you can delete it there.

A TV is asked how it is only while somebody looks at its page.

## What is not proven
- No real TV of any maker has been controlled yet.
- Whether each TV keeps its certificate after an update, and whether each Samsung still answers while it is off.
- Whether 15 seconds are enough for every Samsung that wakes up.
- LG: the device asks for its rights without a signature, like the maker's own published library does. Very old or very new ones may want more.
- Opening the way in switches some Samsung TVs on by itself. The device looks again before it presses the key, so that this does not turn them off.

## For programmers
[`tv/`](../tv) is a small Go module without anything from outside: `Search` and `Which` find them, `Pair` or `Begin` and `Finish` get the key, and a `Talk` has `Look`, `Press`, `Off`, `On` and `Choose`. The pretended TVs are in [`tv/pretend`](../tv/pretend): they refuse, fall silent, change their certificate, and answer with nonsense or without an end. The pages are in [`start/tvs.go`](../start/tvs.go) and [`start/tvpages.go`](../start/tvpages.go).

How these TVs speak was learned from
[Roku's own description](https://developer.roku.com/docs/developer-program/dev-tools/external-control-api.md),
[LG's Connect SDK](https://github.com/ConnectSDK/Connect-SDK-Android-Core), and from what the people around [Home Assistant](https://www.home-assistant.io/integrations/) have found out: [rokuecp](https://github.com/ctalkington/python-rokuecp), [aiowebostv](https://github.com/home-assistant-libs/aiowebostv), [samsungtvws](https://github.com/xchwarze/samsung-tv-ws-api) and [androidtvremote2](https://github.com/tronikos/androidtvremote2). Thank you. No code was taken from them.
