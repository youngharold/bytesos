// SPDX-License-Identifier: GPL-2.0-only
// The log goes out of the first serial port, 115200 bits in a second.
#include "pc.h"
#define PORT 0x3f8
static u32 there;

void log_on(void)
{
        out(PORT + 1, 0);                       // no interrupts
        out(PORT + 3, 0x80);
        out(PORT, 1);                           // the full speed
        out(PORT + 1, 0);
        out(PORT + 3, 3);                       // 8 bits
        out(PORT + 2, 7);
        there = in(PORT + 5) != 0xff;           // many computers have no such port
}

static void put(char c)
{
        for (u32 i = 0; there && !(in(PORT + 5) & 0x20); i++)
                if (i == 100000)
                        there = 0;
        if (there)
                out(PORT, c);
}

void print(const char *s)
{
        for (; *s; s++) {
                if (*s == '\n')
                        put('\r');
                put(*s);
        }
}

void hex(u64 n)                                 // at least 8 digits
{
        for (int i = n >> 32 ? 60 : 28; i >= 0; i -= 4)
                put("0123456789abcdef"[n >> i & 15]);
}

void line(void) { print("\n"); }
