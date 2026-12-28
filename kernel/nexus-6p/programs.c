// SPDX-License-Identifier: GPL-2.0-only
// What the programs need from this phone, see ../core/machine.h.
#include "kernel.h"
#include "../core/machine.h"

// Where a program finds its parts. Behind its memory there is nothing for 64 GB
#define MEMORY 0x1000000000
#define CODE   0x2000000000
#define STACKS 0x3000000000

extern u8 rooms[PROGRAMS][ROOM_SIZE];           // memory, code, stack, places of the steps

u8 *room_memory(u32 n) { return rooms[n]; }
void *room_code(u32 n) { return rooms[n] + MOST_MEMORY; }
u32 *room_places(u32 n) { return (u32 *)(rooms[n] + MOST_MEMORY + CODE_ROOM + STACK_SIZE); }

void code_changed(u32 n)
{
        for (u8 *p = room_code(n), *end = p + CODE_ROOM; p < end; p += 64)
                asm volatile("dc civac, %0" :: "r"(p));
        asm volatile("dsb ish; ic ialluis; dsb ish; isb");
}

void frame_new(u32 n, struct frame *f)
{
        for (u64 *s = (u64 *)((u8 *)room_code(n) + CODE_ROOM); (u8 *)s < (u8 *)room_places(n); s++)
                *s = 0;
        for (u32 i = 0; i < sizeof *f / 8; i++)
                ((u64 *)f)[i] = 0;
        f->r[17] = MEMORY;
        f->r[30] = CODE;                        // there is an END
        f->pc = CODE + 4;
        f->sp = STACKS + 0x1000 + STACK_SIZE;
}

#ifdef HARM
void raw_code(u32 n, const u8 *code, u32 bytes)
{
        u8 *to = (u8 *)room_code(n) + (program(n)->frame.pc - CODE);
        for (u32 i = 0; i < bytes; i++)
                to[i] = code[i];
        code_changed(n);
}
#endif

u32 frame_step(u32 n, const struct frame *f)
{
        u32 i = 0;
        while (i < MOST_STEPS && room_places(n)[i + 1] <= (f->pc - CODE) / 4 && room_places(n)[i + 1])
                i++;
        return i;
}

u32 asked(const struct frame *f) { return f->r[16]; }
u64 now_us(void) { return now() * 5 / 96; }

enum why enter(u32 n, struct frame *f, u64 end)
{
        extern u64 map_of_program[PROGRAMS];
        u64 word, address;
        alarm(end * 96 / 5);
        u64 entry = run(f, map_of_program[n]);
        asm volatile("mrs %0, esr_el1; mrs %1, far_el1; msr daifclr, #4" : "=r"(word), "=r"(address));
        if (entry == 9) {
                let_in();
                return INTERRUPTED;
        }
        if (word >> 26 == 0x15 && (word & 0xffff) < 2)
                return word & 1 ? ENDED : ASKED;
        // only when it reached for something the processor names an address
        f->reached = word >> 26 == 0x20 || word >> 26 == 0x24 ? address : 0;
        return REACHED;
}

void window_fill(int x, int y, int w, int h, u32 color) { fill(x, y, w, h, color); }
void window_show(void) { show(); }
