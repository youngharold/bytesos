# Many old phones, one large model

**An idea with numbers, from December 28, 2026. Nothing of it is built.** The goal: twenty old phones on the same Wi-Fi run a model together that none of them could hold alone, at a few word pieces a second.

## Is it possible?
Yes, with the right kind of model. Two things decide, and we have measured both on the first phone:

- **Reading weights:** 3.69 GB a second with all four small cores, see [small models](small-models.md).
- **Room:** 3 GB of memory, of which about 2.2 GB can hold a part of a model.

The model is cut into slices, one for each phone. A word piece passes through them one after the other, like through the hands of a bucket chain. So for one conversation the phones do not add up their speed, only their memory. **The time for a word piece is everything the model has to read for it, divided by the speed of one phone, plus the way over the Wi-Fi from phone to phone.**

That rules out large models of the usual kind, which read all of their weights for every word piece. But a *mixture of experts* reads only a small part of them. It needs much room and little reading, and that is just what a pile of old phones has.

| Model, packed to about 4 bits | Room | Phones | Read for each word piece | One conversation, by calculation |
| --- | --- | --- | --- | --- |
| 70B of the usual kind | 40 GB | 20 | 40 GB | one word piece in 11 seconds |
| 30B with 3B active | 18 GB | 9 | about 1.9 GB | 1.8 a second |
| 80B with 3B active | 45 GB | 21 | about 1.9 GB | 1.6 a second |

The Wi-Fi is counted with 5 ms from phone to phone. What travels is small, a few kilobytes for each step.

## How it gets faster
- **Guess first, check together.** A small model on one phone guesses several word pieces ahead, and the pool checks them all in one round. [Tightwad](https://github.com/youngharold/tightwad) does this for pools of graphics cards. How much it brings with old phones has to be measured.
- **Many conversations at once.** While one phone works on its slice, the others wait. With a conversation for each phone the chain is always full, and twenty phones do up to twenty times the work of one conversation. That fits agents, which work side by side, better than a person who waits for one answer.
- **The large cores.** The four fast cores of the first phone are still off.

## What others have measured
- [prima.cpp](https://arxiv.org/abs/2504.08791) runs a usual 70B model on four devices of a home over Wi-Fi: 674 ms for a word piece, 1.5 a second. They were stronger than our phone, and some had graphics cards.
- [Four Raspberry Pi 5](https://linuxgizmos.com/raspberry-pi-5-cluster-runs-qwen3-30b-a3b-at-15-tokens-s-on-cpu/) on a cable run a 30B model with 3B active at 15 a second. They work on every step together instead of one after the other. That needs a fast cable, not Wi-Fi.

## The honest part
- **Power:** twenty phones that are switched on for one conversation use more energy for a word piece than one new computer. The pool makes sense when it is always busy, or when the phones are there anyway and a new computer would have to be bought.
- **One phone fails, the chain breaks.** Every slice has to be on two phones, or be loaded again quickly.
- **Twenty phones on one Wi-Fi** talk one after the other. A second access point or USB cables help.

## Steps
| | Step | Checked by |
| --- | --- | --- |
| 1 | One small model on one phone | the same answers as on a computer, speed and energy |
| 2 | The same model cut in two, one half on the phone, one on a computer | the same answers, what the Wi-Fi costs |
| 3 | A second phone, guessing ahead | faster than without, or it is dropped |
| 4 | Three to five phones of different kinds, one is switched off in the middle | the answer goes on |
| 5 | Twenty phones and a large model | a few word pieces a second |
