// SPDX-License-Identifier: GPL-2.0-only
// The supplies belong to another processor (the "RPM"). One asks it with messages in a piece
// of memory that both can see. Exactly two messages exist here, both complete and constant:
// the supply of the touch chip on, at the only value it may have on this phone, and off
// again. There is no function that takes a number or a voltage, on purpose.
//
// The value is from the maker's file for this board, d_vn2/huawei-tp.dtsi, regulator-l22:
// both the least and the most are 3100000 microvolts.
#include "kernel.h"

#define WORD(a, b, c, d) ((u32)(a) | (u32)(b) << 8 | (u32)(c) << 16 | (u32)(d) << 24)
static const u32 wish_on[] = {
        WORD('r', 'e', 'q', 0), 44,             // a wish, so many bytes follow
        1, 0, WORD('l', 'd', 'o', 'a'), 22, 24, // its number, for now, supply 22, so many bytes follow
        WORD('s', 'w', 'e', 'n'), 4, 1,         // switched on
        WORD('u', 'v', 0, 0), 4, 3100000,       // microvolts
};
static const u32 wish_off[] = {
        WORD('r', 'e', 'q', 0), 32,
        2, 0, WORD('l', 'd', 'o', 'a'), 22, 12,
        WORD('s', 'w', 'e', 'n'), 4, 0,
};

// The mailbox: two rings, one for each direction, and what each side says about itself
struct side { u32 state, here[3], ring, wrote, took, changed, quiet, tail, head; };
enum { CLOSED, OPENING, OPENED };
static volatile struct side *ours, *its;
static volatile u32 *out, *in;
static u32 size;                                // bytes in a ring

#define SHARED  0x06a00000                      // the memory that all processors share, 2 MB
#define RAM     0xfc428000                      // the memory of the other processor, 16 KB
#define TABLE   (SHARED + 0xd0)                 // what lies where: 512 times there?, offset, size, which memory
#define SIGNAL  register_of(0xf900d008)         // bit 0 calls it

static u32 item(u32 n, u32 *bytes)              // the address of a shared thing, 0 = not where we may write
{
        volatile u32 *e = (volatile u32 *)(u64)(TABLE + n * 16);
        u32 there = e[0], at = e[1], many = e[2], memory = e[3] & ~3;
        *bytes = many;
        if (!there || memory != RAM || at >= 0x4000 || many > 0x4000 - at || (at & 3))
                return 0;
        return RAM + at;
}

static int find(void)                           // the mailbox called "rpm_requests"
{
        static const u32 name[] = { WORD('r', 'p', 'm', '_'), WORD('r', 'e', 'q', 'u'), WORD('e', 's', 't', 's') };
        volatile u32 *table = (volatile u32 *)(u64)(TABLE + 13 * 16);
        u32 at = table[1], bytes, a, b;
        if (!table[0] || (table[3] & ~3) || at > 0x200000 - 64 * 32)
                return -1;
        for (u32 i = 0; i < 64; i++) {
                volatile u32 *e = (volatile u32 *)(u64)(SHARED + at + i * 32);
                if (e[0] != name[0] || e[1] != name[1] || e[2] != name[2] || (e[6] & 0xff) != 15 || !e[7] || e[5] > 63)
                        continue;
                a = item(14 + e[5], &bytes);
                b = item(338 + e[5], &size);
                size /= 2;
                if (!a || bytes != 2 * sizeof(struct side) || !b || size < 256 || (size & (size - 1)))
                        return -1;
                ours = (volatile struct side *)(u64)a;
                its = ours + 1;
                out = (volatile u32 *)(u64)b;
                in = out + size / 4;
                return 0;
        }
        return -1;
}

static void call(void) { arrived(); SIGNAL = 1; arrived(); }

static void we_are(u32 state)
{
        for (u32 i = 0; i < 3; i++)
                ours->here[i] = state == OPENED;
        ours->state = state;
        ours->changed = 1;
        call();
}

static int it_is(u32 least)                     // wait until the other side is as far, one second at most
{
        for (u64 end = now() + TICKS; now() < end; rest(now() + TICKS / 2000))
                if (its->state == OPENED || (its->state == OPENING && least == OPENING))
                        return 1;
        return 0;
}

static int open(void)
{
        static int done;
        if (done)
                return 0;
        ours->state = CLOSED;
        for (u32 i = 0; i < 3; i++)
                ours->here[i] = 0;
        ours->ring = ours->wrote = ours->took = 0;
        ours->changed = ours->quiet = 1;
        ours->head = its->tail = 0;
        call();
        we_are(OPENING);
        if (!it_is(OPENING))
                return -1;
        we_are(OPENED);
        if (!it_is(OPENED))
                return -1;
        done = 1;
        return 0;
}

static u32 next(void)                           // the next word from the other side
{
        u32 t = its->tail & (size - 1), w = in[t / 4];
        its->tail = (t + 4) & (size - 1);
        return w;
}

static int send_order(const u32 *what, u32 bytes)       // one of the two above, there is nothing else. 0 = it is done
{
        u32 h = ours->head & (size - 1), answer[16], n;
        ours->took = 0;
        for (u32 i = 0; i < 5 + bytes / 4; i++, h = (h + 4) & (size - 1))
                out[h / 4] = i == 0 ? bytes : i < 5 ? 0 : what[i - 5];
        arrived();
        ours->head = h;
        ours->wrote = 1;
        call();
        for (u64 end = now() + TICKS; now() < end; rest(now() + TICKS / 2000)) {
                if (((its->head - its->tail) & (size - 1)) < 20)
                        continue;
                its->wrote = 0;
                n = next();
                for (u32 i = 0; i < 4; i++)
                        next();
                if (n > sizeof answer || (n & 3))
                        return -1;
                while (((its->head - its->tail) & (size - 1)) < n)
                        if (now() >= end)
                                return -1;
                print("it answers  ");
                for (u32 i = 0; i < n / 4; i++) {
                        answer[i] = next();
                        print(" "); hex(answer[i]);
                }
                line();
                its->took = 1;
                if (!its->quiet)
                        call();
                // "req", length, "msg#", 4, the number of our wish. A complaint would be longer: "err", ...
                return n == 20 && answer[0] == what[0] && answer[1] == 12 && answer[2] == WORD('m', 's', 'g', '#') && answer[4] == what[2] ? 0 : -1;
        }
        return -1;
}

static void write_down(const char *name, const u32 *what, u32 bytes)
{
        print(name);
        for (u32 i = 0; i < bytes / 4; i++) {
                print(" "); hex(what[i]);
        }
        line();
}

// The supply of the touch chip, on. 0 = it is on
int touch_supply_on(void)
{
        write_down("to switch on ", wish_on, sizeof wish_on);
        write_down("to switch off", wish_off, sizeof wish_off);
        if (find()) {
                print("no mailbox to the processor of the supplies\n");
                return -1;
        }
        print("mailbox      "); hex((u64)ours); print(" "); hex((u64)out); print(" "); hex(size);
        print(" we "); hex(ours->state); print(" it "); hex(its->state); line();
#ifdef ORDER
        if (open()) {
                print("it does not open its side: "); hex(its->state); line();
                return -1;
        }
        int no = send_order(wish_on, sizeof wish_on);
        for (u64 end = now() + TICKS / 200; now() < end;)       // 5 ms, as long as the normal system waits
                rest(end);
        if (!no && supply(22))
                return 0;
        print("it did not do it\n");
        touch_supply_off();                     // whatever it did, it ends here
        return -1;
#else
        (void)open; (void)send_order;
        print("nothing was sent\n");
        return -1;
#endif
}

void touch_supply_off(void)
{
#ifdef ORDER
        print(!open() && !send_order(wish_off, sizeof wish_off) && !supply(22) ? "supply 22 is off again\n" : "SUPPLY 22 COULD NOT BE SWITCHED OFF\n");
#endif
}
