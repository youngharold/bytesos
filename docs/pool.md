# Many old phones, one large model

**An idea with numbers, from December 28, 2026, a first measurement with pretended devices, and [a first piece that works](#what-exists) between virtual computers. No pool of real devices has run yet.** The goal: twenty old phones on the same Wi-Fi run a model together that none of them could hold alone, at a few word pieces a second.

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

## The first measurement
On December 29 a model of 0.8 billion parameters was cut in two and in three. Each part ran in a program of its own with two processor threads, all of them on one computer. Between them was the same kind of [door](plug.md) that BytesOS has between its devices, with a delay of 5 ms each way as on a slow Wi-Fi. The programs are those of llama.cpp, whose parts can speak to each other.

| | One word piece | Sent for it |
| --- | --- | --- |
| Alone | 24 ms | |
| In two halves, no delay | 29 ms | |
| In two halves, 5 ms each way | 40 ms | 11 KB there, 4 KB back |
| In three thirds, 5 ms each way | 53 ms | twice that |

- **The words were exactly the same** in all cases.
- **Each border costs one way there and back, and nothing else worth mentioning.** 15 KB for a word piece is little even for a poor Wi-Fi.
- **Two settings decide.** Left alone, the last step ran on the far device and sent its whole list of 248,000 candidates back: 1 MB for every word piece. It belongs on the device that asks. And the copies that the server keeps of its state cost 9 MB for each question, so they are off.
- A question costs about 1 MB once, mostly the plan of what is to be calculated.
- The parts of the model travel once, at the start: 148 MB for half of this small one. For a large one they should stay on the disk of each member.

This says nothing about speed on old devices, because one modern computer played all of them.

## What exists
Old computers on which BytesOS is installed can calculate one model together. One of them is the hub: it has the model file and answers the questions. The others are members, each with some layers.

```sh
tools/build-llama-pc.sh                         # once: the programs for the hub and for the members
out/reach pool model.gguf Kitchen Attic Shed    # Kitchen is the hub
out/reach -on Kitchen open ai 127.0.0.1:8091    # ask it, as with "ai"
out/reach -on Kitchen work ai                   # how it is, and who is missing
out/reach -on Attic work                        # a member says for whom it works
out/reach pool-off Kitchen Attic Shed           # the end of it
```

`pool` reads the beginning of the model file, asks each computer how much memory is free, and says who gets what before it changes anything:

```
Kitchen  the hub: the whole file, 1724 MB, on its disk, and the work for the layers 1 to 31 of 121. That needs 1091 MB of memory, and it can give 1182
Attic  the layers 32 to 76. That needs 1079 MB of memory, and it can give 1178
Shed  the layers 77 to 121. That needs 1075 MB of memory, and it can give 1179
```

If it does not fit, it says how many MB are missing and leaves everything as it is. The layers are divided so that the memory of nobody gets much fuller than that of the others.

**The file may be larger than the memory of the hub.** On a computer that starts BytesOS from its own disk, it stays on that disk. The locked-in program sees it as a file that it can only read, and maps it. The kernel then reads what the program touches, and gives the pages up again when somebody else needs the room. So only the first and the last step and the hub's own layers stay in its memory. What the members calculate is read, sent and forgotten. See [large files](work.md#large-files) for how that works.

The file has to be read once for its sum whenever the computer starts, and by the program each time the AI starts. `pool` says what that will cost, from the speed that it has just seen:

```
Kitchen  whenever it starts, it reads 4137 MB from its disk and sends 1122 MB to the others. An estimate from what was just measured: about 7 minutes
```

One computer alone could be made to map such a file as well, but then it helps little: with the larger model below and 1,640 MB of memory, a virtual computer read about 1.5 GB from its disk again for every word piece. In the pool it reads nothing after the start.

A hub without such a disk, a computer that was started from a drive, or an older BytesOS keeps the whole file in memory, as before. `pool` says so, and why.

**How the parts speak to each other.** The author of llama.cpp warns that whoever may speak to the program of a member can probably take it over. So that program is [locked in](work.md#the-room-of-a-program) like every other one and has no network, and the program of the hub has none either. Each of them only knows a socket in its folder. The first program of the hub carries the bytes from there to the [door](plug.md) of the member, and that door carries them to the socket on its side. Neither looks at what goes through.

The door of a member opens this one way for two keys: that of home, and that of the hub which home has named. The hub gets nothing else there, no report, no file and no job. Only one can use the way at a time. Home can take the right back, and then the way is cut at once. The right lies on the disk of the member, and it counts for nothing when the computer gets another home.

**When a member is gone,** the hub ends its AI, because it cannot go on without those layers. It says who is missing, in `work` and in the report, and asks again after one second, then two, four and so on up to a minute. When its program had read for minutes before that, the pause can grow to five minutes, so that it does not read for nothing. The AI starts again only when all members are there. The question that was being answered is lost.

`tools/pool-test.sh` has shown this with virtual computers in one pretended house, twice. Once with a model of 0.8 billion parameters. And once with a pretended larger one: the layers of the first, five times behind each other. What that one says makes no sense, but it has to say the same everywhere.

| | Small model | Pretended larger model |
| --- | --- | --- |
| The file | 521 MB | 1,724 MB |
| Memory of each of the three computers | 960 MB | 1,640 MB, less than the file is long |
| One of them alone | "needs about 1361 MB", refused | "needs about 2865 MB", refused |
| Two of them | "93 MB are missing" | "761 MB are missing" |
| Three of them, and one large computer alone | the same 8 word pieces | the same 8 word pieces |
| Limit of the hub's program | 454 MB | 1,071 MB |
| What it takes for itself, and what it uses of the file | 96 MB and up to 242 MB | 222 MB and 841 MB |
| Memory of the members' programs | 148 and 229 MB | 710 and 686 MB |
| Read from the hub's disk until it could be asked, with the system and the sum | 696 MB | 4,264 MB |
| Read from it for an answer | nothing | nothing |
| A member is switched off in the middle of an answer | known after 41 s | known after 39 s |
| It is switched on again, and the pool works without help | after 51 s | after 95 s |
| The hub loses its power and gets it back | works after 70 s | works after 180 s |

Every instruction of a virtual computer is played by another one, so these times say nothing about real computers.

In the first case the three had processors of two generations. In the second they had the same one, and so had the large computer. Each generation rounds in its own way, and in a model that makes no sense many words are nearly as good as the best one, so there that decides: with mixed processors the first few word pieces were the same and then they went apart. That the pool itself changes nothing was looked at more closely without virtual computers, on one modern processor: alone and in three parts, even the distances between the best words were the same to three digits. A real model can also come to such a point, on any two computers.

**What it cannot do yet**
- **It is slower than one computer that can hold the model alone,** and `pool` says so when the hub could.
- **Each start of the AI costs time.** The hub reads the file and sends the layers anew, also when only a member was away. When the file is longer than the memory that is free, the program reads about 1.4 times the file, because it reads all of it before it begins to send. On an old disk with 40 MB a second and a file of 4 GB that is over two minutes, and nearly two more for the sum when the computer starts. That is a calculation, no real disk was tested.
- What the programs take besides the layers was measured with these two models only. For others it is a guess with some room.
- A member whose program hangs while the computer itself still answers is not noticed.
- When a computer goes back to an older BytesOS, the pool has to be set up again.
- Phones are no members yet. One conversation at a time, with 4,096 word pieces.
- It works in one network of a house, by cable or Wi-Fi. Only a pretended cable was tested.

## How it gets faster
- **Guess first, check together.** A small model on one phone guesses several word pieces ahead, and the pool checks them all in one round. [Tightwad](https://github.com/youngharold/tightwad) does this for pools of graphics cards. How much it brings with old phones has to be measured.
- **Many conversations at once.** While one phone works on its slice, the others wait. With a conversation for each phone the chain is always full, and twenty phones do up to twenty times the work of one conversation. That fits agents, which work side by side, better than a person who waits for one answer.
- **The large cores.** The four fast cores of the first phone are still off.

## What others have measured
- [prima.cpp](https://arxiv.org/abs/2504.08791) runs a usual 70B model on four devices of a home over Wi-Fi: 674 ms for a word piece, 1.5 a second. One of the four was a phone, and two had graphics cards.
- [Four Raspberry Pi 5](https://linuxgizmos.com/raspberry-pi-5-cluster-runs-qwen3-30b-a3b-at-15-tokens-s-on-cpu/) on a cable run a 30B model with 3B active at 15 a second. They work on every step together instead of one after the other. That needs a fast cable, not Wi-Fi.

## The honest part
- **Power:** twenty phones that are switched on for one conversation use more energy for a word piece than one new computer. The pool makes sense when it is always busy, or when the phones are there anyway and a new computer would have to be bought.
- **One phone fails, the chain breaks.** Every slice has to be on two phones, or be loaded again quickly.
- **Twenty phones on one Wi-Fi** talk one after the other. A second access point or USB cables help.

## Steps
| | Step | Checked by |
| --- | --- | --- |
| 1 | One small model on one phone | the same answers as on a computer, speed and energy |
| 2 | The same model cut in two, one half on the phone, one on a computer | the same answers, what the Wi-Fi costs. With pretended devices: the same, and 15 KB for a word piece |
| 3 | A second phone, guessing ahead | faster than without, or it is dropped |
| 4 | Three to five phones of different kinds, one is switched off in the middle | the answer goes on. With virtual computers: the answer is lost, and the pool works again when the one is back |
| 5 | Twenty phones and a large model | a few word pieces a second |
