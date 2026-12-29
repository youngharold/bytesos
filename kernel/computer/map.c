// SPDX-License-Identifier: GPL-2.0-only
// The map of the memory. Only what we need is there at all, and each part only for its
// purpose. It is drawn once, before anything else runs. The map itself is on no page of it,
// so nobody can change it later, not even we. See ../nexus-6p/map.c, it is the same idea.
#include "pc.h"

#define TABLES    96                            // about 60 are needed, more if the screen lies far away or for five levels
#define THERE     1UL
#define WRITE     2UL
#define PROGRAM   4UL                           // a program may use it
#define NO_CACHE  0x18UL
#define ALWAYS    0x100UL                       // the same on every map
#define ONLY_DATA (1UL << 63)                   // nothing in there is ever run
#define COLLECT   (1UL << 62)                   // dots are collected and written together, see add()
#define CODE      (THERE | ALWAYS)
#define CONSTANT  (THERE | ALWAYS | ONLY_DATA)
#define DATA      (THERE | ALWAYS | ONLY_DATA | WRITE)
#define ITS_DATA  (THERE | PROGRAM | WRITE | ONLY_DATA)
#define ITS_CODE  (THERE | PROGRAM)

extern u8 text_begin[], text_end[], const_begin[], const_end[], data_begin[], data_end[];       // from efi.py
static u64 map[TABLES][512] __attribute__((aligned(4096), section(".bss.map")));
u8 rooms[PROGRAMS * ROOM_SIZE] __attribute__((aligned(4096)));
u8 stack_of_kernel[PAGE + STACK_SIZE] __attribute__((aligned(4096)));   // the first page is not there
u8 stack_for_faults[PAGE + PAGE] __attribute__((aligned(4096)));
u64 map_of_program[PROGRAMS], map_of_kernel;
static u32 used, five;                          // five: how many levels the firmware's map has. We keep it, because
                                                // it can only be changed while there is no map at all

static u64 *fresh(void)
{
        if (++used == TABLES) {
                print("the map has no room\n");
                restart();
        }
        return map[used];
}

static u64 *below(u64 *entry)
{
        if (!*entry)
                *entry = (u64)fresh() | THERE | WRITE | PROGRAM;        // the last table decides
        return (u64 *)(*entry & 0xffffffffff000);
}

static void add(u64 *top, u64 there, u64 from, u64 to, u64 what)
{
        u64 collect = what >> 62 & 1;
        what &= ~COLLECT;
        if (!(cpuid(0x80000001).d >> 20 & 1))           // a very old processor cannot do that, the bit must be zero
                what &= ~ONLY_DATA;
        if (five)
                top = below(&top[there >> 48 & 511]);
        for (u64 step; from < to; from += step, there += step) {
                u64 *big = below(&below(&top[there >> 39 & 511])[there >> 30 & 511]) + (there >> 21 & 511);
                if (!((from | there) & 0x1fffff) && to - from >= 0x200000) {
                        step = 0x200000;
                        *big = from | what | 0x80 | collect << 12;
                } else {
                        step = PAGE;
                        below(big)[there >> 12 & 511] = from | what | collect << 7;
                }
        }
}

static void ours(const void *from, const void *to, u64 what) { add(map[0], (u64)from, (u64)from, (u64)to, what); }

static void registers(const void *from, const void *to) { ours(from, to, DATA | NO_CACHE); }

void draw_map(void)
{
        const u8 *first = stack_of_kernel, *second = stack_for_faults;  // two pages of nothing
        u64 cr4;
        asm volatile("mov %%cr4, %0" : "=r"(cr4));
        five = cr4 >> 12 & 1;
        if (first > second) {
                first = stack_for_faults;
                second = stack_of_kernel;
        }
        ours(text_begin, text_end, CODE);
        ours(const_begin, const_end, CONSTANT);
        ours(data_begin, first, DATA);
        ours(first + PAGE, second, DATA);
        ours(second + PAGE, data_end, DATA);
        u64 at = (u64)screen.at;
        add(map[0], at & ~(PAGE - 1), at & ~(PAGE - 1), (at + (u64)screen.line * screen.high + PAGE - 1) & ~(PAGE - 1), DATA | COLLECT);
        u8 *chip = (u8 *)(msr(0x1b) & 0xffffffffff000);
        ours(chip, chip + PAGE, DATA | NO_CACHE);
        if (computer.lines) {
                u8 *lines = (u8 *)(computer.lines & ~(PAGE - 1));
                ours(lines, lines + PAGE, DATA | NO_CACHE);
        }
        card_map(registers);
        map_of_kernel = (u64)map[0];
        for (u32 n = 0; n < PROGRAMS; n++) {            // the same, and its own parts in the upper half
                u64 *top = fresh(), memory = (u64)room_memory(n), code = memory + MOST_MEMORY, stack = code + CODE_ROOM;
                for (u32 i = 0; i < 256; i++)
                        top[i] = map[0][i];
                add(top, MEMORY, memory, code, ITS_DATA);
                add(top, CODE_AT, code, stack, ITS_CODE);
                add(top, STACKS + PAGE, stack, stack + STACK_SIZE, ITS_DATA);
                map_of_program[n] = (u64)top;
        }
        print("map          "); decimal(used + 1); print(" tables of "); decimal(TABLES); print(", levels "); decimal(4 + five); line();
}

// map_on: from here on our map counts, and nothing that the firmware left behind does.
// What we do not name is off: numbers with a point, other ways into the kernel, counters
void map_on(void)
{
        u64 cr0, cr4;
        struct cpuid more = cpuid(0).a >= 7 ? cpuid(7) : (struct cpuid){ 0 };
        asm volatile("mov %%cr0, %0; mov %%cr4, %1" : "=r"(cr0), "=r"(cr4));
        set_msr(0xc0000080, (msr(0xc0000080) & ~1UL) | (cpuid(0x80000001).d >> 20 & 1) << 11);        // no `syscall`, and "only data" counts
        set_msr(0x174, 0);                                              // no `sysenter`
        set_msr(0x277, (msr(0x277) & ~(7UL << 32)) | 1UL << 32);        // the fifth way to use memory: collect
        cr4 = (cr4 & (1 << 6 | 1 << 12 | 1 << 13)) | 1 << 5;            // errors of the machine are told, as before
        cr4 |= 1 << 2;                                                  // the clock is for us only
        cr4 |= (more.c >> 2 & 1) << 11;                                 // a program cannot ask where our tables are
        cr0 |= 1 << 16 | 1 << 2 | 1 << 3;                               // "only read" counts for us, too. No numbers
        asm volatile("mov %0, %%cr4" :: "r"(cr4) : "memory");           // with a point. First without "always", so that
        asm volatile("mov %0, %%cr3" :: "r"(map_of_kernel) : "memory"); // nothing of the old map is remembered
        cr4 |= (more.b >> 7 & 1) << 20 | (more.b >> 20 & 1) << 21;      // we never run or read a page of a program.
        cr4 |= 1 << 7;                                  // Not before, on the firmware's map we may stand on one
        asm volatile("mov %0, %%cr4" :: "r"(cr4) : "memory");
        asm volatile("mov %0, %%cr0" :: "r"(cr0) : "memory");
        print("walls        "); hex(cr4); line();
}
