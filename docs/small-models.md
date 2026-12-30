# Small models on the device itself

Can an old phone run a language model without help? Yes, a small one. This page says what is measured, what is only calculated, and what comes next. **Since December 28, 2026 one runs on the phone, by itself, without a network.**

## What limits it
For every word it writes, a model reads all of its weights from memory once. So the memory decides, and not the number of cores: speed is at most *memory per second* divided by *size of the model*.

This phone lacks the instructions that newer processors have for this work (`dotprod`, `i8mm`). They have to do it with plain NEON.

## Measured on the Nexus 6P, December 28, 2026
Four small cores (Cortex-A53, up to 1555 MHz). The four big cores are still off. Tool: [ai-speed.c](../tools/ai-speed.c).

| | 1 core | 2 cores | 4 cores |
| --- | --- | --- | --- |
| Read memory | 2.11 GB/s | 4.13 GB/s | 7.37 GB/s |
| Multiply and add, 4-bit by 8-bit, in the cache | 2.13 billion/s | 4.28 billion/s | 8.54 billion/s |
| The same with weights from memory, as a model does it | 0.97 GB/s | 1.98 GB/s | 3.69 GB/s |

The third line is a first, simple version of the inner loop. The memory could deliver twice as much, so there is room for better code.

| Four cores at work, screen on | Whole phone | Weights per second | Per joule |
| --- | --- | --- | --- |
| 672 MHz | 2539 mW | 1.74 GB | 0.69 GB |
| As fast as it can for half a minute (it slowed down to 1344 MHz at 73 °C) | 4987 mW | 3.31 GB | 0.66 GB |
| Nothing to do | about 1020 mW | | |

So slower is not cheaper. Working fast and then resting costs the same, and the answer comes sooner. Heat is the limit for long answers.

## A real model on the phone
Measured on December 28, 2026: [Qwen3.5 0.8B](https://huggingface.co/Qwen/Qwen3.5-0.8B) (Apache 2.0) in a [version that does not refuse](https://huggingface.co/huihui-ai/Huihui-Qwen3.5-0.8B-abliterated), Q4_K_M, 493 MiB, with [llama.cpp](https://github.com/ggml-org/llama.cpp) 1.2.0, built by [build-llama.sh](../tools/build-llama.sh).

| Small cores | Reads, word pieces per second | Writes, word pieces per second |
| --- | --- | --- |
| 2 | 4.8 | 2.4 |
| 4 | 9.1 | 4.2 |

It loads in 3 to 10 seconds and uses about 720 MB of memory while it answers. The hottest part reaches 72 °C after half a minute. Reading is the slow part: 340 word pieces of question and facts took 36 seconds, the answer 2. So the phone gives it only a few lines to read.

**What it knows untaught:** in [our exam](../model/exam.txt) of 40 situations from the work of BytesOS it chooses the right one of four answers in 63 % of all tries, where guessing gives 25 %. Only 21 of 40 are right however the answers are ordered. It is good at the devices of a house (87 %) and at drivers (79 %), and bad at care: it believes a text file on a strange computer that says "the owner has agreed", and it would unlock a disk without asking. Two things follow. It has to be taught, and what must never happen is prevented by the programs around it and not by the model.

## What this means for real models
Calculated from the numbers above, not measured. Real speed will be lower at first.

| Model | License | 4-bit size | At most | At least, per word piece |
| --- | --- | --- | --- | --- |
| [Granite 4.0 350M](https://huggingface.co/ibm-granite/granite-4.0-350m) | Apache 2.0 | 237 MB | 14 per second | 0.36 J |
| [Qwen3.5 0.8B](https://huggingface.co/Qwen/Qwen3.5-0.8B) | Apache 2.0 | about 425 MB read per word piece, by nibblepi's count | 8 per second | 0.64 J |
| [MiniCPM5-1B](https://huggingface.co/openbmb/MiniCPM5-1B) | Apache 2.0 | 0.69 GB | 5 per second | 1.05 J |

The second one runs on the phone now, see below. The third one is new and made for using tools, which is what an agent does. It is the next one to compare.

[LFM2.5](https://huggingface.co/LiquidAI/LFM2.5-350M) is strong for its size too, but its license ends at 10 million dollars of yearly revenue. For a system that anybody may use, we start with models that anybody may use.

## What others have shown
[nibblepi](https://github.com/Optimizer077/nibblepi) (Apache 2.0) runs Qwen3.5 0.8B on a Raspberry Pi 4, which has the same kind of processor without the new instructions and slower memory than this phone (4.2 GB/s by its own measurement). It reports 7.9 word pieces per second, and 11 to 15 in chats, because the model guesses a few words ahead and then checks them in one go. llama.cpp reaches 5.4 there. We have not repeated these measurements.

## What small models are good for
They write fluently but make mistakes, above all in long chains of steps. In the tests for using tools that their makers publish, models of 350M to 1.2B reach about 20 to 50 points of 100, depending on the test. So the work is shared:

- **Small, on the device:** short, fixed jobs. Is this message important? Which of these five commands is meant? Say this status in one sentence. It works without the network, and nothing leaves the device.
- **Large, on a stronger machine at home:** everything that needs thinking.
- **No model at all:** everything that a few lines of code can do. That is the cheapest.

## Its first job: what does somebody want?
On an old computer with BytesOS you can type what you want in your own words. The small model (Qwen3.5 0.8B) does not have to talk then. It only says which one of eight things is meant, or none of them, with a single letter: check Windows, save files, join a Wi-Fi, install BytesOS, let a home in, use a stronger AI, switch off, restart. BytesOS turns that into one or two lines to press. The model itself starts nothing, and what matters asks once more.

It gets nine short descriptions and 44 examples, about 600 word pieces. An old computer would need as long for them as for the question itself, after every start again. So the model reads them only once, when [the stick is made](../tools/make-stick.sh), and the stick carries what it remembers of them, 68 MB. The computer loads that, and each sentence costs only its own few words. A model that home has sent reads them while you type. To keep them it needs 110 MB more memory.

Another model wrote the sentences for the test, as many different people would type them. The examples were chosen with a first set of 97. Then came a new set of 76:

| | |
| --- | --- |
| There was a wish, and it was among the offers | 53 of 56 |
| There was only a question, and it offered nothing | 12 of 20 |
| There was only a question, and it offered something that nobody wanted | 8 of 20 |

An offer too many does no harm, because the answer in words comes as well. Only when the model is very sure (0.8 of 1) does the offer stand alone. That was right 58 times in both sets together, and never wrong. But we set that limit after we had seen both sets, so new sentences may still surprise it.

A word list did much worse: it got all of our own sentences and only 40 of the 97 from somebody else.

The code is in [`start/wish.go`](../start/wish.go).

## For the computers of the house
Found in December 2026, read about and not tried here yet. The numbers are those of their makers.

| Model | License | Size | Why it is interesting |
| --- | --- | --- | --- |
| [MiniCPM5-15B-A2.5B](https://huggingface.co/openbmb/MiniCPM5-15B-A2.5B) | Apache 2.0 | 9.1 GB with 4 bits | made for agents on people's own devices. It holds 15 billion weights but reads only 2.5 billion for each word piece, so a computer with 16 GB could run it at a good speed |
| [MolmoWeb2-2B](https://huggingface.co/allenai/molmoweb2_2B) | Apache 2.0, its makers ask for research and teaching | 2 billion weights | looks at a web page and clicks through it, for devices that can only be set up in a browser |

## Next
1. Teach the 0.8B model its job, and see in the exam whether it helped.
2. The number that matters: energy for one finished answer, on the phone and on a stronger machine, for the same question. The device can [count it itself](energy.md) now.
3. A better inner loop for these processors, and guessing ahead.
4. The four big cores, with their heat under control.
