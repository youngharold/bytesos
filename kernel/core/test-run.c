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
static u32 stubborn; static void refuses(void);
u64 now_us(void) { if (stubborn) refuses(); return time_; }
void print(const char *s) { letters += strlen(s); }
void hex(u64 n) { (void)n; }
void decimal(long n) { (void)n; }
void line(void) { letters++; }
void words(u32 n, const char *s, u32 l) { (void)n; memcpy(said, s, l); said[l] = 0; letters += l + 17; }
static u32 falls, again;                        // falls: whoever is stopped shall be started again after 500 us
void gone(u32 n, const char *why, u32 step)
{
        (void)step; last_word = why ? why : "end";
        if (falls) { program(n)->state = FALLEN; program(n)->until = time_ + 500; }
}
void start_again(u32 n) { if (time_ < program(n)->until) { bad++; puts("WRONG: too early"); } again++; end(n); }
void window_fill(int x, int y, int w, int h, u32 c) { (void)c; fills++; if (x < 100 || y < 100 || x + w > 150 || y + h > 120) { bad++; puts("WRONG: outside the window"); } }
void window_show(void) { }

// An imagined card. It is only memory, and after each question of its driver we look at what a
// card would read there: every address must lie in the memory of the driver
static struct { u32 of_its, its, of_ours, ours; u16 none, rings; u8 state, change; u16 ring, size, signal, on, call; u64 table, list, back; } __attribute__((packed, aligned(8))) registers;
static u32 own[2], calls_it[1], reaches, looked, marked;  // marked: its driver has written something, and still has it
static void refuses(void) { registers.state = 1; time_ += 1000; }       // the card does not forget
static struct { const struct { u64 at; u32 length; u16 how, next; } *table; const u16 *list; u64 back; } seen[2];
static void may_reach(int yes) { if (!yes && marked && memory[2][MOST_MEMORY - 1] != 0x55) { bad++; puts("WRONG: the memory was emptied before the card was stopped"); } marked = 0; reaches = yes; if (!yes) memset(seen, 0, sizeof seen); }
static void card_looks(u32 n)
{
        u64 from = (u64)memory[n], to = from + MOST_MEMORY;
        if (registers.on) {
                registers.on = 0;
                if (registers.size != BUFFERS) { bad++; puts("WRONG: the card has another number of places"); }
                registers.size = 256;
                if (registers.ring < 2 && seen[registers.ring].table) { bad++; puts("WRONG: the buffers move while the card has them"); }
                if (registers.ring > 1) { bad++; puts("WRONG: a ring that we do not know"); return; }
                memcpy(&seen[registers.ring].table, &registers.table, 8);
                memcpy(&seen[registers.ring].list, &registers.list, 8);
                seen[registers.ring].back = registers.back;
        }
        for (u32 q = 0; q < 2; q++) {
                if (!seen[q].table) continue;
                looked++;
                if (seen[q].back < from || seen[q].back + 6 + 8 * BUFFERS > to) { bad++; puts("WRONG: the card writes what it is done with outside"); }
                for (u32 i = 0; i < BUFFERS; i++) {
                        u64 a = seen[q].table[i].at;
                        if (a < from || a + BUFFER > to || seen[q].table[i].length > BUFFER || seen[q].table[i].how & ~2) { bad++; puts("WRONG: the card reaches outside"); return; }
                        if (seen[q].list[2 + i] >= BUFFERS) { bad++; puts("WRONG: the card reads behind its table"); return; }
                }
        }
        if (registers.ours & ~(registers.of_ours == 1 ? 1U : registers.of_ours ? 0U : 0x10020U)) { bad++; puts("WRONG: the card may do something that we do not know"); }
        registers.ours = 0;
}
u32 translate(const struct head *h, void *c, u32 room, u32 *at)
{
        (void)h; (void)room; at[0] = 0; at[1] = 4;
        if (reaches && c == code[2]) { bad++; puts("WRONG: a new program, and the card still reaches its memory"); }
        return 4;
}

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
static u32 chosen, forgets;
static enum why drives(u64 *r)
{
        static const u64 odd[] = { 0, 1, 2, 31, 32, 33, 2047, 2048, 2049, 4096, 65536, MOST_MEMORY - RING_ROOM, MOST_MEMORY - RING_ROOM + 1, MOST_MEMORY - RING_ROOM + 2048, MOST_MEMORY, 0xffffffff, 1UL << 32, 1UL << 63, ~0UL, -2048UL, 0xfff, 0x1000, 0x1007 };
        memory[2][MOST_MEMORY - 1] = 0x55; marked = 1;
        if (forgets) memset(seen, 0, sizeof seen), forgets = 0;
        card_looks(2);
        if (!calls--) return ENDED;
        u32 question = (u32[]){ 0, 1, 1, 2, 2, 3, 3, 3, 3, 4, 5, 6, 7 }[rand() % 13], sane = rand() % 16;      // mostly something that could be right
        if (sane && question == CARD_RING && seen[1].table) question = CARD_OFFER;
        if (sane && question > CARD_RING && question < CARD_WAIT && !seen[0].table) question = CARD_RING;
        for (u32 i = 0; i < 3; i++) r[i] = odd[rand() % 23];
        if (sane) switch (question) {
        case CARD_LOOK: r[0] = rand() % 8 * 4 | (rand() % 2) << 12; r[1] = 4; if (r[0] > 0x1004) r[0] = 0x1004; break;
        case CARD_SET: r[0] = (u32[]){ 0, 8, 8, 12, 12, 20 }[rand() % 6]; if (r[0] == 8) chosen = 1; if (r[0] == 12 && !chosen) r[0] = 0; r[1] = r[0] == 20 ? 1 : 4; r[2] = r[0] == 12 ? (registers.of_ours ? 1 : 0x20) : rand() % 2; if (sane == 1) r[2] = 1U << rand() % 32; if (r[0] == 20 && !(r[2] & 255)) forgets = 1, chosen = 0; break;
        case CARD_RING: r[0] = !!seen[0].table; r[1] = rand() % (sane == 1 ? 130 : 96) * 2048; break;
        case CARD_OFFER: r[0] = seen[1].table ? rand() % 2 : 0; r[1] = rand() % (sane == 1 ? 33 : 32); r[2] = sane == 1 ? 2047 + rand() % 3 : 1 + rand() % 2048; break;
        case CARD_CALL: r[0] = 0; break;
        case CARD_WAIT: r[1] = 1; break;
        case CARD_UP: r[0] = 100; r[1] = 6; break;
        case CARD_DOWN: r[0] = 100;
        }
        return ask(r, 0, question);
}
static enum why speaks(u64 *r) { r[0] = 0; r[1] = calls % 2 ? 1 : 60; return ask(r, 0, calls % 2 ? NET_WAIT : NET_SEND); }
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

        // a card and a driver that asks for anything: whatever it does, the card stays in its memory
        const struct right drive = { CARD, 0, 0, 0 }, net = { NET, 0, 0, 0 };
        const struct given g_drive = { drive, 0, 0 }, g_net = { net, 0, 0 };
        is(!!begin(2, 1, &drive, &g_drive, 1), "a card that is not there");
        card_found(&(struct card){ { (u8 *)&registers, (u8 *)own, (u8 *)calls_it }, { sizeof registers, sizeof own, sizeof calls_it }, 0, may_reach });
        registers.size = 256;
        is(!!begin(2, 1, &(struct right){ CARD, 1, 0, 0 }, &g_drive, 1), "another card than the one given");
        is(!begin(2, 1, &drive, &g_drive, 1), "the card that is given");
        is(!!begin(1, 1, &drive, &g_drive, 1), "two drivers for one card");
        end(1);
        act[0] = speaks; act[2] = drives; u32 stopped = 0;
        is(!begin(0, 1, &net, &g_net, 1), "the one that speaks");
        for (u32 i = 0; i < 20000 && !bad; i++) {
                registers.ours = registers.of_ours = registers.on = 0;
                if (begin(2, 1, &drive, &g_drive, 1)) { is(0, "the next driver gets the card"); break; }
                is(reaches, "its card may reach the memory");
                calls = 60; chosen = forgets = 0;
                for (u32 k = 0; k < 200 && program(2)->state != OVER; k++) { time_ += 5; if (rand() % 3 == 0) card_called(); turn(); }
                stopped += program(2)->stopped;
                if (program(2)->state != OVER) {
                        if (rand() % 2) continue;       // the next one is loaded over it
                        end(2);
                }
                is(!reaches, "its driver is gone, and the card still reaches the memory");
        }
        if (!bad) printf("a driver that asks for anything: 20000 times, %u of them stopped, %u looks of the card\n", stopped, looked);
        is(looked > 100000 && stopped > 10000, "the driver did too little");

        // one that falls: started again when its time has come, and nobody can write to it meanwhile
        begin(0, 1, &mail, &g_mail, 1); begin(1, 0, 0, 0, 0); act[0] = waits; act[1] = stop; end(2);
        struct right wrong = clock; begin(1, 1, &wrong, &g_clock, 1); act[1] = pretends; calls = 0; falls = 1; again = 0;
        turn();
        while (program(1)->state == WAITING || program(1)->state == RESTING) { time_ += 1000; turn(); }
        is(program(1)->state == OVER || program(1)->state == FALLEN, "it should have fallen");
        program(1)->state = FALLEN; program(1)->until = time_ + 500;
        struct message m = { 0, 0, 0, { 0 } };
        is(!send(1, &m, 1), "a message for one that has fallen");
        u64 when = turn();
        is(!again && when == program(1)->until, "it is not woken for the one that has fallen");
        time_ = when; turn();
        is(again == 1, "it is not started again");
        falls = 0;

        // a card that does not forget is never given to anybody again, and reaches nothing
        act[2] = drives; calls = 5;
        is(!begin(2, 1, &drive, &g_drive, 1), "the card for the last time");
        stubborn = 1; end(2); stubborn = 0; registers.state = 0;
        is(!reaches && !card_there() && !!begin(2, 1, &drive, &g_drive, 1), "a card that does not stop");

        printf(bad ? "%u WRONG\n" : "rights, words, windows, messages, fingers, a card: all good\n", bad);
        return bad != 0;
}
