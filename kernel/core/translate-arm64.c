// SPDX-License-Identifier: GPL-2.0-only
// From checked steps to the code of a 64-bit ARM processor. Register n of the program is
// xn. x17 holds where its memory begins, x16 is a helper, x30 the way back. No step can
// name these three.
//
// An address is built as x17 + the lower 32 bits of a register + k. That is at most 6 GB
// away, and the 8 GB behind x17 belong to this program: its memory first, then nothing.
#include "program.h"

struct out { u32 *code, n, room; };

static void put(struct out *o, u32 w)
{
        if (o->n < o->room)
                o->code[o->n] = w;
        o->n++;
}

static void constant(struct out *o, u32 r, s32 k)       // xr = k with its sign
{
        u32 low = k & 0xffff, high = (u32)k >> 16;
        if (k >= 0) {
                put(o, 0xd2800000 | low << 5 | r);                      // movz
                if (high)
                        put(o, 0xf2a00000 | high << 5 | r);             // movk, 16 up
        } else {
                put(o, 0x92800000 | (~low & 0xffff) << 5 | r);          // movn: the rest is ones
                if (high != 0xffff)
                        put(o, 0xf2a00000 | high << 5 | r);
        }
}

u32 translate(const struct head *h, void *code, u32 room, u32 *at)
{
        static const u32 three[] = {                                    // xa = xb ? xc
                [ADD] = 0x8b000000, [SUB] = 0xcb000000, [MUL] = 0x9b007c00, [DIV] = 0x9ac00800,
                [AND] = 0x8a000000, [OR] = 0xaa000000, [XOR] = 0xca000000,
                [SHL] = 0x9ac02000, [SHR] = 0x9ac02400, [SAR] = 0x9ac02800,
        };
        static const u32 same[] = { [ADDK] = ADD, [MULK] = MUL, [ANDK] = AND, [ORK] = OR, [XORK] = XOR };
        static const u32 memory[] = {                                   // at x.. + wb
                [LOAD1] = 0x38604800, [LOAD2] = 0x78604800, [LOAD4] = 0xb8604800, [LOAD8] = 0xf8604800,
                [STORE1] = 0x38204800, [STORE2] = 0x78204800, [STORE4] = 0xb8204800, [STORE8] = 0xf8204800,
        };
        static const u8 when[] = { [IF_EQ] = 0, [IF_NE] = 1, [IF_LO] = 3, [IF_LS] = 9, [IF_LT] = 11, [IF_LE] = 13 };
        const struct step *s = steps_of(h);
        struct out o = { code, 0, room / 4 };

        put(&o, 0xd4000021);                                            // the way back of the first step: END
        for (u32 i = 0; i < h->steps; i++, s++) {
                u32 a = s->a, b = s->b, c = s->c;
                at[i] = o.n;
                switch (s->what) {
                case END:
                        put(&o, 0xd4000021);                            // svc 1
                        break;
                case SET:
                        constant(&o, a, s->k);
                        break;
                case HIGH:
                        put(&o, 0xf2c00000 | (s->k & 0xffff) << 5 | a);
                        put(&o, 0xf2e00000 | ((u32)s->k >> 16) << 5 | a);
                        break;
                case COPY:
                        put(&o, 0xaa0003e0 | b << 16 | a);
                        break;
                case ADD ... DIV: case AND ... SAR:
                        put(&o, three[s->what] | c << 16 | b << 5 | a);
                        break;
                case REST:                                              // b - b / c * c
                        put(&o, 0x9ac00800 | c << 16 | b << 5 | 16);
                        put(&o, 0x9b008000 | c << 16 | b << 10 | 16 << 5 | a);
                        break;
                case ADDK ... XORK:
                        if (s->what == ADDK && s->k >= 0 && s->k < 4096) {
                                put(&o, 0x91000000 | (u32)s->k << 10 | b << 5 | a);
                        } else if (s->what == ADDK && s->k < 0 && s->k > -4096) {
                                put(&o, 0xd1000000 | (u32)-s->k << 10 | b << 5 | a);
                        } else {
                                constant(&o, 16, s->k);
                                put(&o, three[same[s->what]] | 16 << 16 | b << 5 | a);
                        }
                        break;
                case SHLK:
                        put(&o, 0xd3400000 | (-s->k & 63) << 16 | (63 - s->k) << 10 | b << 5 | a);
                        break;
                case SHRK: case SARK:
                        put(&o, (s->what == SHRK ? 0xd340fc00 : 0x9340fc00) | (u32)s->k << 16 | b << 5 | a);
                        break;
                case LOAD1 ... STORE8: {
                        u32 base = 17, k = s->k;
                        if (k) {
                                if (k < 4096) {
                                        put(&o, 0x91000000 | k << 10 | 17 << 5 | 16);   // x16 = x17 + k
                                } else {
                                        constant(&o, 16, k);
                                        put(&o, 0x8b000000 | 16 << 16 | 17 << 5 | 16);
                                }
                                base = 16;
                        }
                        put(&o, memory[s->what] | b << 16 | base << 5 | a);
                        break;
                }
                case IF_EQ ... IF_LE:
                        put(&o, 0xeb00001f | b << 16 | a << 5);         // compare
                        put(&o, 0x54000000 | when[s->what]);            // where to: below
                        break;
                case GO:
                        put(&o, 0x14000000);
                        break;
                case CALL:
                        put(&o, 0xf81f0ffe);                            // keep the way back
                        put(&o, 0x94000000);
                        put(&o, 0xf84107fe);
                        break;
                case BACK:
                        put(&o, 0xd65f03c0);
                        break;
                case ASK:
                        put(&o, 0x52800010 | (b | c << 8) << 5);        // w16 = right and question
                        put(&o, 0xd4000001);                            // svc 0
                        break;
                }
        }
        at[h->steps] = o.n;
        if (o.n > o.room)
                return 0;
        s = steps_of(h);
        for (u32 i = 0; i < h->steps; i++, s++) {                       // now every place is known
                if (s->what < GO || s->what > CALL)
                        continue;
                u32 from = s->what == GO ? at[i] : at[i] + 1;
                s32 way = (s32)at[s->k] - (s32)from;
                o.code[from] |= s->what == GO || s->what == CALL ? way & 0x3ffffff : (way & 0x7ffff) << 5;
        }
        return o.n * 4;
}
