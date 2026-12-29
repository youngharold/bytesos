# The core: checked programs

This part of the kernel knows no machine. It is the same on a [Nexus 6P](../nexus-6p/README.md) and on an [ordinary computer](../computer/README.md), and it runs the same program files on both.

| | |
| --- | --- |
| [program.h](program.h) | the form of a program: a head, the rights it asks for, constants, steps of 8 bytes. 12 registers, 41 kinds of steps, 256 KB of memory at most |
| [check.c](check.c) | one pass over the program, nothing is run. Says at which step it is wrong, and why |
| [translate-arm64.c](translate-arm64.c), [translate-x86-64.c](translate-x86-64.c) | checked steps become the machine code of this processor |
| [run.c](run.c) | programs in turn, their rights, time and messages. Everything a program asks for is checked again here |
| [card.c](card.c) | a network card and the program that drives it: which registers it may use, and every address that the card gets |
| [first.c](first.c) | the first programs and what they are allowed |
| [machine.h](machine.h) | the short list of things each machine does in its own way |
| [make.py](make.py) | turns the readable form of a program, see [programs](../programs), into the one the kernel reads |

It is written in C, with the compilers that everybody has. The lowest layers are in the processor's own instructions. A language that rules out most memory mistakes is planned for this part.

## Two walls around a program
1. **The check and the translation.** A program cannot name an address outside its own 8 GB, because every address is made from the beginning of its memory and 32 bits. It cannot jump into the middle of a step. It cannot reach the stack. It can only name rights that stand in its own list.
2. **The processor.** The program runs at the level for programs. On its map only its own memory, code and stack are open to it. This wall is meant for the day the first one has a hole, so we test it alone: a test puts 27 pieces of code for the phone (so far only the virtual one) and 32 for the computer behind the check, each does one forbidden thing. The processor must stop it, or the kernel when it asks for something.

What the second wall does not cover: the kernel is on the map of every program, closed to it. Older Intel processors leak what is on a closed page (Meltdown). There, only the first wall stands.

A program gets its turn for 10 ms at most, then the next one. The kernel itself is never interrupted in its work, so what it does for a program comes on top. The longest is the log on a computer: 4,000 letters through the serial port take a third of a second.

## Rights
A program asks for its rights in its head. The kernel compares them with what the owner allows, and each right that is given is given once. A program that asks for more is not started.

| Right | Allows |
| --- | --- |
| `words N` | N letters in the log in its whole life. Each line counts for 20 more, so it cannot fill the log with empty lines |
| `time` | look at the clock, rest |
| `window W H` | that many dots of the screen. Where they are the program does not know |
| `mail` | receive messages, from the screen if it has a window, and from others |
| `post N` | send messages to program N. The kernel writes on each who sent it, so nobody can pretend to be the screen |
| `card N` | drive network card N: most of its registers, its signal, and buffers that it shares with the card. Only one program at a time |
| `net` | send and receive packets, through whoever drives the card |

## A driver is a program
The driver of the network card, [network.txt](../programs/network.txt), has one right, `card`. So far it drives the card that virtual computers have ("virtio"), and only the [ordinary computer](../computer/README.md) looks for one.

1. **A card writes into the memory by itself**, and an old computer has nothing that holds it back. So the driver never tells the card an address. It says where in its own memory the buffers shall be, the kernel looks whether that is inside, and tells the card. The table with the addresses and the list of what the card may use lie in the memory of the kernel, where the driver cannot reach them. A card can do no harm that its driver could not do as well.
2. **Every buffer keeps its place.** The driver only says which one is on offer, and how long it is. So the card can never see the address of one buffer with the length of another, whatever the two do at the same time.
3. **Of the registers** the driver can write three that choose what the card shall be able to do, and its state. All others hold an address, or say where the signal goes. What a card can do more than the least is refused, unless we know that it leaves the way it reads the memory as it is.
4. **When the driver ends**, for whatever reason, the card first loses the right to reach the memory, then it is told to forget everything. Only then can the memory of the driver be used again.
5. **Packets go by the kernel**, 16 at most in each direction. What finds no room is dropped, as on every network. They outlive the driver.
6. **A driver that is stopped starts again**, with empty memory and a card that has forgotten everything. It keeps nothing that would be missed: what it had in its hands is lost, like a packet that is lost on the way, and who speaks through it asks again. Between two starts lie at least 10 ms. If it falls without having carried a packet, it waits 1 ms, then 2, 4 and so on, and after ten times it stays off. What it has carried it says itself, so 300 falls in an hour are the end as well. A driver that ends by itself is not started again: it has seen that this card is not for it.

## Tests
`./test.sh` makes 20,000 random programs per processor and runs each in two ways, translated and step by step with a slow and simple reader. Both must end the same. Then it damages programs at random places: each must be refused, or stay inside its own memory. The longest run so far, on the ARM side: 200,000 programs with the same result both ways, 200,000 damaged ones of which 159,904 were refused and 40,096 ran and stayed inside.

At the same time [test-run.c](test-run.c) plays a machine and asks for everything a program could ask for: more rights than given, the same right twice, windows at 30,000 odd places, empty lines without end, a full box while a finger comes and goes. To test the test we put five old mistakes back into run.c, one at a time. It found four. For the fifth, a message to a program that had just had its turn, it got one more check. All of it takes about 9 seconds.

A second play has an imagined card, which is nothing but memory, and a driver that asks for anything, mostly things that could be right. After each question we look at what a card would read there. In 20,000 lives of that driver every address lay in its own memory. Here, too, we put twelve mistakes into the code to test the test, one at a time: a buffer too many, a buffer too long, a card that is still awake when its driver is gone. It found all twelve. A card that does not forget what it was told is played as well: nobody gets it any more, and it no longer reaches the memory.

What it cannot test: a real interrupt between two instructions of one step. There was such a mistake, a reviewer found it: the result of a comparison was lost. Therefore `STRESS=1` for both machines gives programs only 50 microseconds at a time and compares the result of 10 million rounds with the same in C.
