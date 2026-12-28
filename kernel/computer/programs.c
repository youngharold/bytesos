// SPDX-License-Identifier: GPL-2.0-only
// What the programs need from this computer, see ../core/machine.h.
#include "pc.h"

u8 *room_memory(u32 n) { return rooms + n * ROOM_SIZE; }        // memory, code, stack, places of the steps
void *room_code(u32 n) { return room_memory(n) + MOST_MEMORY; }
u32 *room_places(u32 n) { return (u32 *)(room_memory(n) + MOST_MEMORY + CODE_ROOM + STACK_SIZE); }
void code_changed(u32 n) { (void)n; cpuid(0); }                 // this processor sees it by itself

void frame_new(u32 n, struct frame *f)
{
        for (u32 i = 0; i < sizeof *f / 8; i++)
                ((u64 *)f)[i] = 0;
        for (u64 *s = (u64 *)((u8 *)room_code(n) + CODE_ROOM); (u8 *)s < (u8 *)room_places(n); s++)
                *s = 0;
        f->base = MEMORY;
        f->pc = CODE_AT + 2;
        f->sp = STACKS + PAGE + STACK_SIZE - 8;
        *(u64 *)((u8 *)room_places(n) - 8) = CODE_AT;           // the way back of the first step: an END
}

#ifdef HARM
void raw_code(u32 n, const u8 *code, u32 bytes)
{
        u8 *to = (u8 *)room_code(n) + (program(n)->frame.pc - CODE_AT);
        for (u32 i = 0; i < bytes; i++)
                to[i] = code[i];
        code_changed(n);
}
#endif

u32 frame_step(u32 n, const struct frame *f)
{
        u32 i = 0;
        while (i < MOST_STEPS && room_places(n)[i + 1] <= f->pc - CODE_AT && room_places(n)[i + 1])
                i++;
        return i;
}

u32 asked(const struct frame *f) { return f->ax; }

enum why enter(u32 n, struct frame *f, u64 end)
{
        alarm(end);
        u32 number = run(f, map_of_program[n]);
#ifdef HARM
        u64 flags;
        asm volatile("pushfq; pop %0" : "=r"(flags));
        if (flags & FLAG_AC)
                print("WE COULD READ ITS PAGES NOW\n");
#endif
        if (number == 0x40)
                return ASKED;
        if (number == 0x41)
                return ENDED;
        if (number >= 0x20) {
                interrupt(number);
                return INTERRUPTED;
        }
        f->reached = 0;
        if (number == 14)
                asm volatile("mov %%cr2, %0" : "=r"(f->reached));
        return REACHED;
}
