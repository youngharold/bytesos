// SPDX-License-Identifier: GPL-2.0-only
// What the cores do.
#include "kernel.h"
#include "../core/machine.h"
#ifndef SECONDS
#define SECONDS 20                              // then the watchdog may bite
#endif

#ifdef NOTE
static u32 noted;                               // how often nobody answered
#endif

static void report(u64 began, u64 asleep)
{
        u64 all = now() - began;
        print("asleep       "); decimal((counts[0].asleep - asleep) * 1000000 / all); print(" millionths of the time\n");
        for (u32 n = 0; n < CORES; n++) {
                print("core "); decimal(n);
                print(": rests "); decimal(counts[n].rests);
                print(", switched off "); decimal(counts[n].offs);
                print(", latest alarm "); decimal(counts[n].late * 10 / 192); print(" us\n");
        }
        programs_report();
#ifdef NOTE                                     // a line can get lost when the error comes while one is written
        decimal(noted); print(" times no answer\n");
#endif
        print("end at       "); hex(now()); line();
}

#ifdef NOTE
void note(u64 where)                            // from fault.S. The access was a little before that place
{
        if (noted++ < 40) {
                print("NO ANSWER, noticed on core "); decimal(me()); print(" at "); hex(where); print(" "); hex(now()); line();
        }
}
#endif

void kernel(void)                               // core 0
{
        extern u32 used;
        print("map          "); decimal(used + 1); print(" tables of "); decimal(TABLES); line();
        core_time_on();
        time_on();
        everybody();
#if FAULT == 6                                  // nobody answers there before bus_on()
        register_of(0xf992400c) = 1;
        arrived();
#endif
#ifdef MEASURE
        measure();
#endif
#ifdef RACE
        race();
#endif
        supply_words(22);
        supply_words(30);
        int was_on = supply(22), touch = 0, x = 0, y = 0;
        if (was_on || !touch_supply_on()) {
                bus_on();
                touch = !touch_on();
                if (!touch && !was_on)
                        touch_supply_off();             // it does not answer: nothing stays on for nothing
        }
        print(touch ? "touch at     " : "NO TOUCH at  "); hex(now()); line();
        if (touch)
                touch_listen();
        register_of(WATCHDOG + 4) = 1;          // all this may have taken a few seconds
        programs_start((LINES - 400) / 2, 1000);
        programs_speed();
        programs_harm();
        programs_walls();

        u64 began = now(), next = began, asleep = counts[0].asleep;
        u32 reports = 0;
        for (u32 second = 0; second < SECONDS && !stopped;) {
                if (now() >= next) {
                        register_of(WATCHDOG + 4) = 1;  // once a second both hear from us
#if FAULT != 7                                  // 7: only the first one hears from us, so the second bites
                        guard_calm();
#endif
                        next += TICKS;
                        second++;
#if FAULT == 1                                  // for tests: each of these must end in a report
                        if (second == 2) (void)*(volatile u32 *)0;
#elif FAULT == 2
                        if (second == 2) *(volatile u32 *)0x80000 = 0;
#elif FAULT == 3
                        if (second == 2) ((void (*)(void))SCREEN)();
#elif FAULT == 7
                        if (second % 10 == 0) { print("not fed for  "); decimal(second); print(" seconds\n"); }
#elif FAULT == 4
                        if (second == 2) asm volatile("1: str x0, [sp, #-16]!; b 1b");
#endif
                }
                if (touch) {
                        heard = 0;
                        for (int f, i = 0; i++ < 8 && (f = finger(&x, &y)) >= 0; reports++)
                                finger_at(f, x, y);
                        touch_listen();
                }
                u64 wake = turn();              // microseconds
                if (!wake || heard)             // heard: while the programs ran
                        continue;
                wake = wake < next * 5 / 96 ? wake * 96 / 5 : next;
                rest(wake);
        }
        print("the touch chip had news "); decimal(reports); print(" times\n");
        report(began, asleep);
        register_of(WATCHDOG + 4) = 1;          // the first watchdog ends it, and the second is only
        u32 count[2];                           // switched off when the first counts
        for (u32 i = 0; i < 2; i++) {
                for (u64 end = now() + TICKS / 100; now() < end;)
                        ;
                count[i] = register_of(WATCHDOG + 12) >> 1 & 0xfffff;
        }
        print("1st watchdog "); hex(count[0]); print(" "); hex(count[1]); line();
        if (count[1] > count[0])
                guard_off();
        else
                print("the first watchdog does not count, the second stays on\n");
        for (;;)                                // awake, because the first counts only then
                asm volatile("");
}

void others(void)                               // cores 1 to 3 have nothing to do yet
{
        core_time_on();
        for (;;)
                rest(0);
}
