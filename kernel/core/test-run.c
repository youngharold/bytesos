// SPDX-License-Identifier: GPL-2.0-only
// Tests of run.c on an imagined machine: the "programs" are functions of this file that ask
// for things. What matters is what the kernel answers, and what it must never do.
#include <stdio.h>
#include <string.h>
#include <stdlib.h>

#include "machine.h"

static u8 memory[PROGRAMS][MOST_MEMORY], code[PROGRAMS][CODE_ROOM];
static u32 places[PROGRAMS][MOST_STEPS + 1];
static u64 time_;
static char said[1000000];
static u32 letters, fills, bad;
static const char *last_word;
static enum why (*act[PROGRAMS])(u64 *r);

u8 *room_memory(u32 n) { return memory[n]; }
void *room_code(u32 n) { return code[n]; }
u32 *room_places(u32 n) { return places[n]; }
void code_changed(u32 n) { (void)n; }
void frame_new(u32 n, struct frame *f) { (void)n; memset(f, 0, sizeof *f); }
u32 frame_step(u32 n, const struct frame *f) { (void)n; (void)f; return 7; }
u32 asked(const struct frame *f) { return f->word; }
enum why enter(u32 n, struct frame *f, u64 end) { (void)end; time_ += 3; f->r[12] = (u64)f; return act[n](f->r); }
u64 now_us(void) { return time_; }
void print(const char *s) { letters += strlen(s); }
void hex(u64 n) { (void)n; }
void decimal(long n) { (void)n; }
void line(void) { letters++; }
void words(u32 n, const char *s, u32 l) { (void)n; memcpy(said, s, l); said[l] = 0; letters += l + 17; }
void gone(u32 n, const char *why, u32 step) { (void)n; (void)step; last_word = why ? why : "end"; }
void window_fill(int x, int y, int w, int h, u32 c) { (void)c; fills++; if (x < 100 || y < 100 || x + w > 150 || y + h > 120) { bad++; puts("WRONG: outside the window"); } }
void window_show(void) { }
void start_again(u32 n) { (void)n; }
u32 translate(const struct head *h, void *c, u32 room, u32 *at) { (void)h; (void)c; (void)room; at[0] = 0; at[1] = 4; return 4; }

#define FRAME(r) ((struct frame *)(r)[12])
static enum why ask(u64 *r, u32 slot, u32 question) { FRAME(r)->word = slot | question << 8; return ASKED; }
static void is(int good, const char *what) { if (!good) { bad++; printf("WRONG: %s\n", what); } }

static const char *begin(u32 n, u32 count, const struct right *wish, const struct given *given, u32 g)
{
        struct { struct head h; u8 rest[MOST_RIGHTS * sizeof(struct right) + 8]; } p = { { SIGN, count, 0, 1, 4096, 0 }, { 0 } };
        memcpy(p.rest, wish, count * sizeof *wish);
        last_word = 0;
        return load(n, &p, sizeof p.h + count * sizeof *wish + 8, given, g);
}

static u32 calls;
static enum why stop(u64 *r) { (void)r; return ENDED; }
static enum why empty_words(u64 *r) { r[0] = 0; r[1] = calls % 2; return calls++ < 100000 ? ask(r, 0, 0) : ENDED; }
static enum why listens(u64 *r) { if (calls++) memcpy(said, memory[0] + 64, 32), r[5] += r[0]; r[0] = 64; r[1] = ~0UL; return ask(r, 1, 0); }
static enum why waits(u64 *r) { r[0] = 64; r[1] = ~0UL; return ask(r, 0, 0); }
static enum why sleeps(u64 *r) { r[0] = 1000000; return ask(r, 0, TIME_REST); }
static enum why pretends(u64 *r)
{
        struct message m = { TOUCHED, 1, 1, { 0 } };
        memcpy(memory[1] + 64, &m, sizeof m);
        r[0] = 64;
        return calls++ < 50 ? ask(r, 0, 0) : ENDED;
}
static u64 one_x, one_w;
static enum why one_fill(u64 *r) { if (calls++) return ENDED; r[0] = one_x; r[1] = one_w; return ask(r, 0, 0); }

int main(void)
{
        const struct right window = { WINDOW, 50, 20, 0 }, mail = { MAIL, 0, 0, 0 }, post = { POST, 0, 0, 0 }, few = { WORDS, 100, 0, 0 }, clock = { TIME, 0, 0, 0 };
        const struct given g_window = { window, 100, 100 }, g_mail = { mail, 0, 0 }, g_post = { post, 0, 0 }, g_few = { few, 0, 0 }, g_clock = { clock, 0, 0 };

        // rights: not more than given, each only once
        act[0] = act[1] = act[2] = stop;
        struct right more = few; more.a = 101;
        is(!begin(0, 1, &few, &g_few, 1), "what is given can be had");
        is(!!begin(0, 1, &more, &g_few, 1), "one letter more is refused");
        is(!!begin(0, 2, (struct right[]){ few, few }, &g_few, 1), "the same twice is refused");
        is(!!begin(0, 1, &(struct right){ POST, 1, 0, 0 }, &g_post, 1), "another receiver is refused");
        is(!!begin(0, 1, &few, 0, 0), "nothing given, nothing had");

        // the log cannot be filled, neither with empty lines nor with short ones
        begin(0, 1, &few, &g_few, 1); act[0] = empty_words; calls = letters = 0;
        while (program(0)->state != OVER) turn();
        is(letters <= 100, "more in the log than allowed");

        // windows: every place and size, only those inside are drawn
        for (u32 i = 0; i < 30000; i++) {
                static const u32 odd[] = { 0, 1, 49, 50, 51, 19, 20, 21, 0x7fffffff, 0x80000000, 0xffffffff, 0xffffffce };
                u32 a = odd[rand() % 12], b = odd[rand() % 12], c = odd[rand() % 12], d = odd[rand() % 12], before = fills;
                int inside = (u64)a + c <= 50 && (u64)b + d <= 20;
                begin(0, 1, &window, &g_window, 1); act[0] = one_fill; calls = 0;
                one_x = a | (u64)b << 32; one_w = c | (u64)d << 32;
                turn();
                if ((fills != before) != inside) { is(0, "a window has the wrong border"); break; }
        }

        // nobody can pretend to be the screen, and there is always room for the end of a touch
        begin(0, 2, (struct right[]){ clock, mail }, (struct given[]){ g_clock, g_mail }, 2); act[0] = sleeps;
        begin(1, 1, &post, &g_post, 1); act[1] = pretends; calls = 0;
        turn();
        struct program *p = program(0);
        is(p->put - p->taken == BOX - 2, "two places are left for the screen");
        for (u32 i = p->taken; i != p->put; i++) is(p->box[i % BOX].what == FROM_PROGRAM + 1, "the kernel writes who sent it");

        // a finger: every touch ends, no matter how full the box is, and nobody hears of others
        struct right wm[] = { window, mail }; struct given gwm[] = { g_window, g_mail }, gwm2[] = { { window, 200, 100 }, g_mail };
        for (u32 round = 0; round < 500; round++) {
                is(!begin(0, 2, wm, gwm, 2) && !begin(1, 2, wm, gwm2, 2), "two with a window");
                act[0] = act[1] = sleeps;               // they never look into their box, so it stays full
                program(0)->state = program(1)->state = WAITING; program(0)->until = program(1)->until = ~0UL;
                int down[2] = { 0, 0 };
                for (u32 i = 0; i < 40; i++) {
                        u32 where = rand() % 4;
                        finger_at(where < 3, where == 0 ? 120 : where == 1 ? 220 : 500, 110);
                        for (u32 n = 0; n < 2; n++) {
                                struct program *q = program(n);
                                while (q->taken != q->put && (rand() % 3 || i == 39)) {
                                        u32 w = q->box[q->taken++ % BOX].what;
                                        is(w == TOUCHED ? !down[n] : down[n], "a touch in the wrong order");
                                        down[n] = w != LET_GO;
                                }
                        }
                }
                finger_at(0, 0, 0);
                for (u32 n = 0; n < 2; n++) {
                        struct program *q = program(n);
                        while (q->taken != q->put) { u32 w = q->box[q->taken++ % BOX].what; is(w == TOUCHED ? !down[n] : down[n], "a touch in the wrong order"); down[n] = w != LET_GO; }
                        is(!down[n], "a finger that never leaves");
                }
        }

        // a message is never left lying while everybody sleeps
        begin(0, 2, (struct right[]){ window, mail }, gwm, 2); begin(1, 0, 0, 0, 0); begin(2, 0, 0, 0, 0);
        act[0] = listens; act[1] = act[2] = stop; calls = 0;
        while (turn() == 0) ;
        finger_at(1, 120, 110); finger_at(1, 121, 110); finger_at(0, 0, 0);
        u32 rounds = 0;
        while (turn() == 0 && ++rounds < 20) ;
        is(program(0)->put == program(0)->taken && program(0)->frame.r[5] == 3, "a message was left lying");

        begin(0, 1, &mail, &g_mail, 1); begin(1, 1, &post, &g_post, 1); act[0] = waits; act[1] = pretends; calls = 49;
        is(turn() == 0, "written to after its turn, and nobody wakes it");

        printf(bad ? "%u WRONG\n" : "rights, words, windows, messages, fingers: all good\n", bad);
        return bad != 0;
}
