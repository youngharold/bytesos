// SPDX-License-Identifier: GPL-2.0-only
// The check: every step is one we know, every jump goes to a step that exists, every
// question is covered by a right, and the end is not run over. What a program does with
// its addresses cannot be seen here. The translation takes care of that: whatever number
// it uses, it lands in the program's own memory or in the nothing behind it.
#include "program.h"

static const u8 questions[KINDS] = { [WORDS] = 1, [TIME] = 2, [WINDOW] = 2, [MAIL] = 1, [POST] = 1, [CARD] = 8, [NET] = 2 };

// what a step uses: 1 a, 2 b, 4 c, 8 any number k, 16 k from 0 to 63, 32 k from 0 up, 64 k is a step
static const u8 uses[WHATS] = {
        [END] = 0, [SET] = 1 | 8, [HIGH] = 1 | 8, [COPY] = 1 | 2,
        [ADD ... SAR] = 1 | 2 | 4,
        [ADDK ... XORK] = 1 | 2 | 8, [SHLK ... SARK] = 1 | 2 | 16,
        [LOAD1 ... STORE8] = 1 | 2 | 32,
        [GO] = 64, [IF_EQ ... IF_LE] = 1 | 2 | 64,
        [CALL] = 64, [BACK] = 0,
        [ASK] = 128,
};

const char *check(const void *program, u32 bytes, u32 *where)
{
        const struct head *h = program;
        *where = 0;
        if (bytes < sizeof *h || h->sign != SIGN || h->spare)
                return "not a program";
        if (h->rights > MOST_RIGHTS || !h->steps || h->steps > MOST_STEPS || h->memory > MOST_MEMORY ||
            h->constants > h->memory || h->constants % 8)
                return "it is too large";
        if (bytes != sizeof *h + h->rights * sizeof(struct right) + h->constants + h->steps * sizeof(struct step))
                return "its length is wrong";
        const struct right *r = rights_of(h);
        for (u32 i = 0; i < h->rights; i++)
                if (!r[i].kind || r[i].kind >= KINDS)
                        return "it asks for a right that does not exist";

        const struct step *s = steps_of(h);
        for (u32 i = 0; i < h->steps; i++, s++) {
                *where = i;
                if (s->what >= WHATS)
                        return "there is no such step";
                if (s->what == ASK) {
                        if (s->a || s->k)
                                return "something is set that has no meaning";
                        if (s->b >= h->rights)
                                return "it has no such right";
                        if (s->c >= questions[r[s->b].kind])
                                return "the right does not cover this";
                        continue;
                }
                u32 u = uses[s->what];
                if ((u & 1 ? s->a >= REGISTERS : s->a) || (u & 2 ? s->b >= REGISTERS : s->b) ||
                    (u & 4 ? s->c >= REGISTERS : s->c))
                        return "there is no such register";
                if (u & 16 ? s->k < 0 || s->k > 63 : u & 32 ? s->k < 0 : u & 64 ? s->k < 0 || (u32)s->k >= h->steps : u & 8 ? 0 : s->k)
                        return u & 64 ? "it jumps to nowhere" : "the number is out of range";
        }
        s--;
        if (s->what != END && s->what != GO && s->what != BACK)
                return "it runs over its end";
        return 0;
}
