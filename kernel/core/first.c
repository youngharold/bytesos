// SPDX-License-Identifier: GPL-2.0-only
// The first programs, and what the owner allows them. The same on every machine.
#include "machine.h"

#define FILE(name) name, (u32)(name##_end - name)
extern const u8 button[], button_end[], counter[], counter_end[], sums[], sums_end[], bad[], bad_end[];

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
}

void programs_harm(void)                        // each of these must be refused or stopped
{
#ifdef HARM
        for (const u8 *p = bad; p < bad_end;) {
                u32 bytes = *(const u64 *)(p + 24);
                print("harmful: "); print((const char *)p); line();
                if (start_program(2, p + 32, bytes, for_guest, sizeof for_guest / sizeof *for_guest)) {
                        for (u64 end = now_us() + 200000; program(2)->state != OVER && now_us() < end;)
                                turn();
                        if (program(2)->state != OVER) {
                                print("it still runs, "); decimal(program(2)->used); print(" us, and the others too\n");
                        }
                }
                program(2)->state = NOTHING;
                p += 32 + ((bytes + 7) & ~7U);
        }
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
                program(2)->state = NOTHING;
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
}

void programs_report(void)
{
        for (u32 n = 0; n < 2; n++) {
                print("program "); decimal(n);
                print(": state "); decimal(program(n)->state);
                print(", asked "); decimal(program(n)->asked);
                print(", ran "); decimal(program(n)->used); print(" us\n");
        }
}
