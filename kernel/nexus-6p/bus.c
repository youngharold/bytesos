// SPDX-License-Identifier: GPL-2.0-only
// The bus to the touch chip (I2C). One exchange: write a few bytes, then read a few. The
// controller gets the whole exchange as a list of steps and does it alone, we sleep.
#include "kernel.h"

#define BUS(n)   register_of(0xf9924000 + (n))
#define CLOCKS   0xfc400000
#define PIN(n)   (0xfd511000 + 0x10 * (n))      // +0 what it does, +4 its level, +8 interrupt, +12 it happened
#define DONE     128                            // its interrupt

enum { STATE = 4, MODE = 8, RESET = 0xc, NEWS = 0x18, OUT_COUNT = 0x150, OUT = 0x110,
       IN_COUNT = 0x208, IN = 0x218, SPEED = 0x400, STATUS = 0x404, LISTS = 0x408 };
enum { STOP, RUN, PAUSE = 3 };

static int state(u32 wish)
{
        BUS(STATE) = wish;
        for (u64 end = now() + TICKS / 1000; now() < end;)
                if ((BUS(STATE) & 7) == (4 | wish))     // valid, and what we want
                        return 0;
        return -1;
}

int exchange(u8 chip, const u8 *out, u32 n, u8 *in, u32 m)
{
        u8 list[64], got[64];
        u32 k = 0;
        if (n > 32 || m > 60)
                return -1;
        list[k++] = 0x81; list[k++] = chip << 1;        // begin, to this chip
        list[k++] = m ? 0x82 : 0x83; list[k++] = n;     // write, and end if that was all
        for (u32 i = 0; i < n; i++)
                list[k++] = out[i];
        if (m) {
                list[k++] = 0x81; list[k++] = chip << 1 | 1;
                list[k++] = 0x87; list[k++] = m;        // read, end
        }
        BUS(RESET) = 1;
        if (state(STOP))
                return -1;
        BUS(0) = 2 << 8 | 7 | (m ? 0 : 1 << 7);         // I2C, 8 bits, nothing to read
        BUS(LISTS) = 1;
        BUS(MODE) = 3 << 14;                            // four bytes in a word
        BUS(0x100) = 0; BUS(0x200) = 0;
        BUS(OUT_COUNT) = k;
        BUS(IN_COUNT) = m ? m + 2 : 0;
        if (state(RUN))
                return -1;
        BUS(SPEED) = 14 << 16 | 3 << 8 | 28;            // 400 kHz
        if (state(PAUSE))
                return -1;
        for (u32 i = 0; i < k; i += 4)
                BUS(OUT) = list[i] | list[i + 1] << 8 | list[i + 2] << 16 | (u32)list[i + 3] << 24;
        if (state(RUN))
                return -1;

        int r = -1;
        for (u64 end = now() + TICKS / 50; now() < end;) {
                u32 news = BUS(NEWS), wrong = BUS(STATUS) & 0x38000fc;
                if (wrong)                              // nobody there, or it did not understand
                        break;
                if (news & 1 << 8)
                        BUS(NEWS) = 1 << 8;
                if (m ? news & 1 << 9 : news & 1 << 10) {
                        r = 0;
                        break;
                }
                listen(DONE);
                rest_lightly(end);
        }
        for (u32 i = 0; !r && m && i < m + 2; i += 4) {
                u32 w = BUS(IN);
                for (u32 j = 0; j < 4 && i + j < sizeof got; j++)
                        got[i + j] = w >> 8 * j;
        }
        for (u32 i = 0; !r && i < m; i++)
                in[i] = got[i + 2];                     // it repeats two words of the list first
        for (u64 end = now() + TICKS / 1000; (BUS(STATUS) & 1 << 8) && now() < end;)
                ;                                       // the end is still on its way
        state(STOP);
        return r;
}

void bus_on(void)
{
        register_of(CLOCKS + 0x6e4) = 0;                // the main clock, undivided
        register_of(CLOCKS + 0x6e0) = 1;
        for (u64 end = now() + TICKS / 1000; (register_of(CLOCKS + 0x6e0) & 1) && now() < end;)
                ;
        register_of(CLOCKS + 0x1484) |= 1 << 17;        // for its registers
        for (u64 end = now() + TICKS / 1000; register_of(CLOCKS + 0x5c4) >> 31 && now() < end;)
                ;                                       // who talks to it before it runs gets an error
        register_of(CLOCKS + 0x6c8) |= 1;               // for its work
        register_of(PIN(6)) = 3 << 2;
        register_of(PIN(7)) = 3 << 2;
        arrived();
}
