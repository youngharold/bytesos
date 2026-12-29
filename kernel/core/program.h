// SPDX-License-Identifier: GPL-2.0-only
// A program as the kernel gets it, and what the kernel makes of it. This part knows no
// machine: it is the same on a phone and on a computer.
//
// The form: a head, the rights the program asks for, its constants, its steps. Numbers are
// stored with the smallest byte first. A step is always 8 bytes: what, a, b, c, and a number.
#pragma once
typedef unsigned char u8;
typedef unsigned short u16;
typedef unsigned int u32;
typedef unsigned long u64;
typedef int s32;

#define SIGN        0x31505942          // "BYP1"
#define REGISTERS   12                  // each has 64 bits, all begin as zero
#define MOST_STEPS  8192
#define MOST_RIGHTS 16
#define MOST_MEMORY 0x40000             // 256 KB, addresses begin at 0

struct head { u32 sign, rights, constants, steps, memory, spare; };     // constants, memory: bytes
struct right { u32 kind, a, b, c; };
struct step { u8 what, a, b, c; s32 k; };

// Rights. A program can only name what stands in its own list, by its place in it.
enum kind {
        WORDS = 1,      // a: how many letters it may write in its life
        TIME,           // look at the clock, rest
        WINDOW,         // a x b dots of the screen. Where they are the program does not know
        MAIL,           // get messages: from the screen if it has a window, and from others
        POST,           // a: the number of the only program it may send messages to
        CARD,           // drive the network card a. Never where the card reads and writes: that says the kernel
        NET,            // packets, through whoever drives the card
        KINDS
};
// What can be asked for with a right. Registers 0 to 3 go in, register 0 comes back
enum { WORDS_WRITE = 0,                  // 0 address, 1 length
       TIME_NOW = 0, TIME_REST,         // microseconds since the start; 0 how many
       WINDOW_FILL = 0, WINDOW_SHOW,    // 0 x | y << 32, 1 width | height << 32, 2 color
       MAIL_WAIT = 0,                   // 0 address for 32 bytes, 1 microseconds, below 0 = for ever. 1 = got one
       POST_SEND = 0,                   // 0 address of 32 bytes. 1 = sent, 0 = the box is full
       CARD_LOOK = 0, CARD_SET,         // 0 register, 1 how many bytes, 2 value. From 0x1000 on: the card's own ones
       CARD_RING,                       // 0 which: 0 receives, 1 sends. 1 where in its memory: RING_ROOM bytes
       CARD_OFFER,                      // 0 which ring, 1 buffer, 2 length: now the card may use it
       CARD_CALL,                       // 0 which ring: there is something on offer
       CARD_WAIT,                       // 0 also for a packet to send? 1 microseconds, below 0 = for ever. 1 = something came
       CARD_UP,                         // 0 address, 1 length: a packet that came. 1 = handed on, 0 = there was no room
       CARD_DOWN,                       // 0 address for PACKET bytes: a packet to send. Its length, 0 = there is none
       NET_SEND = 0,                    // 0 address, 1 length. 1 = it is on its way, 0 = there was no room
       NET_WAIT };                      // 0 address for PACKET bytes, 1 microseconds, below 0 = for ever. Its length

#define PACKET    1520                  // a packet has at most 1514 bytes, the least one 14
#define BUFFER    2048
#define BUFFERS   32                    // of a ring
#define RING_ROOM ((BUFFERS + 1) * BUFFER)

enum what {
        END, SET, HIGH, COPY,                                   // a = k; upper half of a = k; a = b
        ADD, SUB, MUL, DIV, REST, AND, OR, XOR, SHL, SHR, SAR,  // a = b ? c, without a sign. x / 0 = 0
        ADDK, MULK, ANDK, ORK, XORK, SHLK, SHRK, SARK,          // a = b ? k
        LOAD1, LOAD2, LOAD4, LOAD8,                             // a = memory at the lower half of b, plus k
        STORE1, STORE2, STORE4, STORE8,                         // memory there = a
        GO, IF_EQ, IF_NE, IF_LO, IF_LS, IF_LT, IF_LE,           // to step k, if a ? b. LT and LE with a sign
        CALL, BACK,                                             // to step k and back. The way back is out of reach
        ASK,                                                    // right b, question c
        WHATS
};

// check: 0 if the program can do nothing that it has no right to. Otherwise a reason in
// words, and `where` is the step that is wrong. One pass, nothing is run
const char *check(const void *program, u32 bytes, u32 *where);

// translate: a checked program becomes the code of this machine. Returns how many bytes,
// 0 = no room. `at` is room for the place of each step, `steps + 1` numbers. The code begins with
// an END, where the program comes back to, and then with its first step
u32 translate(const struct head *program, void *code, u32 room, u32 *at);

static inline const struct right *rights_of(const struct head *h) { return (const struct right *)(h + 1); }
static inline const u8 *constants_of(const struct head *h) { return (const u8 *)(rights_of(h) + h->rights); }
static inline const struct step *steps_of(const struct head *h) { return (const struct step *)(constants_of(h) + h->constants); }
