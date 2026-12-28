// SPDX-License-Identifier: GPL-2.0-only
// Time and sleep. Nothing ticks: we set the alarm of the processor, if there is one to set,
// and halt. The kernel is never interrupted in its work, only while it rests.
#include "pc.h"

static u64 began, in_us, alarm_speed;           // in_us: microseconds for a tick, times 2^64
static u32 with_msr;                            // how to reach the alarm chip of the processor
static u8 *chip;
static u32 in_time;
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

u64 now_us(void) { return (unsigned __int128)(now() - began) * in_us >> 64; }

void time_on(u64 ticks)                         // so many the firmware counted in 50 ms
{
        out(0x21, 0xff);                        // the old interrupt chip stays silent
        out(0xa1, 0xff);
        began = now();
        in_us = divide(50000, ticks);
        set_msr(0x1b, msr(0x1b) | 1 << 11);     // the alarm chip is on
        with_msr = msr(0x1b) >> 10 & 1;
        chip = (u8 *)(msr(0x1b) & 0xffffffffff000);
        set(0x80, 0xe0);                        // nothing below 0xf0, so no part that the firmware left on can disturb us
        set(0xf0, 0x100 | STRAY);
        for (u32 r = 0x330; r <= 0x370; r += 0x10)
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
        if (!alarm_speed) {
                print("NO ALARM IN THIS PROCESSOR\n");
                restart();
        }
        print("clock        "); decimal(ticks / 50000); print(" MHz, alarm "); decimal(alarm_speed / 1024); print(" MHz\n");
        print("clock steady "); decimal(cpuid(0x80000000).a >= 0x80000007 && cpuid(0x80000007).d >> 8 & 1);
        print(", alarm steady "); decimal(cpuid(0).a >= 6 && cpuid(6).a >> 2 & 1); line();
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
        in_time = 0;
        alarm(until);
        asm volatile("sti; hlt; cli" ::: "memory");     // nothing can come between the first two
        u64 t = now_us();
        asleep += t - from;
        if (in_time && t > until && t - until > latest)
                latest = t - until;
}
