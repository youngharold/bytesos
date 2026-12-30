# What an answer costs

The most AI work per watt is our first [goal](goals.md), so a device should say what its own AI takes. Below an answer of the model that runs on the device itself stands a line like this:

> This device took about 210 joules for it, as much as a 10-watt lamp in 21 seconds.

A joule is one watt for one second. The line counts from the question to the last word, and also the time in which the model is woken.

## Where the number comes from
| | What it counts | When it is used |
| --- | --- | --- |
| The battery | the whole device, with its screen: "This device took ..." | while nothing else supplies the device, and only when the battery says something new at least every five seconds. Some say the same number for a minute, and then it is not used |
| The counter in the processor | the processor and, where there is one, the counter of its memory: "The processor took ..." The screen, the disks and the power supply come on top | most Intel processors since 2011, and AMD since 2017. Linux calls it RAPL |

What the device needs while it does nothing is in the number as well. That is on purpose: it had to be on for the answer.

It reads once a second, notices when the counter begins anew, and rounds to two digits, because more would not be true. When the cable comes in the middle of an answer, the battery does not count any more, and the processor does if it can. **When neither knows, it says nothing.** That is so on a computer from before 2011 at the mains, when the device has slept in between, when a number cannot be right, and for less than ten joules. An AI at home or of a company does its work somewhere else, so there is no line for it.

## What was tested
The code is in [energy](../energy/energy.go). The tests play devices made of files: a processor whose counter begins anew, a laptop with two batteries, a phone that uses its battery with the cable in. **It has not been compared with a real meter at the wall yet, and it has not run on a real old computer.** That comparison comes first, before we write down any number about speed or energy.

## Next
- The same question to the phone, to an old computer and to a large machine at home, each with its energy, in one table.
- Energy per word for every model, so that a device can choose the one that is good enough and takes least.
