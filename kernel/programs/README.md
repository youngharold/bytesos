# Programs for the Bytes Kernel

A program is a text like the ones in this folder. [make.py](../core/make.py) turns it into the form the kernel reads, the kernel checks that form and translates it into machine code. The same file runs on the phone and on the computer.

| File | What it does |
| --- | --- |
| [button.txt](button.txt) | draws a button, hears of fingers in its window, tells program 1 when it is pressed |
| [counter.txt](counter.txt) | program 1: writes down how often. It has no window |
| [sums.txt](sums.txt) | 10 million rounds of work, to compare with the same in C |
| [network.txt](network.txt) | the driver of the network card of a virtual computer. Its only right is this card |
| [talk.txt](talk.txt) | speaks through that card: gives itself an address, says who has it, answers an echo ("ping"), receives a file in pieces |
| bad-*.txt without "card" | nine harmful ones. Eight must be refused or stopped. The ninth runs for ever, and the others must not notice |
| bad-card-*.txt | eleven bad drivers. Nine want the card to reach what is not theirs, two fall again and again. All must be stopped |

## Write one
```
right words 100            ; what it wants to be allowed: 100 letters in the log
text hello "Hello"         ; constants begin at address 0
memory 4096                ; bytes it needs, constants included

        r1 = 3
again:  r1 = r1 - 1
        r2 = 0
        if r1 != r2 go again
        r0 = hello         ; where the text is
        r1 = hello.length
        ask words write
        end
```
`python3 ../core/make.py hello.txt hello.program` says in which line something is wrong. The full list of what can be written stands at the top of make.py.

- There are 12 registers, `r0` to `r11`, with 64 bits each. All begin as zero.
- `if` compares two registers, never a register and a number. `<` has no sign, `s<` has one.
- An address is the lower half of a register plus a number. Every program gets 262144 bytes of memory, whatever it says it needs. Outside of them it is stopped.
- Dividing by zero gives zero.
- `call` and `back` work as usual. The way back is kept where the program cannot reach it, and too many calls inside each other stop it. The phone has room for 1,024, the computer for more, so stay below 1,000.
- What is not a right of the program cannot be written down: `ask` names a right by its place in the program's own list.

## Ask for something
Registers 0 to 2 go in, register 0 comes back. `card` is only for drivers.

| Ask | In | Back |
| --- | --- | --- |
| `words write` | address, length | |
| `time now` | | microseconds since the start |
| `time rest` | microseconds | |
| `window fill` | x and y, width and height, color. The second number of a pair is in the upper half | |
| `window show` | | |
| `mail wait` | address for 32 bytes, microseconds to wait or -1 for ever | 1 = there is a message |
| `post send` | address of 32 bytes | 1 = sent, 0 = the box of the other is full |
| `net send` | address, length | 1 = it is on its way, 0 = no room |
| `net wait` | address for 1520 bytes, microseconds to wait or -1 for ever | the length of a packet that came, 0 = none |
| `card look` | register, 1, 2 or 4 bytes | what is in it. From 0x1000 on: the registers of this kind of card |
| `card set` | register, bytes, value | |
| `card ring` | 0 = for receiving, 1 = for sending; where in the own memory, a multiple of 2048 | the card has 32 buffers of 2048 bytes there, after one more where it writes which it is done with |
| `card offer` | 0 or 1, number of the buffer, length | from now on the card may use it |
| `card call` | 0 or 1 | tells the card that something is on offer |
| `card wait` | 1 = also when there is a packet to send, microseconds | 1 = something happened, 0 = the time is over |
| `card up` | address, length | hands a packet on to the program with `net`. 0 = no room. The first one is the address of the card, 6 bytes |
| `card down` | address for 1520 bytes | the length of a packet to send, 0 = none |

A message is eight numbers of 4 bytes. The first says what it is: 1 a finger came, 2 it moved, 3 it went, 16 + n it is from program n. When a finger comes or moves, x and y follow, counted from the corner of the window.

There is no way yet to load a program while the kernel runs. The first ones are part of its image, [files.S](../core/files.S) lists them, and [first.c](../core/first.c) says what each is allowed.
