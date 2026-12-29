// SPDX-License-Identifier: GPL-2.0-only
// The first programs, and what the owner allows them. The same on every machine.
#include "machine.h"

#define FILE(name) name, (u32)(name##_end - name)
extern const u8 button[], button_end[], counter[], counter_end[], sums[], sums_end[], bad[], bad_end[];

#define DRIVER 3                                // the program that drives the network card, and
#define TALK   4                                // the one that speaks through it

// What the owner allows. One day the owner says it, today it is written here
static const struct given for_counter[] = { { { MAIL, 0, 0, 0 }, 0, 0 }, { { WORDS, 4000, 0, 0 }, 0, 0 } };
static const struct given for_guest[] = {
        { { WORDS, 100, 0, 0 }, 0, 0 }, { { TIME, 0, 0, 0 }, 0, 0 }, { { WINDOW, 100, 100, 0 }, 100, 100 },
};

static int start_program(u32 n, const void *file, u32 bytes, const struct given *given, u32 count)
{
        u64 t = now_us();
        const char *no = load(n, file, bytes, given, count);
        t = now_us() - t;
        print("program "); decimal(n);
        if (no) {
                print(" refused at step "); decimal(program(n)->wrong_at); print(": "); print(no);
        } else {
                print(" checked and translated in "); decimal(t); print(" us, ");
                decimal(program(n)->code); print(" bytes of code");
        }
        line();
        return !no;
}
#define START(n, name, given) start_program(n, FILE(name), given, sizeof given / sizeof *given)

void programs_start(u32 x, u32 y)               // where the button is on the screen
{
        const struct given for_button[] = {
                { { WINDOW, 400, 160, 0 }, x, y }, { { MAIL, 0, 0, 0 }, 0, 0 }, { { POST, 1, 0, 0 }, 0, 0 },
        };
        START(1, counter, for_counter);
        START(0, button, for_button);
}

// The driver of the network card is a program like any other. If it falls, it is started again.
// Who speaks through the card does not notice more than a few lost packets, and those are
// lost on every network now and then
static struct { const void *file; u32 bytes, keep, times, in_vain, falls; u64 began, since; } driver;
#if PROGRAMS > 3
extern const u8 network[], network_end[], talk[], talk_end[];
static const struct given for_driver[] = { { { CARD, 0, 0, 0 }, 0, 0 } };
static const struct given for_talk[] = { { { NET, 0, 0, 0 }, 0, 0 }, { { WORDS, 2000, 0, 0 }, 0, 0 } };

static int start_driver(const void *file, u32 bytes, u32 keep)
{
        driver.file = file;
        driver.bytes = bytes;
        driver.keep = keep;
        driver.in_vain = driver.falls = 0;
        driver.began = driver.since = now_us();
        return start_program(DRIVER, file, bytes, for_driver, 1);
}

void programs_net(void)
{
        if (!card_there())
                return;
        start_driver(FILE(network), 1);
        START(TALK, talk, for_talk);
}

#ifdef KILL
#ifndef SEED
#define SEED 1
#endif
// KILL times, as soon as a file is on its way. Every other time in its start, which has 54
// questions: at each of them once, only the 32 equal ones that offer buffers are not all taken.
// In between at any moment later. Between two questions nothing that it does can be seen from
// outside, so it does not matter when exactly it is ended there
int killed(u32 n)
{
        static u32 begun, times, left = 1, any = SEED;
        const struct frame *f = &program(n)->frame;
        if (n != DRIVER || times == KILL)
                return 0;
        if (!begun && asked(f) >> 8 == CARD_UP && f->r[1] > 1000) {
                begun = 1;
                print("this transfer has begun\n");
        }
        if (!begun || --left)
                return 0;
        any = any * 1103515245 + 12345;
        times++;
        u32 start = times / 2 % 50 + 1;
        left = times % 2 ? (start <= 14 ? start : start + 4) : 55 + (any >> 16) % 200;
        if (times == KILL)
                print("now it was the last time\n");
        return 1;
}
#endif

void start_again(u32 n)
{
        driver.times++;
        driver.began = now_us();
        start_program(n, driver.file, driver.bytes, for_driver, 1);
}
#else
void programs_net(void) { }
void start_again(u32 n) { (void)n; }
#endif

void programs_speed(void)                       // the same work as a program, and in C
{
        u64 t = now_us(), x = 1;
        for (u64 i = 0; i < 10000000; i++) {
                x = (x * 25 + 13) ^ i;
                if ((long)x < (long)i)
                        x += 3;
                asm volatile("" : "+r"(x));     // each round for itself, like the program
        }
        t = now_us() - t;
        print("the same in C takes "); decimal(t); print(" us\n");
        if (START(2, sums, for_guest))
                while (program(2)->state != OVER)
                        turn();
        print(*(u64 *)(room_memory(2) + 1024) == x ? "both have the same result\n" : "THE RESULTS DIFFER\n");
        end(2);
}

void programs_harm(void)                        // each of these must be refused or stopped
{
#ifdef HARM
        for (const u8 *p = bad; p < bad_end;) {
                u32 bytes = *(const u64 *)(p + 24);
                print("harmful: "); print((const char *)p); line();
                u32 n = 2, count = sizeof for_guest / sizeof *for_guest;
                const struct given *given = for_guest;
#if PROGRAMS > 3
                if (card_there() && p[0] == 'c' && p[1] == 'a' && p[4] == '-') {        // it gets the card
                        end(DRIVER);
                        driver.keep = 0;
                        n = DRIVER;
                        given = for_driver;
                        count = 1;
                }
#endif
                if (start_program(n, p + 32, bytes, given, count)) {
                        for (u64 end = now_us() + 200000; program(n)->state != OVER && now_us() < end;)
                                turn();
                        if (program(n)->state != OVER) {
                                print("it still runs, "); decimal(program(n)->used); print(" us, and the others too\n");
                        }
                }
                end(n);
                p += 32 + ((bytes + 7) & ~7U);
        }
#if PROGRAMS > 3
        if (card_there()) {
                extern const u8 vain[], vain_end[], claims[], claims_end[];
                u64 t = now_us();
                start_driver(FILE(vain), 1);            // it falls each time before it has done anything
                while (program(DRIVER)->state != OVER && now_us() - t < 5000000)
                        turn();
                print("that took "); decimal((now_us() - t) / 1000); print(" ms\n");
                t = now_us();
                start_driver(FILE(claims), 1);          // it says each time that it has carried something
                while (program(DRIVER)->state != OVER && now_us() - t < 20000000)
                        turn();
                print("that took "); decimal((now_us() - t) / 1000); print(" ms\n");
                start_driver(FILE(network), 1);         // and the good one finds a card that works
        }
#endif
#endif
}

// The second wall alone: a good program is loaded, then its code is replaced by code that was
// never checked. The processor itself must stop each of them
void programs_walls(void)
{
#ifdef HARM
        extern const u8 walls[], walls_end[];           // walls.S of this machine: 16 letters, 48 bytes
        static volatile u64 secret;
        u32 all = 0, held = 0;
        secret = 0x5ec2e7;
        for (const u8 *p = walls; p < walls_end; p += 64) {
                print("around the check: "); print((const char *)p); print(": ");
                if (load(2, FILE(sums), for_guest, sizeof for_guest / sizeof *for_guest))
                        return;
                struct frame *f = &program(2)->frame;
                f->r[0] = (u64)programs_walls;
                f->r[1] = (u64)&secret;
                f->r[2] = (u64)room_memory(0);
                raw_code(2, p + 16, 48);
                for (u64 end = now_us() + 100000; program(2)->state != OVER && now_us() < end;)
                        turn();
                all++;
                held += program(2)->state == OVER && program(2)->stopped;
                end(2);
        }
        print("the second wall held "); decimal(held); print(" of "); decimal(all);
        print(secret == 0x5ec2e7 ? ", our memory is as it was\n" : ", OUR MEMORY WAS CHANGED\n");
#endif
}

void words(u32 n, const char *s, u32 length)
{
        char c[2] = { 0, 0 };
        print("program "); decimal(n); print(" says: ");
        for (; length--; s++) {
                c[0] = *s >= ' ' && *s <= '~' ? *s : '?';
                print(c);
        }
        line();
}

void gone(u32 n, const char *why, u32 step)
{
        struct program *p = program(n);
        print("program "); decimal(n);
        if (why) {
                print(" stopped at step "); decimal(step); print(": "); print(why);
                if (p->frame.reached) {
                        print(", "); hex(p->frame.reached);
                }
        } else {
                print(" came to its end after "); decimal(p->used); print(" us");
        }
        line();
        if (n != DRIVER || !why || !driver.keep)        // who ends by itself has a reason
                return;
        // It starts again after 1, 2, 4 ... 256 ms if it has carried nothing, otherwise at once, but
        // never sooner than 10 ms after its last start. What it has carried it says itself, so
        // there is a limit for those as well that say so and fall
        u64 now = now_us(), soonest = driver.began + 10000;
        if (now - driver.since > 3600000000) {
                driver.since = now;
                driver.falls = 0;
        }
        driver.falls++;
        driver.in_vain = card_carried() ? 0 : driver.in_vain + 1;
        if (driver.in_vain == 10 || driver.falls == 300) {
                print(driver.in_vain == 10 ? "it fell ten times without carrying a single packet, it stays off\n" : "it fell 300 times in an hour, it stays off\n");
                return;
        }
        p->state = FALLEN;
        p->until = driver.in_vain ? now + (500UL << driver.in_vain) : now;
        if (p->until < soonest)
                p->until = soonest;
}

void programs_report(void)
{
        for (u32 n = 0; n < PROGRAMS; n++) {
                if (program(n)->state == NOTHING)
                        continue;
                print("program "); decimal(n);
                print(": state "); decimal(program(n)->state);
                print(", asked "); decimal(program(n)->asked);
                print(", ran "); decimal(program(n)->used); print(" us\n");
        }
        if (card_there()) {
                print("the driver was started again "); decimal(driver.times);
                print(" times, packets without room "); decimal(card_lost()); line();
        }
}
