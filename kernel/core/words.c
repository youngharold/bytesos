// SPDX-License-Identifier: GPL-2.0-only
// Small things that every machine needs.
#include "machine.h"

void decimal(long n)
{
        char s[24], *p = s + sizeof s - 1;
        u64 u = n < 0 ? -(u64)n : (u64)n;
        *p = 0;
        do *--p = '0' + u % 10; while (u /= 10);
        if (n < 0)
                *--p = '-';
        print(p);
}

void *memcpy(void *to, const void *from, u64 n)         // C itself asks for this one, too
{
        for (u64 i = 0; i < n; i++)
                ((u8 *)to)[i] = ((const u8 *)from)[i];
        return to;
}
