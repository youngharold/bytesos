// SPDX-License-Identifier: GPL-2.0-only
// The screen: 1440 x 2560 dots, blue green red. It is read from its short edge, but looked
// at from the long one. So a step to the right is a line back, a step down is three bytes.
#include "kernel.h"

#define ARRIVED 0x300                           // both halves of the picture

extern const u8 logo[];
static u32 under_way;

static inline u8 *place(int x, int y) { return (u8 *)(u64)SCREEN + (LINES - 1 - x) * LINE + y * 3; }

void fill(int x, int y, int w, int h, u32 color)
{
        if (x < 0) { w += x; x = 0; }
        if (y < 0) { h += y; y = 0; }
        if (w > LINES - x) w = LINES - x;
        if (h > LINE / 3 - y) h = LINE / 3 - y;
        if (w <= 0 || h <= 0)
                return;
        u64 c = color & 0xffffff, a = c | c << 24 | c << 48, b = c >> 16 | c << 8 | c << 32 | c << 56,
            d = c >> 8 | c << 16 | c << 40;     // eight dots are three words
        for (; w--; x++) {
                u8 *p = place(x, y);
                int n = h;
                for (; n && ((u64)p & 7); n--, p += 3) { p[0] = c; p[1] = c >> 8; p[2] = c >> 16; }
                for (u64 *q = (u64 *)p; n >= 8; n -= 8, q += 3, p += 24) { q[0] = a; q[1] = b; q[2] = d; }
                for (; n; n--, p += 3) { p[0] = c; p[1] = c >> 8; p[2] = c >> 16; }
        }
}

void picture(const u8 *from, int x, int y)      // width, height, then the dots line by line of the screen
{
        u32 w = ((const u32 *)from)[0], h = ((const u32 *)from)[1];
        from += 8;
        for (; w--; x++) {
                u8 *to = place(x, y);
                u32 n = h * 3;
                for (; n >= 16; n -= 16, from += 16, to += 16)
                        asm volatile("ldp x9, x10, [%0]; stp x9, x10, [%1]" :: "r"(from), "r"(to) : "x9", "x10", "memory");
                for (; n; n--)
                        *to++ = *from++;
        }
}

// show: hand the picture over to the screen once, it keeps it by itself. A second one on top
// of the first comes out slanted, so the first must have arrived
void show(void)
{
        for (u64 end = now() + TICKS / 4; under_way && (register_of(DISPLAY + 0x14) & ARRIVED) != ARRIVED;) {
                if (now() > end) {
                        static u32 told;
                        if (!told++)
                                print("the screen does not answer\n");
                        return;
                }
                rest(now() + TICKS / 1000);
        }
        register_of(DISPLAY + 0x18) = ARRIVED;
        under_way = 1;
        arrived();
        register_of(WAY + 0x1c) = 1;
}

void draw_logo(void)
{
        fill(0, 0, LINES, LINE / 3, 0);
        picture(logo, (LINES - 1500) / 2, (LINE / 3 - 324) / 2);
        show();
}
