// SPDX-License-Identifier: GPL-2.0-only
// Tests that need time. MEASURE=1: what the ways of resting cost, at the battery. With the
// cable in, the charger feeds the phone and the battery says nothing about us. So it waits
// for somebody to pull the cable, and needs a minute and a half then.
#include "kernel.h"
#ifdef MEASURE
static const char *const names[] = { "all cores busy     ", "cores wait         ", "clocks stop        ", "cores switched off " };

static void nap(u64 ticks)
{
        for (u64 end = now() + ticks; now() < end && !stopped;)
                rest(end);
        if (!stopped) {
                register_of(WATCHDOG + 4) = 1;
                guard_calm();
        }
}

static int on_battery(void)
{
        long v = 0, a = 0;
        for (u32 i = 0; i < 60; i++) {
                if (!meter(&v, &a) && a < -50000)
                        return 1;
                nap(TICKS);
        }
        print("the cable is still in, nothing measured\n");
        return 0;
}

void measure(void)
{
        static const u8 order[] = { 0, 1, 2, 3, 3, 2, 1, 0 };   // what drifts slowly adds the same to each
        if (!on_battery())
                return;
        nap(5 * TICKS);
        for (u32 k = 0; k < sizeof order; k++) {
                long sum = 0, low = 1 << 30, high = -(1 << 30), last = 0;
                u32 n = 0;
                how = order[k];
                everybody();
                nap(TICKS);
                for (u32 fresh = 0, i = 0; n < 6 && i < 60; i++) {
                        long v, a;
                        nap(TICKS / 4);
                        if (meter(&v, &a) || a == last)
                                continue;               // no answer, or the same reading again
                        last = a;
                        if (++fresh < 3)                // still from before
                                continue;
                        long mw = -(v / 1000) * a / 1000000;
                        sum += mw; n++;
                        if (mw < low) low = mw;
                        if (mw > high) high = mw;
                }
                print(names[order[k]]); decimal(n ? sum / n : 0);
                print(" mW ("); decimal(low); print(" to "); decimal(high);
                print(", "); decimal(n); print(" readings)\n");
        }
        how = SWITCHED_OFF;
        everybody();
}
#endif

#ifdef RACE
// RACE=1: an alarm comes just while a core goes off. It may be too early, too late or right
// in the middle, and the core must come back every time
void race(void)
{
        for (u32 us = 0; us < 400; us += us < 200 ? 5 : 20) {
                u32 went = 0;
                u64 longest = 0;
                register_of(WATCHDOG + 4) = 1;
                print("alarm after "); decimal(us); print(" us: ");
                for (u32 i = 0; i < 50; i++) {
                        u64 t = now(), at = t + us * 96 / 5 + i;
                        alarm(at);
                        arrived();
                        went += switch_off(me()) > 0;
                        let_in();
                        while (now() < at)
                                let_in();
                        let_in();
                        if (now() - t > longest)
                                longest = now() - t;
                }
                print("off "); decimal(went); print(" of 50, longest "); decimal(longest * 5 / 96); print(" us, answer "); hex(counts[0].answer); line();
        }
}
#endif
