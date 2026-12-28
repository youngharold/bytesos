// SPDX-License-Identifier: GPL-2.0-only
// The screen, as the firmware set it up: 32 bits for a dot.
#include "pc.h"
struct screen screen;
extern const u8 logo[];

static u32 color_of(u32 c) { return screen.red_first ? (c & 0xff00) | (c >> 16 & 0xff) | (c & 0xff) << 16 : c & 0xffffff; }

void window_fill(int x, int y, int w, int h, u32 color)
{
        if (x < 0) { w += x; x = 0; }
        if (y < 0) { h += y; y = 0; }
        if (w > (int)screen.wide - x) w = (int)screen.wide - x;
        if (h > (int)screen.high - y) h = (int)screen.high - y;
        color = color_of(color);
        for (; h > 0; h--, y++) {
                volatile u32 *p = (u32 *)screen.at + (u64)y * screen.line + x;
                for (int i = 0; i < w; i++)
                        p[i] = color;
        }
}

void window_show(void) { asm volatile("sfence"); }      // what was collected goes out

void draw_logo(void)                                    // it lies on its side, see picture.py
{
        u32 w = ((const u32 *)logo)[0], h = ((const u32 *)logo)[1], k = 1;
        while (w / k * 5 / 4 > screen.wide)             // smaller, if it has to be
                k++;
        int x0 = (screen.wide - w / k) / 2, y0 = (screen.high - h / k) / 2;
        window_fill(0, 0, screen.wide, screen.high, 0);
        for (u32 y = 0; y < h / k; y++)
                for (u32 x = 0; x < w / k; x++) {
                        u32 sum[3] = { 0, 0, 0 };
                        for (u32 i = 0; i < k * k; i++)
                                for (u32 j = 0; j < 3; j++)
                                        sum[j] += logo[8 + ((x * k + i / k) * h + y * k + i % k) * 3 + j];
                        window_fill(x0 + x, y0 + y, 1, 1, sum[0] / (k * k) | sum[1] / (k * k) << 8 | sum[2] / (k * k) << 16);
                }
        window_show();
}
