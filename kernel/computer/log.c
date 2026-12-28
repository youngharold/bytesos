// SPDX-License-Identifier: GPL-2.0-only
// The log goes out of the first serial port, 115200 bits in a second. With TRY it is on the
// screen as well, in the lower half: a real old computer rarely has such a port.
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

#ifdef TRY
static char text[64][160];                      // what is on the screen. More does not fit into it
static u32 row, column, rows, columns;

static void keep(char c)
{
        if (column == (columns ? columns : 78) || c == '\n') {
                column = c == '\n' ? 0 : 2;             // a line that goes on does not look like a new one
                if (++row == (rows ? rows : 64)) {
                        row--;
                        for (u32 r = 0; r < row; r++)           // everything goes up by one
                                for (u32 i = 0; i < 160; i++) {
                                        if (rows && text[r][i] != text[r + 1][i])
                                                letter(8 + i * 8, screen.high - (rows - r) * 16, text[r + 1][i]);
                                        text[r][i] = text[r + 1][i];
                                }
                        for (u32 i = 0; i < 160; i++) {
                                if (rows && text[row][i])
                                        letter(8 + i * 8, screen.high - 16, 0);
                                text[row][i] = 0;
                        }
                }
        }
        if (c == '\n')
                return;
        text[row][column] = c;
        if (rows)
                letter(8 + column * 8, screen.high - (rows - row) * 16, c);
        column++;
}

void log_shown(void)
{
        u32 most = screen.high / 32 < 64 ? screen.high / 32 : 64;
        columns = screen.wide / 8 - 2 < 160 ? screen.wide / 8 - 2 : 160;
        for (; row >= most; row--)              // only the end of what came before has room
                for (u32 r = 0; r < row; r++)
                        for (u32 i = 0; i < 160; i++)
                                text[r][i] = text[r + 1][i];
        rows = most;
        for (u32 r = 0; r <= row; r++)
                for (u32 i = 0; i < 160 && text[r][i]; i++)
                        letter(8 + i * 8, screen.high - (rows - r) * 16, text[r][i]);
}
#else
static void keep(char c) { (void)c; }
void log_shown(void) { }
#endif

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
                keep(*s);
        }
#ifdef TRY
        if (rows)
                window_show();
#endif
}

void hex(u64 n)                                 // at least 8 digits
{
        for (int i = n >> 32 ? 60 : 28; i >= 0; i -= 4)
                print((char[]){ "0123456789abcdef"[n >> i & 15], 0 });
}

void line(void) { print("\n"); }
