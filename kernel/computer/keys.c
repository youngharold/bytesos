// SPDX-License-Identifier: GPL-2.0-only
// The old keyboard chip (i8042). Built-in keyboards hang on it, most built-in touchpads too:
// they speak like a mouse with three bytes for a message. Space or Enter is a finger in the
// middle of the button, so is the mouse button where the arrow stands. Esc ends everything.
#include "pc.h"
#define DATA 0x60
#define ASK  0x64                               // reads: 1 = a byte is there, 2 = busy, 0x20 = it is from the mouse
static u32 there, mouse, called, missed, silent, put, taken;
static u16 ring[64];

static int ready(u32 bit, u32 value)            // wait 50 ms at most. A BIOS that only imitates the chip can be slow
{
        for (u64 end = now_us() + 50000;;) {
                if ((in(ASK) & bit) == value)
                        return 1;
                if (now_us() > end)
                        return 0;
        }
}

static void tell(u16 port, u8 v) { ready(2, 0); out(port, v); }
static int answer(void) { return ready(1, 1) ? in(DATA) : -1; }
static void empty(void) { for (u32 i = 0; i < 64 && in(ASK) & 1; i++) in(DATA); }

static int asked_for(u8 what, int to_mouse)     // 0xfa = it has understood
{
        if (to_mouse)
                tell(ASK, 0xd4);
        tell(DATA, what);
        for (u32 i = 0; i < 4; i++) {
                int a = answer();
                if (a == 0xfa || a < 0)
                        return a == 0xfa;
        }
        return 0;
}

void keys_on(void)
{
        if (in(ASK) == 0xff) {
                print("keys         no old keyboard chip\n");
                return;
        }
        tell(ASK, 0xad);                        // both silent while we look
        tell(ASK, 0xa7);
        empty();
        tell(ASK, 0x20);
        int how = answer();
        if (how < 0) {
                print("keys         the keyboard chip does not answer\n");
                return;
        }
        tell(ASK, 0x60);
        tell(DATA, (how & ~0x30) | 0x43);       // both on, both call, the keys in their oldest numbers
        tell(ASK, 0xae);
        tell(ASK, 0xa8);
        there = 1;
        int keyboard = asked_for(0xf4, 0);
        mouse = asked_for(0xf6, 1) && asked_for(0xf4, 1);
        empty();
        if (computer.lines) {
                line_on(computer.key, KEYS);
                line_on(computer.mouse, KEYS);
        }
        print("keys         "); print(keyboard ? "a keyboard" : "no keyboard"); print(mouse ? ", a mouse or touchpad" : ", no mouse"); line();
}

static void take(void)
{
        for (u32 s, i = 0; there && i < 16 && (s = in(ASK)) & 1 && s != 0xff; i++) {
                u16 v = in(DATA) | (s & 0x20) << 3;
                if (put - taken < 64)
                        ring[put++ % 64] = v;
        }
}

void keys_called(void) { called = 1; silent = 0; take(); }
int keys_wait(void) { return put != taken; }
u64 keys_nap(void) { return there && (silent || !computer.lines) ? 10000 : 1000000; }   // look by ourselves when nobody calls

// keys_look: what was pressed since the last time. x, y: the middle of the button. 1 = Esc
int keys_look(int x, int y)
{
        static u8 part[3];
        static u32 parts, down, held;
        static int mx = -1, my;
        static u64 last;
        u32 before = put;
        take();
        if (put != before && !called && !silent && ++missed == 3) {
                silent = 1;
                print("the keyboard does not call, we look every 10 ms\n");
        }
        while (taken != put) {
                u32 v = ring[taken++ % 64];
                if (v < 0x100) {
                        if (v == 0x01)
                                return 1;
                        if ((v == 0x39 || v == 0x1c) && !down) {
                                down = 1;
                                finger_at(1, x, y);
                        } else if (v == 0xb9 || v == 0x9c) {
                                down = 0;
                                finger_at(0, 0, 0);
                        }
                        continue;
                }
                u64 t = now_us();
                if (t - last > 100000)          // the rest of a message comes at once. If not, a byte was lost
                        parts = 0;
                last = t;
                if (!parts && (v & 0xc8) != 8)  // the first byte always has this bit, and no answer of the chip fits
                        continue;
                part[parts++] = v;
                if (parts < 3)
                        continue;
                parts = 0;
                if (mx < 0) {
                        mx = screen.wide / 2;
                        my = screen.high / 2;
                }
                mx += part[1] - (part[0] << 4 & 0x100);
                my -= part[2] - (part[0] << 3 & 0x100);
                mx = mx < 0 ? 0 : mx >= (int)screen.wide ? (int)screen.wide - 1 : mx;
                my = my < 0 ? 0 : my >= (int)screen.high ? (int)screen.high - 1 : my;
                arrow(mx, my);
                if (part[0] & 1)
                        finger_at(1, mx, my);
                else if (held)
                        finger_at(0, 0, 0);
                held = part[0] & 1;
        }
        return 0;
}
