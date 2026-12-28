# Voice

Two small programs that let you talk to BytesOS. Why they are made this way, and what was measured: [docs/voice.md](../docs/voice.md).

| | |
| --- | --- |
| `hear` | sound in, text out, on the device itself. 16 kHz, one channel, 16 bit, no header |
| `pair` | another phone at home becomes the microphone, with the speech recognition of its own keyboard. Text in, text out |

Both print one line for everything that was said. So the start screen needs only one way to read them.

## Build and test
```
voice/build.sh        # out/voice: hear, pair, model/, licenses/
```
It needs Docker on a 64-bit ARM computer, and Go. Everything it fetches is checked against a sum. At the end it runs [the tests](test/test.sh): words, silence, noise, endless speech, rights given up, no work while nobody speaks.

## Use
```
some-microphone | hear -m model -w model/words.txt          # as long as sound comes
some-microphone | hear -m model -w model/words.txt -1 -g 8   # one sentence, or give up after 8 seconds (exit code 3)
pair -host 192.168.0.20 -friends /data/friends -invite 5m    # shows a code to look at with another phone
```
`hear -s 3` writes `ready`, `speech`, `thinking` and `rest` to descriptor 3, for the sign on the screen. What `pair` reads from its own input appears as the answer on the other phone.

## Files
- [hear/hear.cc](hear/hear.cc): the pipe, the pause, the lock. [hear/sound.h](hear/sound.h): from sound to 80 bands. [hear/words.h](hear/words.h): the model, the search, the word list.
- [words.txt](words.txt): words that are likely here. Add yours, one in a line.
- [models.py](models.py): makes the models small and ready to load.
- [measure/](measure): our sentences, the count of wrong words, and the script for the phone.
- [pair/](pair): the page, its lock, and a small QR code writer.

## Licenses
`hear` and what belongs to it (`hear/`, `models.py`, `measure/`, `test/test.sh`): MIT, because parts it is linked with are under Apache 2.0 and those do not go together with GPL-2.0-only in one program. `pair`: GPL-2.0-only, as the rest of BytesOS. Models: SpeedASR-v1-65M under Apache 2.0, Silero VAD under MIT. ONNX Runtime: MIT, with parts under Apache 2.0, BSD and MPL 2.0; their texts are in `out/voice/licenses`.

The two recordings in `test/` are from [LibriSpeech](https://www.openslr.org/12), clean test set, CC BY 4.0 (Vassil Panayotov, Guoguo Chen, Daniel Povey, Sanjeev Khudanpur), cut out as raw samples.
