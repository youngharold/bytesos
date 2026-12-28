// SPDX-License-Identifier: GPL-2.0-only
// Time and sleep. Nothing ticks here: a core that has nothing to do sets its alarm, if
// there is one to set, and goes off. The kernel itself is never interrupted in its work,
// it lets interrupts in only while it rests.
#include "kernel.h"

#define GIC(n)     register_of(0xf9000000 + (n))        // who gets which interrupt
#define MINE(n)    register_of(0xf9002000 + (n))        // the side of this core
#define FRAMES     0xf9020000                           // seven alarms, one of them for each core
#define FIRST      41                                   // the interrupt of the first alarm
#define POWER(n)   (0xf9089000 + (n) * 0x10000)         // the controller that switches a core
#define BUS(n)     register_of(0xf908b060 + (n) * 0x10000)      // what it agrees with the others first
#define HANDOVER   register_of(0xfd484380)              // the firmware counts the cores under this lock
#define WORTH_IT   (TICKS / 1000 * 3)                   // for less than 3 ms a core is not switched off

static const u32 alarms[CORES] = { 0xf9021000, 0xf9023000, 0xf9024000, 0xf9025000 };
volatile u32 how;
u32 heard;                                      // the last interrupt, not counting alarms and calls
struct counts counts[CORES];

// Steps of the power controller: stop the clock and go on; switch off and come back
static const u8 steps[] = {
        0x03, 0x2f, 0x0b, 0x0f,
        0x00, 0x40, 0x30, 0x50, 0x2b, 0xc0, 0x14, 0x3b, 0x24, 0x3b, 0x80, 0xe2, 0xa0, 0x92, 0x1b,
        0x50, 0x03, 0x2f, 0x0b, 0x50, 0x2b, 0x92, 0x1b, 0xe2, 0x1b, 0xa0, 0x80, 0x24, 0x3b, 0x14,
        0x3b, 0xc0, 0x50, 0x00, 0x40, 0x30, 0x0f, 0, 0, 0,
};
#define STOP_CLOCK 0x9                                  // the first step, and "on"
#define SWITCH_OFF (0x9 | 4 << 4 | 1 << 16)

static void plan(u32 n, u32 first, u32 bus)
{
        register_of(POWER(n) + 0x30) = first;
        BUS(n) = bus;
        (void)register_of(POWER(n) + 0x30);
        (void)BUS(n);
        arrived();
}

static void interrupts_mine(void)
{
        GIC(0x180) = 0xffff0000;                        // only calls from other cores
        GIC(0x100) = 0x0000ffff;
        MINE(4) = 0xf0;
        MINE(0) = 1;
}

void core_time_on(void)
{
        u32 n = me();
        interrupts_mine();
        register_of(POWER(n) + 0x08) = 1;
        register_of(POWER(n) + 0x34) = 0x3c100c00;      // how long the switches need
        for (u32 i = 0; i < sizeof steps; i += 4)
                register_of(POWER(n) + 0x400 + i) = steps[i] | steps[i + 1] << 8 | steps[i + 2] << 16 | (u32)steps[i + 3] << 24;
        plan(n, STOP_CLOCK, 2);
}

static void to_core(u32 id, u32 n)              // an interrupt goes to core n
{
        u32 shift = id % 4 * 8;
        GIC(0x800 + id / 4 * 4) = (GIC(0x800 + id / 4 * 4) & ~(0xff << shift)) | 1 << n << shift;
        GIC(0x400 + id / 4 * 4) = (GIC(0x400 + id / 4 * 4) & ~(0xff << shift)) | 0xa0 << shift;
        GIC(0x100 + id / 32 * 4) = 1 << id % 32;
        arrived();
}

void listen(u32 id) { to_core(id, me()); }

void time_on(void)
{
        GIC(0) = 0;
        for (u32 i = 4; i < 0x40; i += 4) {             // the start program is gone, nobody waits for these
                GIC(0x180 + i) = ~0;
                GIC(0x280 + i) = ~0;
        }
        for (u32 n = 0; n < CORES; n++) {
                register_of(FRAMES + 0x40 + 4 * n) = 0x3f;
                register_of(alarms[n] + 0x2c) = 0;
                to_core(FIRST + n, n);
        }
        GIC(0) = 1;
        arrived();

        // where a core goes on after it was off: like the start address, see cores.S
        static u32 more[16] __attribute__((aligned(64)));
        more[0] = 1; more[1] = ~0U; more[2] = 5;
        asm volatile("dc civac, %0; dsb sy" :: "r"(more) : "memory");
        register u64 x0 asm("x0") = 0x02000111, x1 asm("x1") = 6, x2 asm("x2") = (u64)awake;
        register u64 x3 asm("x3") = 0xf, x4 asm("x4") = 1, x5 asm("x5") = (u64)more, x6 asm("x6") = 0;
        asm volatile("smc #0; mov x18, #0" : "+r"(x0), "+r"(x1), "+r"(x2), "+r"(x3), "+r"(x4), "+r"(x5), "+r"(x6)
                     :: "x7", "x8", "x9", "x10", "x11", "x12", "x13", "x14", "x15", "x16", "x17", "memory");
        u32 answer = x0;
        print("the way back "); hex(answer); line();
        how = answer ? CLOCK_OFF : SWITCHED_OFF;
}

void interrupt(void)
{
        u32 word = MINE(0xc), id = word & 1023;
        if (id >= 1020)
                return;
        if (id >= FIRST && id < FIRST + CORES) {
                register_of(alarms[id - FIRST] + 0x2c) = 0;
        } else if (id >= 16) {
                GIC(0x180 + id / 32 * 4) = 1 << id % 32;
                heard = id;
        }
        arrived();
        MINE(0x10) = word;
}

void everybody(void)
{
        arrived();
        GIC(0xf00) = 1 << 24;                           // call number 0 to all but me
}

int switch_off(u32 n)
{
        u32 mine = 0x10 + n;
        for (u32 tries = 0; HANDOVER = mine, arrived(), HANDOVER != mine; tries++)
                if (tries == 200)
                        return -1;
        plan(n, SWITCH_OFF, 6);
        struct went went = off(0);
        interrupts_mine();
        if (!went.off)
                counts[n].answer = went.answer;
        plan(n, STOP_CLOCK, 2);
        if (HANDOVER == mine)
                HANDOVER = 0;
        return went.off;
}

void let_in(void) { asm volatile("msr daifclr, #2; isb; msr daifset, #2" ::: "memory"); }

void alarm(u64 at)
{
        u32 frame = alarms[me()];
        register_of(frame + 0x2c) = 0;
        if (!at)
                return;
        register_of(frame + 0x20) = at;
        register_of(frame + 0x24) = at >> 32;
        register_of(frame + 0x2c) = 1;
}

static void lie_down(u64 until, int may_go_off)
{
        u32 n = me();
        u64 from = now();
        struct counts *c = &counts[n];
        if (until && until <= from)
                return;
        if (!n && !until)                       // core 0 always has an alarm: while all cores are off the
                until = from + TICKS;           // watchdog stands still, and nobody would ever come back
        c->rests++;
        alarm(until);
        arrived();
        int went = -1;
        if (may_go_off && how == SWITCHED_OFF && (!until || until - from > WORTH_IT)) {
                c->offs++;                      // counted before, for those who look while it is off
                went = switch_off(n);
                if (went <= 0)
                        c->offs--;
        }
        if (went < 0 && how >= CLOCK_OFF)
                asm volatile("wfi");
        else if (went < 0 && how == EVENTS)
                asm volatile("wfe");
        let_in();
        u64 t = now();
        c->asleep += t - from;
        if (until && t > until && t - until > c->late)
                c->late = t - until;
}

void rest(u64 until) { lie_down(until, 1); }

// for an answer that comes in a moment, but at the latest at `until`: only the clock stops
void rest_lightly(u64 until) { lie_down(until, 0); }
