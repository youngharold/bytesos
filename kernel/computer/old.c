// SPDX-License-Identifier: GPL-2.0-only
// The start from an old BIOS, the part with 64 bits. The places in the loader's table are the
// ones of the documented "boot protocol" of Linux, which every loader for old computers knows.
#include "pc.h"
#define AT(at, type) (*(const type *)(table + (at)))

extern u8 old_start[], fixes[];
void old_main(const u8 *table) __attribute__((noreturn));

static u64 half_tenth(void)                     // how many ticks in 50 ms, by the oldest clock there is
{
        out(0x61, (in(0x61) & 0xfc) | 1);       // its third counter, without the loudspeaker
        out(0x43, 0xb0);
        out(0x42, 59659 & 255);                 // it counts 1193182 times in a second
        out(0x42, 59659 >> 8);
        u64 from = now();
        while (!(in(0x61) & 0x20))
                if (now() - from > 1UL << 30)   // a quarter of a second on the fastest processor: it does not run
                        return 0;
        return now() - from;
}

static const u8 *acpi(const u8 *table)          // the first table of the firmware, or 0
{
        if (AT(0x70, u64))
                return (const u8 *)AT(0x70, u64);
        u64 at = 0x40e;                         // there the BIOS says where its own memory begins
        asm("" : "+r"(at));
        const u8 *more = (const u8 *)((u64)*(volatile u16 *)at << 4);
        for (u32 i = 0; more >= (const u8 *)0x80000 && i < 1024; i += 16)
                if (is_acpi(more + i))
                        return more + i;
        for (const u8 *p = (const u8 *)0xe0000; p < (const u8 *)0x100000; p += 16)
                if (is_acpi(p))
                        return p;
        return 0;
}

void old_main(const u8 *table)
{
        u8 *begin = old_start - PAGE;           // every address in our tables is counted from here
        for (u32 *f = (u32 *)fixes; f[1]; f += f[1] / 4)
                for (u16 *e = (u16 *)(f + 2); (u32 *)e < f + f[1] / 4; e++)
                        if (*e >> 12 == 10)
                                *(u64 *)(begin + f[0] + (*e & 4095)) += (u64)begin;
        came("an old BIOS");
        print("we are at    "); hex((u64)begin); line();
        if (AT(0x0f, u8) == 0x23 || AT(0x0f, u8) == 0x70) {     // dots in the memory. Which driver of the loader did it is the same to us
                screen = (struct screen){ .at = (u8 *)(AT(0x18, u32) | (u64)AT(0x3a, u32) << 32), .wide = AT(0x12, u16), .high = AT(0x14, u16),
                        .line = AT(0x24, u16), .bytes = (AT(0x16, u16) + 7) / 8, .place = { AT(0x27, u8), AT(0x29, u8), AT(0x2b, u8) },
                        .bits = { AT(0x26, u8), AT(0x28, u8), AT(0x2a, u8) } };
        }
        if (!screen_on())
                restart();
        tables_read(acpi(table), 1UL << 32);            // our first map ends there
        devices_silent(1);
        begin_here(half_tenth());
}
