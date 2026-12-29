// SPDX-License-Identifier: GPL-2.0-only
// Programs: loading them, their rights, their time and their messages. The same on every
// machine. machine.h lists the few things that each machine does in its own way.
#include "machine.h"

static struct program programs[PROGRAMS];
static u32 has_it;                              // the program that has the finger, plus 1. 0 = nobody

static void empty(void *room, u32 bytes)
{
        for (u64 *m = room; bytes; bytes -= 8)
                *m++ = 0;
}

struct program *program(u32 n) { return n < PROGRAMS ? &programs[n] : 0; }

// end: the program is gone. First its card is stopped, then its memory may be used again
void end(u32 n)
{
        card_off(n);
        if (has_it == n + 1)
                has_it = 0;
        programs[n].state = NOTHING;
}

// load: 0, or in words why not. `given` is what the owner allows. A program gets what it
// asks for if every wish lies inside something given, and then only its wish. What is given
// is given once
const char *load(u32 n, const void *file, u32 bytes, const struct given *given, u32 count)
{
        struct program *p = &programs[n];
        const struct head *h = file;
        u32 where, taken = 0;
        const char *no = check(file, bytes, &where);
        end(n);
        p->wrong_at = where;
        if (no)
                return no;
        for (u32 i = 0; i < h->rights; i++) {
                const struct right *r = &rights_of(h)[i];
                u32 k = 0;
                while (k < count && !(!(taken >> k & 1) && given[k].right.kind == r->kind && r->a <= given[k].right.a && r->b <= given[k].right.b &&
                                      ((r->kind != POST && r->kind != CARD) || r->a == given[k].right.a)))
                        k++;
                if (k == count || k >= 32)
                        return "it asks for more than it is given";
                taken |= 1U << k;
                p->rights[i] = *r;
                p->x[i] = given[k].x;
                p->y[i] = given[k].y;
        }
        p->count = h->rights;
        u8 *memory = room_memory(n);
        empty(memory, MOST_MEMORY);                     // nothing is left of the one before
        empty(room_code(n), CODE_ROOM);
        for (u32 i = 0; i < h->constants; i++)
                memory[i] = constants_of(h)[i];
        u32 size = translate(h, room_code(n), CODE_ROOM, room_places(n));
        if (!size)
                return "its code is too large";
        code_changed(n);
        p->code = size;
        p->put = p->taken = p->asked = p->stopped = 0;
        p->used = 0;
        frame_new(n, &p->frame);
        for (u32 i = 0; i < p->count; i++)              // last, now nothing of the one before is left
                if (p->rights[i].kind == CARD && (no = card_on(n)))
                        return no;
        p->state = READY;
        return 0;
}

// send: a message for program n, if there is room for so many in its box. 0 = there is not,
// or the program is not there
int send(u32 n, const struct message *m, u32 room)
{
        struct program *p = program(n);
        if (!p || p->state == NOTHING || p->state >= OVER || p->put - p->taken + room > BOX)
                return 0;
        p->box[p->put++ % BOX] = *m;
        return 1;
}

static int hand_over(struct program *p, u32 n)          // the next message into its memory
{
        if (p->put == p->taken)
                return 0;
        const u8 *from = (const u8 *)&p->box[p->taken++ % BOX];
        for (u32 i = 0; i < sizeof(struct message); i++)
                room_memory(n)[p->place + i] = from[i];
        return 1;
}

// finger_at: x and y on the screen. A finger that leaves the window has let go for its
// program. There is always one place left in the box to tell it that
void finger_at(int down, u32 x, u32 y)
{
        struct message m = { 0, 0, 0, { 0 } };
        u32 to = 0;
        for (u32 n = 0; down && !to && n < PROGRAMS; n++) {
                struct program *p = &programs[n];
                for (u32 i = 0; p->state != NOTHING && p->state < OVER && i < p->count; i++)
                        if (p->rights[i].kind == WINDOW && x - p->x[i] < p->rights[i].a && y - p->y[i] < p->rights[i].b) {
                                to = n + 1;
                                m.x = x - p->x[i];
                                m.y = y - p->y[i];
                        }
        }
        if (has_it && has_it != to) {
                struct message over = { LET_GO, 0, 0, { 0 } };
                send(has_it - 1, &over, 1);
                has_it = 0;
        }
        if (!to)
                return;
        m.what = has_it ? MOVED : TOUCHED;
        if (send(to - 1, &m, 2))
                has_it = to;
}

static int inside(u64 address, u64 length) { return length <= MOST_MEMORY && address <= MOST_MEMORY - length; }

// answer: the program asked for something. Everything it says is checked again here
static const char *answer(struct program *p, u32 n)
{
        u64 *r = p->frame.r;
        u32 word = asked(&p->frame), slot = word & 0xff, question = word >> 8;
        if (word >> 16 || slot >= p->count)
                return "it has no such right";
        struct right *right = &p->rights[slot];
        p->asked++;
        if (right->kind >= CARD)
                return card_answer(p, n, right->kind << 8 | question);
        switch (right->kind << 8 | question) {
        case WORDS << 8 | WORDS_WRITE:
                if (!inside(r[0], r[1]))
                        return "these words are not in its memory";
                if (right->a <= HEAD || !r[1]) {
                        r[0] = 0;
                        return 0;
                }
                if (r[1] > right->a - HEAD)
                        r[1] = right->a - HEAD;         // the rest of what it may say
                right->a -= r[1] + HEAD;
                words(n, (const char *)room_memory(n) + r[0], r[1]);
                r[0] = r[1];
                return 0;
        case TIME << 8 | TIME_NOW:
                r[0] = now_us();
                return 0;
        case TIME << 8 | TIME_REST:
                p->state = RESTING;
                p->until = r[0] < 1UL << 40 ? now_us() + r[0] : ~0UL;
                r[0] = 0;
                return 0;
        case WINDOW << 8 | WINDOW_FILL: {
                u64 x = (u32)r[0], y = r[0] >> 32, w = (u32)r[1], h = r[1] >> 32;
                if (x > right->a || w > right->a - x || y > right->b || h > right->b - y)
                        return "this is outside its window";
                window_fill(p->x[slot] + x, p->y[slot] + y, w, h, r[2]);
                r[0] = 0;
                return 0;
        }
        case WINDOW << 8 | WINDOW_SHOW:
                window_show();
                r[0] = 0;
                return 0;
        case MAIL << 8 | MAIL_WAIT:
                if (!inside(r[0], sizeof(struct message)))
                        return "this place is not in its memory";
                p->waits = MAIL;
                p->place = r[0];
                if (hand_over(p, n)) {
                        r[0] = 1;
                        return 0;
                }
                p->until = (long)r[1] < 0 || r[1] >= 1UL << 40 ? ~0UL : now_us() + r[1];
                p->state = WAITING;
                return 0;
        case POST << 8 | POST_SEND:
                if (!inside(r[0], sizeof(struct message)))
                        return "this message is not in its memory";
                struct message m;
                for (u32 i = 0; i < sizeof m; i++)
                        ((u8 *)&m)[i] = room_memory(n)[r[0] + i];
                m.what = FROM_PROGRAM + n;              // nobody can pretend to be the screen
                r[0] = send(right->a, &m, 3);           // two places are left for a finger
                return 0;
        }
        return "the right does not cover this";
}

// turn: every program that can go on gets a piece of time. Says when the next one wants to
// be woken, in microseconds: 0 = one is still busy, ~0 = only a message can wake them
u64 turn(void)
{
        u64 next = ~0UL;
        for (u32 n = 0; n < PROGRAMS; n++) {
                struct program *p = &programs[n];
                u64 t = now_us();
                if (p->state == WAITING) {
                        u64 got = p->waits == MAIL ? (u64)hand_over(p, n) : card_hand_over(p, n);
                        if (got || t >= p->until) {
                                p->frame.r[0] = got;
                                p->state = READY;
                        }
                }
                if (p->state == RESTING && t >= p->until)
                        p->state = READY;
                if (p->state == FALLEN && t >= p->until)
                        start_again(n);
                for (u64 end = t + PIECE; p->state == READY && t < end;) {
                        const char *why = 0;
                        enum why w = enter(n, &p->frame, end);
                        u64 later = now_us();
                        p->used += later - t;
                        t = later;
                        if (w == ASKED)
                                why = killed(n) ? "the test ends it" : answer(p, n);
                        else if (w == ENDED)
                                p->state = OVER;
                        else if (w == REACHED)
                                why = "it reached for something it does not have";
                        if (why)
                                p->state = OVER;
                        if (p->state == OVER)           // before anybody hears of it
                                card_off(n);
                        if (why) {
                                p->stopped = 1;
                                gone(n, why, frame_step(n, &p->frame) - (w == ASKED));       // then it is one further already
                        } else if (p->state == OVER) {
                                gone(n, 0, 0);
                        }
                }
                if (p->state == READY)
                        next = 0;
                else if ((p->state == RESTING || p->state == WAITING || p->state == FALLEN) && p->until < next)
                        next = p->until;
        }
        for (u32 n = 0; n < PROGRAMS; n++)              // written to after its turn
                if (programs[n].state == WAITING && (programs[n].waits == MAIL ? programs[n].put != programs[n].taken : card_calls(&programs[n])))
                        next = 0;
        return next;
}
