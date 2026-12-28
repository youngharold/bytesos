// SPDX-License-Identifier: GPL-2.0-only
// The power chip hangs on a bus of its own. We only read it, with two exceptions. The
// battery gauge shows its memory in a small window, and the window has to be set. And its
// watchdog has five registers. Nothing else in that chip can be written from here, so nobody
// can reach a voltage or the charger.
#include "kernel.h"

#define ARBITER 0xfc4cf800                      // our own channel to the bus
#define GAUGE   0x4400                          // its window, on the second chip
#define FIRST   1                               // the chips on the bus
#define SECOND  2

static int transfer(u32 command)
{
        register_of(ARBITER) = command;
        for (u64 end = now() + TICKS / 1000; now() < end;) {
                u32 state = register_of(ARBITER + 8);
                if (state & 1)
                        return state & 0xe ? -1 : 0;    // failed, refused or lost
        }
        return -1;
}

static int look(u32 chip, u32 address, u32 count, u32 *value)     // 1 to 4 bytes
{
        if (address > 0xffff || address + count > 0x10000 || count - 1 > 3)
                return -1;                      // it would become another command
        int r = transfer(1U << 27 | chip << 20 | address << 4 | (count - 1));
        *value = register_of(ARBITER + 0x18);
        return r;
}

static int set_window(u32 offset, u32 count, u32 value)
{
        if (offset < 0x40 || offset + count > 0x44)
                return -1;
        register_of(ARBITER + 0x10) = value;
        return transfer(0U << 27 | SECOND << 20 | (GAUGE + offset) << 4 | (count - 1));
}

// The second watchdog sits in the power chip and has a clock of its own. The first one stands
// still while all cores are off, this one goes on. After 120 seconds without a word from us it
// starts the phone anew and keeps the memory, so the log stays. These are the writes of the
// normal system, in its order, and there is no way to write another place or another value
static const struct { u32 where, what; } guard_writes[] = {
        { 0x856, 0x01 }, { 0x854, 0x78 }, { 0x855, 0x00 }, { 0x857, 0x80 },
        { 0x858, 0x01 },                        // 4: we are still here
        { 0x857, 0x00 },                        // 5: off, before a restart on purpose
};
#define GUARD_IS_ON 0x80010078                  // what 0x854 to 0x857 say then

static int guard(u32 n)
{
        if (n >= sizeof guard_writes / sizeof *guard_writes)
                return -1;
        register_of(ARBITER + 0x10) = guard_writes[n].what;
        return transfer(0U << 27 | 0 << 20 | guard_writes[n].where << 4);
}

void guard_off(void) { guard(5); }

// guard_on: nothing new is tried and no core sleeps before this watchdog runs. When it does not,
// this is the end: core 0 stays awake, and the first watchdog ends it
void guard_on(void)
{
        u32 is = 0;
        int failed = 0;
        for (u32 n = 0; n < 5 && !failed; n++)  // after a failure the chip may still be busy with it
                failed = guard(n);
        for (u64 end = now() + TICKS / 1000; now() < end;)      // its clock is slow
                ;
        failed |= look(0, 0x854, 4, &is);
        print("2nd watchdog "); hex(is); line();
        if (!failed && is == GUARD_IS_ON)
                return;
        print("IT DOES NOT RUN, SO THIS IS THE END\n");
        guard_off();                            // nor may half of it run
        for (;;)
                asm volatile("");
}

void guard_calm(void) { guard(4); }

int supply(u32 number)
{
        u32 on = 0;
        look(FIRST, 0x4000 + (number - 1) * 0x100 + 0x46, 1, &on);
        return on >> 7 & 1;
}

void supply_words(u32 number)                   // all that it says about a supply, for the log
{
        u32 a = 0, b = 0;
        look(FIRST, 0x4000 + (number - 1) * 0x100 + 0x08, 4, &a);
        look(FIRST, 0x4000 + (number - 1) * 0x100 + 0x44, 4, &b);
        print("supply "); decimal(number); print("    status "); hex(a); print(" wish "); hex(b); line();
}

int meter(long *microvolts, long *microamperes)
{
        u32 a = 0, b = 0, state, wish;
        int r = -1;
        if (look(SECOND, GAUGE + 0x40, 1, &wish) || set_window(0x40, 1, (wish & 0xff) | 0x80))  // may I?
                return -1;
        for (u64 end = now() + TICKS * 2; now() < end; rest(now() + TICKS / 50))
                if (!look(SECOND, GAUGE + 0x10, 1, &state) && (state & 1)) {
                        r = 0;
                        break;
                }
        if (!r)
                r = set_window(0x41, 1, 0) || set_window(0x42, 2, 0x5cc) || look(SECOND, GAUGE + 0x4c, 4, &a) ||
                    set_window(0x42, 2, 0x5d0) || look(SECOND, GAUGE + 0x4c, 4, &b) ? -1 : 0;
        set_window(0x40, 1, wish & 0x7f);       // thank you
        *microvolts = (long)(a >> 8 & 0xffff) * 152587 / 1000;
        *microamperes = -(long)(short)(a >> 24 | (b & 0xff) << 8) * 152587 / 1000;
        return r;
}
