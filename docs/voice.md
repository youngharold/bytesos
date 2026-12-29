# Talking to BytesOS

You can type to BytesOS with a finger on glass. Talking is easier. This page says how an old phone turns speech into text by itself, what was measured, and how sound gets into it.

**In short, December 29, 2026**
- `hear` turns speech into text on the phone itself, without a network. One program, one folder with models.
- **The phone hears through its own microphone.** Touch the sign on the page for your own words, say a sentence, and it stands there as text. Then you read it, and ask.
- It needs 0.3 seconds of work for one second of speech, so 1.5 seconds for a sentence of five. At most 203 MB of memory. In sentences it was not prepared for, it found 92 of 100 key words such as BIOS or driver. Computer voices spoke them, no person yet.
- Where a device has no microphone, another phone at home can be the one you speak into. It sends text, not sound. `pair` does that, tested between two computers.
- Not tested yet: a person who speaks into it. So far the recognizer got recordings, and the microphone got the quiet of a room.

## The model
We looked for small models that may be used and passed on freely, and tried seven of them on the same recordings. The numbers are wrong words out of a hundred, so less is better.

| | License | Read aloud | The same, loud noise | Harder readers | British and Irish dialects | Parliament | Conversations, many accents | Our 30 sentences | The same, noise | Our key words found |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| **`hear`: SpeedASR, speech detection, word list** | Apache 2.0 | 2.5 | 3.2 | **6.2** | **6.6** | **3.9** | 17.9 | **2.4** | **3.3** | **98 %**, 98 % |
| [SpeedASR-v1-65M](https://huggingface.co/SpeedAudio261119/SpeedASR-v1-65M) alone | Apache 2.0 | **2.3** | **2.9** | 6.3 | 6.8 | 4.0 | **17.5** | 4.8 | 6.2 | 90 %, 89 % |
| [Moonshine small](https://github.com/moonshine-ai/moonshine), streaming | MIT | 2.9 | 5.7 | 6.7 | 9.0 | 4.5 | 28.5 | 2.4 | 5.8 | 96 %, 93 % |
| [Whisper](https://github.com/ggml-org/whisper.cpp) base.en | MIT | 4.2 | 6.3 | 9.7 | 8.7 | 5.2 | 27.8 | 2.6 | 4.7 | 96 %, 94 % |
| Whisper tiny.en | MIT | 5.3 | 8.1 | 13.0 | 11.6 | 6.7 | not run | 5.7 | 11.1 | 91 %, 85 % |
| Moonshine tiny, first version | MIT | 4.3 | 9.8 | 11.7 | 13.4 | 7.5 | 37.5 | 11.6 | 16.9 | 83 %, 78 % |
| Moonshine tiny, streaming | MIT | 5.0 | 9.3 | 12.7 | 12.5 | 13.1 | 38.5 | 8.2 | 16.2 | 86 %, 78 % |
| [Zipformer 20M](https://github.com/k2-fsa/sherpa/blob/master/docs/source/onnx/pretrained_models/small-online-models.rst), streaming | Apache 2.0 | 11.0 | 14.7 | 17.1 | 23.7 | 22.8 | 59.2 | 45.3 | 50.6 | 53 %, 47 % |

And what they cost on the phone, four small cores, 34 recordings, 125 seconds:

| | Work for one second of speech | Most memory | Wait after the last word of a recording |
| --- | --- | --- | --- |
| **SpeedASR** | 0.29 s | 423 MB, in `hear` 203 MB | 1.07 s |
| Moonshine tiny, streaming | 0.24 s | 283 MB | 0.60 s |
| Moonshine tiny, first version | 0.25 s | 188 MB | 0.93 s |
| Zipformer 20M, streaming | 1.19 s, too slow | 108 MB | 0.62 s |
| Moonshine small, Whisper | not run on the phone yet | | |

**Chosen: SpeedASR-v1-65M.** It makes the fewest mistakes nearly everywhere, most clearly where it counts: noise and accents. It needs a third of the time that the speech lasted. A smaller model would save little and mishear more. It reads a sentence when it is finished, so nothing appears while you are still speaking. And it fails on pieces of more than about 40 seconds, so `hear` cuts at 20.

### The recordings
Between 60 and 180 from each set: [LibriSpeech](https://www.openslr.org/12) "clean" and "other" (CC BY 4.0), the noise of [VoiceBank-DEMAND](https://datashare.ed.ac.uk/handle/10283/2791) (CC BY 4.0) mixed in at 5 and 10 dB, [English dialects](https://www.openslr.org/83/) (CC BY-SA 4.0), VoxPopuli in the corrected copy of Artificial Analysis (CC0), [EdAcc](https://datashare.ed.ac.uk/handle/10283/4836) (CC BY-SA 4.0), without the two recordings over 30 seconds. A set with more accents was left out, because many of its right texts were wrong. **Our own** 30 sentences are what a person says next to a broken computer, with names of makers, keys and parts ([sentences.txt](../voice/measure/sentences.txt)). Six computer voices from five countries spoke them. That is easier than real people in a real kitchen, so take these numbers as the best case. No person has tested `hear` through a real microphone yet.

### The list of likely words
[words.txt](../voice/words.txt) names what is likely next to a broken computer. These words get a small push while the model decides, and are written as in the list: "f twelve" becomes F12, "wi fi" becomes Wi-Fi. On 20 other sentences, written after the list was finished, it raised the key words found from 80 to 92 %. Dialects and reading stayed as they were (6.9 to 6.8, and 2.5 to 2.5). It has a price: "bias" is always written BIOS.

**Mistakes that turn the meaning around do happen.** "Unplug the charger" was heard as "plug the charger" by two of five voices. So the phone must show what it heard, and ask before it does something that cannot be undone.

### Looked at and left out
- [VoxNexus-ASR-en-24M](https://arxiv.org/abs/2612.14803): 26 MB and very good for its size. But the files are behind a form with its own terms, so we did not take them.
- [Whistle](https://huggingface.co/Cactus-Compute/whistle), 17 MB: the program for it exists only in finished form, and its package has a file for reports about use.
- [sanoASR](https://huggingface.co/ampixa/sanoasr), 3 to 7 MB: made for audio books, 40 % wrong in parliament by its own numbers.
- Kroko: its license (CC BY-SA) does not fit.
- Whisper with a shortened window, the usual way to make it fast: it repeated itself without end on short sentences.

## How it knows that somebody speaks
Phones and speakers do this [in steps](https://www.xmos.com/documentation/XM-015450-TM/html/doc/rst/low_power.html), and each step wakes the next, more expensive one. The first asks only how loud it is, and runs in a chip that needs next to nothing. The second asks whether it is speech. Only then the real work begins. `hear` does the same in software:

1. **How loud is it?** Compared with the quiet of this room, 31 times a second. In silence nothing else runs.
2. **Is it speech?** A small model, [Silero VAD](https://github.com/snakers4/silero-vad) (MIT, 2.2 MB). Others claim to be better ([FireRedVAD](https://github.com/FireRedTeam/FireRedVAD), [a comparison in noise](https://arxiv.org/abs/2610.14607)); on our recordings this step lost nothing, so there was no reason to change.
3. **What was said?** It begins 0.4 seconds before the first sound that counted, so that "my" in "my computer" is not cut off. A pause of 0.7 seconds ends the line. After 0.3 seconds it already works on the text, so that it is there sooner.

Nothing here listens for a name such as "Hey Bytes". That would mean that a microphone is always open, and the owner decided nothing about that yet. The sound chip of this phone has a detector of its own that works while everything else sleeps, so it could be done cheaply once that chip runs.

## The program
[voice/](../voice/README.md) has all of it. Sound goes in through a pipe, text comes out, one line for everything between two pauses:
```
some-microphone | hear -m model -w model/words.txt
```
| Measured on the phone, four small cores | |
| --- | --- |
| Work for one second of speech | 0.35 s (39.5 s of speech in 13.7 s) |
| Most memory | 184 MB |
| Ready after the start | 1.6 to 2.4 s |
| 18 of our sentences, six computer voices | 17 word for word. In one the first word was missing: "Control Alt Delete" without "Press" |
| The whole phone while it works | 2.9 W |
| The whole phone while the microphone is on and nobody speaks | 0.96 W, against 0.82 to 0.95 W before |

On another 64-bit ARM computer it passes all its tests, and in ten seconds of silence it uses less than a hundredth of one core.

Not measured yet: the wait after the last word as a person feels it.

It is built from source by one script, with [ONNX Runtime](https://github.com/microsoft/onnxruntime) (MIT) reduced to the 47 operations that these models need. The whole program is 5.3 MB and the models are 77 MB. The usual build of ONNX Runtime can send reports about use to its maker. Ours is built without that part.

**License.** `hear` stands on parts under Apache 2.0, and those may not be linked into a program under GPL-2.0-only, the license of this repository. So it is a program of its own, connected by a pipe, and its few files say MIT.

## Where the sound comes from
| | Works today | What is missing | Purchase |
| --- | --- | --- | --- |
| **Another phone or computer at home** | **yes**, between two computers | a try with a real phone | no |
| The microphone of the computer on the cable | no | a small part in the [helper](plug.md) | no |
| USB microphone or headset | no | kernel options, and 5 volts out of the port | an adapter |
| Bluetooth headset | no | everything above the radio | a headset |
| **The phone's own microphones** | **yes** | a try with a person | no |

**Its own microphones are the right way, and they work.** For a device without one there is the other phone. The rest are detours: much work, and something else to carry around.

### Another phone or computer at home (built)
Your own phone already understands speech, in every text field: there is a microphone on its keyboard. `pair` uses that.

1. BytesOS shows a code. Look at it with the camera of your phone.
2. A page opens. Tap the field, tap the microphone on the keyboard, say it, send it.
3. The text appears in BytesOS, and the answer on the page.

- **Only text crosses the house, never sound.** On an iPhone the work is [done on the phone itself](https://support.apple.com/guide/iphone/dictate-text-iph2c0651d2/ios) in many languages. Google's keyboard may [send the sound to Google](https://support.google.com/gboard/answer/9058584), depending on its settings. The page says so.
- **Only paired phones.** The code is good once and for a few minutes. After that both sides share a key that never travels again. Everything is encrypted and numbered: changed, repeated or strange messages are thrown away. Only addresses of the home network are answered.
- **What it cannot do.** The page comes over plain http, because a home has no certificates. Somebody who is already inside the home network and can change what others receive could change the page itself. They could not read what a page sent that had loaded before. For more than text to the agent, that is not enough.
- Tested: pairing, sentences and answers with a browser on a computer, and tests against strangers, repeated and changed messages. `pair` itself has run on a computer, not on the phone yet. **Not tested: the dictation of a real phone.**

### The microphone of the computer on the cable (an idea)
While the phone is the plug, it hangs on a computer, and a laptop has a microphone. The helper could send its sound over the cable, 32 KB a second, straight into `hear`. For that moment it is the most natural way: one speaks to the computer that is being repaired. It only works once Windows or BytesOS runs there.

### USB microphone or headset (not tried)
- The kernel has the drivers, but they are switched off: sound (`SND_USB_AUDIO`), USB as the host (`USB_XHCI_HCD`, `USB_DWC3_DUAL_ROLE`), and the chip that sees what is plugged in (`EXTCON_USBC_TUSB320`). The device tree says `peripheral`.
- The port must give 5 volts. The charging chip can do that, but our driver for it has no such part. A hub with its own power supply would get around it.
- Headsets with only a plug adapter in the cable do not count: their sound goes to the sound chip, see below.
- The real problem: this phone has one port. It is also the charger, the plug, and the way we look into it.

### Bluetooth headset (not tried)
The chip (Broadcom BCM4358) hangs on a serial port, and the kernel has a driver for its family. It needs the maker's file from the phone's own storage. A [project for a phone with the same processor](https://github.com/luvingiane/oneplus2-mainline) reports working Bluetooth sound. Above it, the headset part (calls, not music) needs a program that does not exist in our small system. And one must have such a headset, and keep it charged.

### Its own microphones (built)
The phone has three, and all three hear. The one at the lower edge is used. The way of the sound, from the chip to the program:

| Part | |
| --- | --- |
| The microphone, on input 1 of the sound chip WCD9330 | described in the [device tree](https://github.com/youngharold/second-shift/blob/main/docs/patches.md) of Second Shift |
| The driver for that chip | from [msm8994-mainline](https://github.com/msm8994-mainline/linux), made for another phone with the same processor. We added input 1 |
| The bus to that chip (SLIMbus) and its memory mover | the kernel had both. Our first description gave the memory mover the register plan of a younger chip, and the phone hung. With the right one (BAM 1.4) it works |
| The processor for sound (ADSP) | started with its program from the phone's own storage. That program is never copied out of the phone |
| [mic](https://github.com/youngharold/second-shift/blob/main/initramfs/mic.c) | opens the way, passes the sound on, closes the way |
| [listen](https://github.com/youngharold/second-shift/blob/main/initramfs/listen) | one sentence, from the microphone to text |

**The processor for sound starts with the first touch and then stays on** until the phone starts again. It needs 0.4 s to start and 0.12 W while nothing happens. Stopping it would be worse: afterwards the phone takes 0.7 to 1 W more than before, in all four ways of stopping that we tried. Why is not known. Never started, it takes nothing.

## Privacy
- **Nothing spoken is kept or leaves the device.** `hear` has no file and no network: after loading its models, it gives up the right to open files, connections and other programs, for good, and checks that. All that comes out is text, into the pipe.
- **A larger model gets text only,** and only when the owner asks one.
- **It listens after a touch, and only for one sentence.** The start screen starts the microphone and `hear -1`, which ends by itself after one line, and with `-g 8` also after eight seconds without speech. Then the microphone is closed because nothing runs any more, not because a setting says so. A second touch, a key, another page or a dark screen end it, too. And when the start screen itself is killed, the microphone is off 0.2 seconds later. All of that was tried on the phone.
- **What it heard is never sent by itself.** It stands where typed words stand. Somebody reads it, may change it, and asks.
- **The screen shows it.** `hear -s FD` says `ready`, `speech`, `thinking` and `rest`. The sign on the screen belongs to these words: from the touch until `rest`. On the start screen the microphone is purple for as long as it is on.
- **Speech from anywhere is not an order from the owner.** A television can say "erase the disk". What was heard is shown first, and dangerous steps need a finger.

## Should it speak?
Not now, on this phone.
- Its loudspeakers hang on two amplifiers (MAX98925). The kernel has a driver for them, and the sound would come from the processor that now runs. Nobody has described the wires between them for this phone yet.
- An answer on the screen is faster to read, can be read twice, and disturbs nobody at night. Spoken answers are worth it when the eyes are elsewhere: under a desk, behind a computer.
- Until then the paired phone could read an answer aloud, its browser can do that. There are small free voices for later, such as [Piper](https://github.com/OHF-Voice/piper1-gpl) (GPL-3.0, so a separate program again) and Kokoro (Apache 2.0). None was measured.

## Next
1. A person speaks into the phone, in a real room with real noise.
2. The wait between the last word and the text, and whether it can be shorter.
3. `pair` with a real phone, for computers without a microphone.
4. The loudspeakers, for the moments when nobody looks at the screen.
