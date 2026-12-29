// SPDX-License-Identifier: GPL-2.0-only
// A network card and the one program that drives it. The program decides what the card does.
// Every address that the card gets is written here, and it always lies in the memory of that
// program. A card reads and writes the memory by itself and no map holds it back, so this is
// the wall: a card can harm nobody but its own driver.
//
// The card is the one of virtual computers ("virtio", version 1.2 of its specification at
// OASIS). It reads where its buffers are from a table, and which of them it may use from a
// list. Both lie here, where the program cannot reach them. Each buffer has its place from
// the beginning, so there is never a moment when an old length stands next to a new address.
#include "machine.h"

struct entry { u64 at; u32 length; u16 how, next; };            // one buffer, as the card reads it
static struct ring {
        struct entry table[BUFFERS];
        struct { u16 how; volatile u16 count; u16 which[BUFFERS], spare; } list;
        volatile u16 *call;                     // written to, the card looks into the list. 0 = there is no such ring
} rings[2] __attribute__((aligned(16)));        // 0: what the card receives, 1: what it sends

static struct card card;                        // what the machine has found
static u32 driver, broken, half, called;        // driver: the program that drives it, plus 1. 0 = nobody
static struct pipe {
        u32 put, taken;
        struct { u32 length; u8 bytes[PACKET]; } packet[PACKETS];
} up, down;                                     // to the program that has NET, and from there. They outlive the driver
static u32 lost, carried;

enum { WHICH_OF_ITS = 0, WHICH_OF_OURS = 8, OURS = 12, NEWS = 16, STATE = 20, RING = 22, SIZE = 24, SIGNAL = 26,       // registers
       ON = 28, CALL_AT = 30, TABLE = 32, LIST = 40, BACK_LIST = 48, FIRST_ADDRESS = TABLE };

static volatile u8 *at(u32 reg) { return card.part[0] + reg; }
static volatile u16 *at2(u32 reg) { return (volatile u16 *)at(reg); }
static volatile u32 *at4(u32 reg) { return (volatile u32 *)at(reg); }
static void in_order(void) { __atomic_thread_fence(__ATOMIC_SEQ_CST); }        // the card sees the one before the other

void card_found(const struct card *c) { card = *c; }
int card_there(void) { return card.part[0] && !broken; }
u32 card_carried(void) { return carried; }
u32 card_lost(void) { return lost; }

static int still(void)                          // the card forgets everything. 0 = it does not obey
{
        rings[0].call = rings[1].call = 0;
        half = 2;
        *at(STATE) = 0;
        for (u64 end = now_us() + 100000; *at(STATE);)
                if (now_us() > end)
                        return 0;
        return 1;
}

// card_off: from here on the card touches no memory any more. First it loses the right to,
// which the machine takes from it whether it obeys or not. Before that nobody else may get
// the memory of its driver
void card_off(u32 n)
{
        if (driver != n + 1)
                return;
        card.may_reach(0);
        if (!still()) {
                broken = 1;
                print("the card does not stop, nobody gets it any more\n");
        }
        driver = called = 0;
}

const char *card_on(u32 n)                      // program n drives it from now on
{
        if (!card_there())
                return "there is no such card";
        if (driver)
                return "another program drives this card";
        driver = n + 1;
        card.may_reach(0);
        if (!still()) {
                card_off(n);
                return "the card does not stop";
        }
        card.may_reach(1);
        carried = 0;
        return 0;
}

void card_called(void) { called = 1; }          // its signal

static const char *look(u64 *r)
{
        u32 part = r[0] >> 12, reg = r[0] & 0xfff, bytes = r[1];
        if (r[0] >> 13 || (r[1] != 1 && r[1] != 2 && r[1] != 4) || reg % bytes || reg + bytes > (part ? card.length[1] : FIRST_ADDRESS))
                return "it may not read this register";
        volatile u8 *a = card.part[part] + reg;
        r[0] = bytes == 1 ? *a : bytes == 2 ? *(volatile u16 *)a : *(volatile u32 *)a;
        return 0;
}

// set: four registers. All others hold an address, choose a ring or say where the signal goes.
// Of what a card can do more than the least, only these are known to leave the way it reads
// the memory as it is: it has an address of its own, it tells whether the cable is in, and
// it follows version 1 of the specification
static const char *set(u64 *r)
{
        static const u32 known[2] = { 1 << 5 | 1 << 16, 1 << 0 };
        if (r[0] == STATE && r[1] == 1) {
                if (!(r[2] & 255))
                        return still() ? 0 : "the card does not stop";
                *at(STATE) = r[2];
                return 0;
        }
        if ((r[0] != WHICH_OF_ITS && r[0] != WHICH_OF_OURS && r[0] != OURS) || r[1] != 4)
                return "only the kernel writes this register";
        if (r[0] == WHICH_OF_OURS)
                half = r[2] < 2 ? r[2] : 2;
        if (r[0] == OURS && (half == 2 || (u32)r[2] & ~known[half]))
                return "nobody knows what the card would do with the memory then";
        *at4(r[0]) = r[2];
        return 0;
}

// ring: the buffers of one ring get their places in the memory of the program: first a page
// of 2 KB where the card writes what it is done with, then the buffers
static const char *ring(u32 n, u64 which, u64 place)
{
        if (which > 1 || rings[which].call)
                return "there is no such ring, or it has it already";
        if (place % BUFFER || place > MOST_MEMORY - RING_ROOM)
                return "the card would reach outside of its memory";
        struct ring *q = &rings[which];
        u8 *begin = room_memory(n) + place;
        for (u32 i = 0; i < BUFFER; i++)
                begin[i] = 0;
        for (u32 i = 0; i < BUFFERS; i++)       // 2: the card writes. Never 1 or 4, they would lead it to further entries
                q->table[i] = (struct entry){ (u64)begin + (i + 1) * BUFFER, 0, which ? 0 : 2, 0 };
        q->list.how = q->list.count = 0;
        *at2(RING) = which;
        if (*at2(SIZE) < BUFFERS)
                return "the card has too few places";
        *at2(SIZE) = BUFFERS;
        *at2(SIGNAL) = *at2(NEWS) = 0;          // both call us the same way. NEWS: its state has changed
        if (*at2(SIZE) != BUFFERS || *at2(SIGNAL) || *at2(NEWS))
                return "the card does not do what it is told";
        u64 call = (u64)*at2(CALL_AT) * card.step;
        if (call + 2 > card.length[2])
                return "the card describes itself wrongly";
        const u64 where[3] = { (u64)q->table, (u64)&q->list, (u64)begin };
        for (u32 i = 0; i < 3; i++) {
                *at4(TABLE + 8 * i) = where[i];
                *at4(TABLE + 8 * i + 4) = where[i] >> 32;
        }
        q->call = (volatile u16 *)(card.part[2] + call);
        in_order();
        *at2(ON) = 1;
        return 0;
}

static const char *offer(u64 which, u64 buffer, u64 length)
{
        if (which > 1 || !rings[which].call)
                return "there is no such ring";
        if (buffer >= BUFFERS || !length || length > BUFFER)
                return "there is no such buffer";
#ifdef SICK                                     // for tests: every 500th packet is cut, and the card says that it cannot go on
        static u32 sent;
        if (which && ++sent % 500 == 0)
                length = 5;
#endif
        struct ring *q = &rings[which];
        q->table[buffer].length = length;
        q->list.which[q->list.count % BUFFERS] = buffer;
        in_order();
        q->list.count++;
        return 0;
}

static u32 put(struct pipe *p, const u8 *from, u32 length)
{
        if (p->put - p->taken == PACKETS)
                return 0;
        memcpy(p->packet[p->put % PACKETS].bytes, from, length);
        p->packet[p->put++ % PACKETS].length = length;
        return 1;
}

static u32 take(struct pipe *p, u8 *to)
{
        if (p->put == p->taken)
                return 0;
        u32 length = p->packet[p->taken % PACKETS].length;
        memcpy(to, p->packet[p->taken++ % PACKETS].bytes, length);
        return length;
}

static int inside(u64 address, u64 length) { return length <= MOST_MEMORY && address <= MOST_MEMORY - length; }

int card_calls(const struct program *p)         // is there something for it, if it waits?
{
        return p->waits == NET ? up.put != up.taken : called || (p->place && down.put != down.taken);
}

u64 card_hand_over(struct program *p, u32 n)    // the answer for a program that waits. 0 = not yet
{
        if (!card_calls(p))
                return 0;
        if (p->waits == NET)
                return take(&up, room_memory(n) + p->place);
        called = 0;
        return 1;
}

const char *card_answer(struct program *p, u32 n, u32 word)     // a question with one of the two rights
{
        u64 *r = p->frame.r;
        const char *no = 0;
        switch (word) {
        case CARD << 8 | CARD_LOOK:
                return look(r);
        case CARD << 8 | CARD_SET:
                no = set(r);
                r[0] = 0;
                return no;
        case CARD << 8 | CARD_RING:
                no = ring(n, r[0], r[1]);
                r[0] = 0;
                return no;
        case CARD << 8 | CARD_OFFER:
                no = offer(r[0], r[1], r[2]);
                r[0] = 0;
                return no;
        case CARD << 8 | CARD_CALL:
                if (r[0] > 1 || !rings[r[0]].call)
                        return "there is no such ring";
                in_order();
                *rings[r[0]].call = r[0];
                r[0] = 0;
                return 0;
        case CARD << 8 | CARD_UP:
        case NET << 8 | NET_SEND:
                if (!inside(r[0], r[1]) || !r[1] || r[1] > PACKET)
                        return "this packet is not in its memory";
                u32 good = put(word >> 8 == CARD ? &up : &down, room_memory(n) + r[0], r[1]);
                lost += !good;
                carried += good && word >> 8 == CARD && r[1] >= 14;     // the address of the card does not count
                r[0] = good;
                return 0;
        case CARD << 8 | CARD_DOWN:
                if (!inside(r[0], PACKET))
                        return "this place is not in its memory";
                r[0] = take(&down, room_memory(n) + r[0]);
                return 0;
        case CARD << 8 | CARD_WAIT:
        case NET << 8 | NET_WAIT:
                if (word >> 8 == NET && !inside(r[0], PACKET))
                        return "this place is not in its memory";
                p->waits = word >> 8;
                p->place = r[0];
                u64 got = card_hand_over(p, n);
                p->until = (long)r[1] < 0 || r[1] >= 1UL << 40 ? ~0UL : now_us() + r[1];
                r[0] = got;
                if (!got)
                        p->state = WAITING;
                return 0;
        }
        return "the right does not cover this";
}
