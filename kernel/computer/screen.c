// SPDX-License-Identifier: GPL-2.0-only
// The screen, as the firmware or the loader set it up: 2, 3 or 4 bytes for a dot.
#include "pc.h"
struct screen screen;
extern const u8 logo[];
static int ax, ay;                              // the arrow, and what is below it
static enum { NEVER, HIDDEN, SHOWN } shown;
#define ARROW 14
static u32 below[ARROW * ARROW];

static u32 color_of(u32 c)
{
        u32 v = 0;
        for (u32 i = 0; i < 3; i++)
                v |= (c >> (16 - 8 * i) & 255) >> (8 - screen.bits[i]) << screen.place[i];
        return v;
}

static volatile u8 *dot(u32 x, u32 y) { return screen.at + (u64)y * screen.line + x * screen.bytes; }

static void put(volatile u8 *p, u32 v)
{
        if (screen.bytes == 4) {
                *(volatile u32 *)p = v;
        } else if (screen.bytes == 2) {
                *(volatile u16 *)p = v;
        } else {
                p[0] = v;
                p[1] = v >> 8;
                p[2] = v >> 16;
        }
}

static void each_of_arrow(int show)             // draws it, or puts back what was there
{
        for (int y = 0; y < ARROW; y++)
                for (int x = 0; x <= y * 2 / 3; x++) {
                        if (ax + x >= (int)screen.wide || ay + y >= (int)screen.high)
                                continue;
                        volatile u8 *p = dot(ax + x, ay + y);
                        u32 *b = &below[y * ARROW + x];
                        if (show) {
                                *b = 0;
                                for (u32 i = 0; i < screen.bytes; i++)
                                        *b |= (u32)p[i] << 8 * i;
                        }
                        put(p, !show ? *b : color_of(x == 0 || x == y * 2 / 3 || y == ARROW - 1 ? 0x606060 : 0xffffff));
                }
        shown = show ? SHOWN : HIDDEN;
}

void arrow(int x, int y)
{
        if (shown == SHOWN)
                each_of_arrow(0);
        ax = x;
        ay = y;
        each_of_arrow(1);
        window_show();
}

static void hide(int x, int y, int w, int h)      // the arrow, if it is in there
{
        if (shown == SHOWN && x < ax + ARROW && ax < x + w && y < ay + ARROW && ay < y + h)
                each_of_arrow(0);
}

void window_fill(int x, int y, int w, int h, u32 color)
{
        if (x < 0) { w += x; x = 0; }
        if (y < 0) { h += y; y = 0; }
        if (w > (int)screen.wide - x) w = (int)screen.wide - x;
        if (h > (int)screen.high - y) h = (int)screen.high - y;
        hide(x, y, w, h);
        color = color_of(color);
        for (; h > 0; h--, y++) {
                volatile u8 *p = dot(x, y);
                for (int i = 0; i < w; i++, p += screen.bytes)
                        put(p, color);
        }
}

void window_show(void)                          // what was collected goes out
{
        if (shown == HIDDEN)
                each_of_arrow(1);
        asm volatile("sfence");
}

#ifdef TRY
extern const u8 letters[];                      // see letters.py
void letter(u32 x, u32 y, char c)
{
        hide(x, y, 8, 16);
        const u8 *from = letters + ((u32)(c - 32) < 95 ? c - 32 : 0) * 128;
        for (u32 i = 0; i < 128; i++)
                put(dot(x + i % 8, y + i / 8), color_of(from[i] * 0x10101));
}
#define ROOM (screen.high - screen.high / 32 * 16)      // for logo and button. Below them is the log
#else
#define ROOM screen.high
#endif

void button_place(u32 *x, u32 *y)               // 400 x 160 dots. On a small screen it is at the lower end
{
        *x = (screen.wide - 400) / 2;
        *y = ROOM * 25 / 36;
        if (*y + 168 > ROOM)
                *y = ROOM - 168;
}

static void draw_logo(void)                     // it lies on its side, see picture.py
{
        u32 w = ((const u32 *)logo)[0], h = ((const u32 *)logo)[1], k = 1, x, y, room;
        button_place(&x, &room);
        while (w / k * 5 / 4 > screen.wide || h / k + 16 > room)        // smaller, if it has to be
                k++;
        y = (ROOM - h / k) / 2;                         // in the middle, if the button leaves it there
        if (y + h / k + 8 > room)
                y = (room - h / k) / 2;
        x = (screen.wide - w / k) / 2;
        window_fill(0, 0, screen.wide, screen.high, 0);
        for (u32 v = 0; v < h / k; v++)
                for (u32 u = 0; u < w / k; u++) {
                        u32 sum[3] = { 0, 0, 0 };
                        for (u32 i = 0; i < k * k; i++)
                                for (u32 j = 0; j < 3; j++)
                                        sum[j] += logo[8 + ((u * k + i / k) * h + v * k + i % k) * 3 + j];
                        put(dot(x + u, y + v), color_of(sum[0] / (k * k) | sum[1] / (k * k) << 8 | sum[2] / (k * k) << 16));
                }
        window_show();
}

int screen_on(void)
{
        print("screen       "); decimal(screen.wide); print(" x "); decimal(screen.high);
        print(" at "); hex((u64)screen.at); print(", "); decimal(screen.bytes); print(" bytes for a dot\n");
        u32 fits = screen.at && screen.wide >= 640 && screen.high >= 400 && screen.bytes >= 2 && screen.bytes <= 4 && screen.line >= screen.wide * screen.bytes;
        for (u32 i = 0; i < 3; i++)
                fits &= screen.bits[i] && screen.bits[i] <= 8 && screen.place[i] + screen.bits[i] <= 8 * screen.bytes;
        if (!fits) {
                print("WE CANNOT USE THIS SCREEN\n");
                return 0;
        }
        draw_logo();
        log_shown();
        return 1;
}
