// SPDX-License-Identifier: GPL-2.0-only
// From checked steps to the code of a 64-bit x86 processor. r15 holds where the memory of
// the program begins, rax and rcx are helpers. No step can name these three, nor rsp.
//
// An address is built as r15 + the lower 32 bits of a register + k. That is at most 6 GB
// away, and the 8 GB behind r15 belong to this program: its memory first, then nothing.
#include "program.h"

enum { AX, CX, DX, BX, SP, BP, SI, DI, R15 = 15 };
static const u8 reg[REGISTERS] = { DI, SI, DX, BX, BP, 8, 9, 10, 11, 12, 13, 14 };

struct out { u8 *code; u32 n, room; };

static void put(struct out *o, u32 count, u64 bytes)    // the lowest byte first
{
        for (; count--; bytes >>= 8, o->n++)
                if (o->n < o->room)
                        o->code[o->n] = bytes;
}

// op between two registers of 64 bits: to ?= from
static void two(struct out *o, u8 op, u32 to, u32 from)
{
        put(o, 3, (0x48 | (from >> 3) << 2 | to >> 3) | op << 8 | (0xc0 | (from & 7) << 3 | (to & 7)) << 16);
}
static void move(struct out *o, u32 to, u32 from) { two(o, 0x89, to, from); }

static void constant(struct out *o, u32 to, s32 k)      // to = k with its sign
{
        put(o, 3, (0x48 | to >> 3) | 0xc7 << 8 | (0xc0 | (to & 7)) << 16);
        put(o, 4, (u32)k);
}

u32 translate(const struct head *h, void *code, u32 room, u32 *at)
{
        static const u8 simple[] = { [ADD] = 0x01, [SUB] = 0x29, [AND] = 0x21, [OR] = 0x09, [XOR] = 0x31 };
        static const u8 with_k[] = { [ADDK] = 0xc0, [ANDK] = 0xe0, [ORK] = 0xc8, [XORK] = 0xf0 };
        static const u8 shift[] = { [SHL] = 0xe0, [SHR] = 0xe8, [SAR] = 0xf8 };
        static const u8 shift_k[] = { [SHLK] = 0xe0, [SHRK] = 0xe8, [SARK] = 0xf8 };
        static const u8 when[] = { [IF_EQ] = 0x84, [IF_NE] = 0x85, [IF_LO] = 0x82, [IF_LS] = 0x86, [IF_LT] = 0x8c, [IF_LE] = 0x8e };
        const struct step *s = steps_of(h);
        struct out o = { code, 0, room };

        put(&o, 2, 0x41cd);                                     // the way back of the first step: END
        for (u32 i = 0; i < h->steps; i++, s++) {
                u32 a = reg[s->a], b = s->what == ASK ? 0 : reg[s->b], c = s->what == ASK ? 0 : reg[s->c];
                at[i] = o.n;
                switch (s->what) {
                case END:
                        put(&o, 2, 0x41cd);                     // int 0x41
                        break;
                case SET:
                        constant(&o, a, s->k);
                        break;
                case HIGH:
                        put(&o, 2, 0xb8 << 8 | 0x48);           // rax = k << 32
                        put(&o, 8, (u64)(u32)s->k << 32);
                        put(&o, 3, (0x45 & ~(a >> 3 ? 0u : 5u)) | 0x89 << 8 | (0xc0 | (a & 7) << 3 | (a & 7)) << 16);  // a = its lower half
                        two(&o, 0x09, a, AX);
                        break;
                case COPY:
                        move(&o, a, b);
                        break;
                case ADD: case SUB: case AND: case OR: case XOR:
                        move(&o, AX, b);
                        two(&o, simple[s->what], AX, c);
                        move(&o, a, AX);
                        break;
                case MUL:
                        move(&o, AX, b);
                        put(&o, 4, (0x48 | c >> 3) | 0x0f << 8 | 0xaf << 16 | (0xc0 | (c & 7)) << 24);
                        move(&o, a, AX);
                        break;
                case DIV: case REST:                            // not by zero: that would stop us
                        move(&o, AX, b);
                        move(&o, CX, c);
                        two(&o, 0x85, CX, CX);
                        put(&o, 2, (s->what == DIV ? 9 : 12) << 8 | 0x74);     // zero: over the next steps
                        put(&o, 1, 0x52);                       // keep rdx
                        put(&o, 2, 0xd231);
                        put(&o, 3, 0xf1f748);                   // rax, and rdx what is left
                        if (s->what == REST)
                                move(&o, AX, DX);
                        put(&o, 1, 0x5a);
                        put(&o, 2, (s->what == DIV ? 3 : 0) << 8 | 0xeb);
                        put(&o, 3, s->what == DIV ? 0xc03148 : 0x001f0f);       // x / 0 = 0, x % 0 = x
                        move(&o, a, AX);
                        break;
                case SHL: case SHR: case SAR:
                        move(&o, AX, b);
                        move(&o, CX, c);
                        put(&o, 3, 0x48 | 0xd3 << 8 | shift[s->what] << 16);
                        move(&o, a, AX);
                        break;
                case ADDK: case ANDK: case ORK: case XORK:
                        if (a != b)
                                move(&o, a, b);
                        put(&o, 3, (0x48 | a >> 3) | 0x81 << 8 | (with_k[s->what] | (a & 7)) << 16);
                        put(&o, 4, (u32)s->k);
                        break;
                case MULK:
                        put(&o, 3, (0x48 | (a >> 3) << 2 | b >> 3) | 0x69 << 8 | (0xc0 | (a & 7) << 3 | (b & 7)) << 16);
                        put(&o, 4, (u32)s->k);
                        break;
                case SHLK: case SHRK: case SARK:
                        if (a != b)
                                move(&o, a, b);
                        put(&o, 4, (0x48 | a >> 3) | 0xc1 << 8 | (shift_k[s->what] | (a & 7)) << 16 | (u32)s->k << 24);
                        break;
                case LOAD1 ... STORE8: {
                        put(&o, 3, (0x40 | (b >> 3) << 2) | 0x89 << 8 | (0xc0 | (b & 7) << 3) << 16);   // eax = lower half of b
                        u32 big = s->what == LOAD8 || s->what == STORE8, rex = 0x41 | big << 3 | (a >> 3) << 2;
                        if (s->what == STORE2)
                                put(&o, 1, 0x66);
                        put(&o, 1, rex);
                        if (s->what == LOAD1 || s->what == LOAD2)
                                put(&o, 2, s->what == LOAD1 ? 0xb60f : 0xb70f);
                        else
                                put(&o, 1, s->what < STORE1 ? 0x8b : s->what == STORE1 ? 0x88 : 0x89);
                        put(&o, 2, (0x84 | (a & 7) << 3) | 0x07 << 8);          // [r15 + rax + k]
                        put(&o, 4, (u32)s->k);
                        break;
                }
                case IF_EQ ... IF_LE:
                        two(&o, 0x39, a, b);
                        put(&o, 6, 0x0f | when[s->what] << 8);
                        break;
                case GO:
                        put(&o, 5, 0xe9);
                        break;
                case CALL:
                        put(&o, 5, 0xe8);
                        break;
                case BACK:
                        put(&o, 1, 0xc3);
                        break;
                case ASK:
                        put(&o, 1, 0xb8);                       // eax = right and question
                        put(&o, 4, s->b | (u32)s->c << 8);
                        put(&o, 2, 0x40cd);                     // int 0x40
                        break;
                }
        }
        at[h->steps] = o.n;
        if (o.n > o.room)
                return 0;
        s = steps_of(h);
        for (u32 i = 0; i < h->steps; i++, s++) {               // now every place is known
                if (s->what < GO || s->what > CALL)
                        continue;
                u32 way = at[s->k] - at[i + 1];
                for (u32 j = 0; j < 4; j++)
                        o.code[at[i + 1] - 4 + j] = way >> 8 * j;
        }
        return o.n;
}
