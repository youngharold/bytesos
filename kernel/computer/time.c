// SPDX-License-Identifier: GPL-2.0-only
// Time and sleep. Nothing ticks: we set the alarm of the processor, if there is one to set,
// and halt. The kernel is never interrupted in its work, only while it rests. A processor that
// does not promise that its alarm goes on while it halts does not halt: it could sleep for ever.
#include "pc.h"

static u64 began, in_us, alarm_speed;           // in_us: microseconds for a tick, times 2^64
static u32 other;                               // the clock of the firmware (ACPI), when the processor's own is not even
static u32 with_msr;                            // how to reach the alarm chip of the processor
static u8 *chip;
static volatile u32 in_time, awake;             // the alarm came, the network card called
static u32 steady;                              // the alarm goes on in every kind of sleep
u64 rests, asleep, latest, strays;

static u32 look(u32 reg) { return with_msr ? msr(0x800 + reg / 16) : *(volatile u32 *)(chip + reg); }
static void set(u32 reg, u32 v)
{
        if (with_msr)
                set_msr(0x800 + reg / 16, v);
        else
                *(volatile u32 *)(chip + reg) = v;
}

static u64 divide(u64 high, u64 by)             // high * 2^64 / by. high must be the smaller one
{
        u64 low = 0;
        asm("divq %2" : "+a"(low), "+d"(high) : "r"(by));
        return low;
}

static u32 other_now(void)                      // some old ones give nonsense while they change: ask twice
{
        u32 a, b = in_long(other);
        for (u32 i = 0; i < 10; i++) {
                a = b;
                b = in_long(other);
                if (((b - a) & computer.clock_mask) < 100)
                        break;
        }
        return b;
}

u64 now_us(void)
{
        static u64 all;
        static u32 before;
        if (!other)
                return (unsigned __int128)(now() - began) * in_us >> 64;
        u32 t = other_now();                    // it begins again after 4.6 seconds, we look more often
        if (all | before)
                all += (t - before) & computer.clock_mask;
        before = t;
        return (unsigned __int128)all * in_us >> 64;
}

static u32 other_runs(void)                     // is it there, and does it count?
{
        u32 a = in_long(computer.clock), i = 0;
        while (i < 1000 && in_long(computer.clock) == a)
                i++;
        return i < 1000;
}

// Some AMD processors of 2006 to 2010 stop their alarm when all of them halt, if the BIOS
// asked for it. "BIOS and Kernel Developer's Guide" for family 0Fh and 10h, MSRC001_0055
static void stay_awake(void)
{
        u32 a = cpuid(1).a, family = (a >> 8 & 15) + (a >> 20 & 255), model = (a >> 4 & 15) | (a >> 12 & 0xf0);
        if (cpuid(0).c == 0x444d4163 && ((family == 15 && model >= 0x40) || family == 16 || family == 17) && msr(0xc0010055) >> 27 & 3) {
                set_msr(0xc0010055, msr(0xc0010055) & ~(3UL << 27));
                print("the deep halt of this processor is off now\n");
        }
}

u32 my_number(void) { return with_msr ? look(0x20) : look(0x20) >> 24; }

// line_on: this line calls us with this number. The chip with the lines has a pair of
// registers to choose and to read or write (Intel 82093AA)
void line_on(struct call c, u8 number)
{
        volatile u32 *lines = (volatile u32 *)(u64)computer.lines;
        lines[0] = 1;
        if (c.line > (lines[4] >> 16 & 255))
                return;
        lines[0] = 0x11 + 2 * c.line;
        lines[4] = my_number() << 24;           // to this processor
        lines[0] = 0x10 + 2 * c.line;
        lines[4] = number | ((c.how & 3) == 3) << 13 | ((c.how >> 2 & 3) == 3) << 15;
}

void time_on(u64 ticks)                         // so many of our clock in 50 ms, or 0
{
        out(0x21, 0xff);                        // the old interrupt chip stays silent
        out(0xa1, 0xff);
        stay_awake();
        u32 even = cpuid(0x80000000).a >= 0x80000007 && cpuid(0x80000007).d >> 8 & 1;
        if ((!even || ticks <= 50000) && computer.clock && other_runs()) {
                other = computer.clock;
                in_us = divide(1000000, 3579545);       // it counts so many times in a second, on every computer
        } else if (ticks > 50000) {
                began = now();
                in_us = divide(50000, ticks);
        } else {
                print("NO CLOCK\n");
                restart();
        }
        set_msr(0x1b, msr(0x1b) | 1 << 11);     // the alarm chip is on
        with_msr = msr(0x1b) >> 10 & 1;
        chip = (u8 *)(msr(0x1b) & 0xffffffffff000);
        set(0x80, 0xe0);                        // nothing below 0xf0, so no part that the firmware left on can disturb us
        set(0xf0, 0x100 | STRAY);
        for (u32 r = 0x330; r <= 0x370; r += 0x10)      // silent, but not the heat alarm of the BIOS, which
                if (r != 0x330 || (look(r) >> 8 & 7) != 2)      // some laptops have there
                        set(r, 1 << 16);
        set(0x3e0, 0xb);
        set(0x320, 1 << 16 | ALARM);
        set(0x380, ~0U);                        // how fast does it count?
        u64 from = now_us();
        while (now_us() < from + 10000)
                ;
        alarm_speed = (u64)(~0U - look(0x390)) * 1024 / 10000;
        set(0x380, 0);
        set(0x320, ALARM);
        in_time = 0;                            // and does it call us?
        if (alarm_speed)
                alarm(now_us() + 1000);
        asm volatile("sti");
        for (from = now_us(); alarm_speed && !in_time && now_us() < from + 100000;)
                asm volatile("pause");
        asm volatile("cli");
        if (!in_time) {
                print("NO ALARM IN THIS PROCESSOR\n");
                restart();
        }
        print("clock        "); decimal(ticks / 50000); print(" MHz, "); print(even ? "even" : "NOT EVEN");
        print(other ? ", we use the one of the firmware\n" : ", we use it\n");
        steady = cpuid(0).a >= 6 && cpuid(6).a >> 2 & 1;
        print("alarm        "); decimal(alarm_speed / 1024); print(steady ? " MHz, steady\n" : " MHz, NOT STEADY, we wait awake\n");
#ifdef DEAF                                     // for tests: from now on it never calls
        set(0x320, 1 << 16 | ALARM);
        steady = 0;
#endif
}

void alarm(u64 at)
{
        u64 t = now_us(), wait = at > t ? at - t : 0;
        if (wait > 2000000)                     // then we just look up in between
                wait = 2000000;
        wait = wait * alarm_speed / 1024;
        set(0x380, wait > ~0U ? ~0U : wait ? wait : 1);
}

void interrupt(u32 number)
{
        if (number == ALARM)
                in_time = 1;
        else if (number == KEYS)
                keys_called();
        else if (number == CARD_CALLS)
                card_called(), awake = 1;
        else
                strays++;
        if (number != STRAY)
                set(0xb0, 0);
}

void rest(u64 until)
{
        u64 from = now_us();
        if (until <= from)
                return;
        rests++;
        in_time = awake = 0;
        alarm(until);
        if (!steady) {                          // here the end needs no interrupt at all
                asm volatile("sti");
                while (!in_time && !awake && !keys_wait() && now_us() < until)
                        asm volatile("pause" ::: "memory");
                asm volatile("cli");
                return;
        }
        asm volatile("sti; hlt; cli" ::: "memory");     // nothing can come between the first two
        u64 t = now_us();
        asleep += t - from;
        if (in_time && t > until && t - until > latest)
                latest = t - until;
}
