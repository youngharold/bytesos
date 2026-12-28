// SPDX-License-Identifier: GPL-2.0-only
// The tables of the firmware (ACPI). We only want to know: is there a clock that is always
// even, where does the keyboard call, how many processors are there.
#include "pc.h"
#define AT(p, at, type) (((const struct { type v; } __attribute__((packed)) *)((const u8 *)(p) + (at)))->v)     // at any place
struct computer computer = { .key = { 1, 0 }, .mouse = { 12, 0 } };

static int even(const u8 *p, u32 n)             // all bytes together must give zero
{
        u8 sum = 0;
        while (n--)
                sum += *p++;
        return !sum;
}

int is_acpi(const u8 *p) { return AT(p, 0, u64) == 0x2052545020445352 && even(p, 20); }         // "RSD PTR "

static u64 limit;

static const u8 *good(u64 at)
{
        const u8 *p = (const u8 *)at;
        return p && at < limit - 0x100000 && AT(p, 4, u32) >= 36 && AT(p, 4, u32) <= 0x100000 && even(p, AT(p, 4, u32)) ? p : 0;
}

static void processors(const u8 *t)             // "APIC"
{
        u32 all = AT(t, 4, u32);
        for (u32 i = 44; i + 2 <= all && t[i + 1] >= 2 && i + t[i + 1] <= all; i += t[i + 1]) {
                const u8 *p = t + i;
                if (p[0] == 0 && p[1] >= 8)
                        computer.processors += AT(p, 4, u32) & 1;
                else if (p[0] == 9 && p[1] >= 16)
                        computer.processors += AT(p, 8, u32) & 1;
                else if (p[0] == 1 && p[1] >= 12 && !AT(p, 8, u32))
                        computer.lines = AT(p, 4, u32);         // the chip with the first lines
                else if (p[0] == 2 && p[1] >= 10) {
                        struct call c = { AT(p, 4, u32), AT(p, 8, u16) };
                        if (p[3] == 1)
                                computer.key = c;
                        if (p[3] == 12)
                                computer.mouse = c;
                }
        }
}

void tables_read(const u8 *first, u64 end)
{
        limit = end;
#ifdef BARE                                     // for tests: a computer without them
        first = 0;
#endif
        const u8 *list = 0;
        u32 each = 4;
        if (first && is_acpi(first)) {
                if (first[15] >= 2 && (list = good(AT(first, 24, u64))))
                        each = 8;
                else
                        list = good(AT(first, 16, u32));
        }
        for (u32 i = 36; list && i + each <= AT(list, 4, u32); i += each) {
                const u8 *t = good(each == 8 ? AT(list, i, u64) : AT(list, i, u32));
                if (!t)
                        continue;
                u32 all = AT(t, 4, u32);
                if (AT(t, 0, u32) == 0x43495041)                // "APIC"
                        processors(t);
                if (AT(t, 0, u32) == 0x50434146 && all >= 116) {        // "FACP"
                        computer.clock = AT(t, 76, u32);
                        if (all >= 220 && t[208] == 1 && AT(t, 212, u64))
                                computer.clock = AT(t, 212, u64);
                        computer.clock_mask = 0xffffff;         // some say 32 bits and have 24, and 24 are enough
                }
        }
        print("tables       "); print(list ? "found" : "NONE");
        print(", processors "); decimal(computer.processors);
        print(" (we use one), even clock at "); hex(computer.clock); print(", lines at "); hex(computer.lines); line();
}
