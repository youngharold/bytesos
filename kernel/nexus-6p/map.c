// SPDX-License-Identifier: GPL-2.0-only
// The map of the memory. Only what we need is there at all, and each part only for its
// purpose: 4 KB of registers here, 4 KB there. It is drawn once, before anything else runs.
// The map itself is on no page of it, so nobody can change it later, not even we.
#include "kernel.h"
#include "../core/machine.h"

#define ONLY_DATA (3UL << 53)                   // nothing in there is ever run
#define CODE      (1UL << 54 | 0x780)           // read and run, never write
#define CONSTANT  (ONLY_DATA | 0x780)           // read
#define DATA      (ONLY_DATA | 0x700)           // read and write
#define PLAIN     (ONLY_DATA | 0x704)           // others look at it as well, so no cache
#define LOOK      (ONLY_DATA | 0x784)           // the same, and we only read it
#define DEVICE    (ONLY_DATA | 0x408)
#define ITS_DATA  (ONLY_DATA | 0xf40)           // read and write, also for the program, on this map only
#define ITS_CODE  (1UL << 53 | 0xfc0)           // read and run for the program, never write

extern char _start[], text_end[], image_end[], data[], data_end[], stacks[];
extern u64 map[TABLES][512];
extern u8 rooms[PROGRAMS][ROOM_SIZE];
u64 map_of_program[PROGRAMS];

static const struct { u32 from, size; } devices[] = {
        { 0xf9000000, 0x1000 }, { 0xf9002000, 0x1000 },         // interrupts
        { 0xf9020000, 0x2000 }, { 0xf9023000, 0x3000 },         // alarms
        { 0xf900d000, 0x1000 },                                 // power of the shared cache
        { 0xf9089000, 0x3000 }, { 0xf9099000, 0x3000 },         // and of each core
        { 0xf90a9000, 0x3000 }, { 0xf90b9000, 0x3000 },
        { 0xfd484000, 0x1000 },                                 // locks shared with the firmware
        { WATCHDOG, 0x1000 }, { DISPLAY, 0x2000 },
        { 0xfc4cf000, 0x1000 },                                 // the way to the power chips
        { 0xf9924000, 0x1000 }, { 0xfd511000, 0x1000 },         // the bus to the touch chip, the pins
        { 0xfc400000, 0x2000 },                                 // clocks
        { 0xfc428000, 0x4000 },                                 // mailboxes to the processor of the supplies
};

u32 used;                                       // tables besides the first

static u64 *fresh(void)
{
        if (++used == TABLES)
                for (;;);                       // the watchdog tells
        return map[used];
}

static u64 *below(u64 *entry)                   // the table that an entry points to
{
        if (!*entry)
                *entry = (u64)fresh() | 3;
        return (u64 *)(*entry & ~0xfffUL);
}

// add: on the map `top`, the memory from..to can be found at the address `there`
static void add(u64 *top, u64 there, u64 from, u64 to, u64 what)
{
        for (u64 step; from < to; from += step, there += step) {
                u64 *big = below(&top[there >> 30]) + (there >> 21 & 511);
                if (!((from | there) & 0x1fffff) && to - from >= 0x200000) {
                        step = 0x200000;
                        *big = from | what | 1;
                } else {
                        step = 0x1000;
                        below(big)[there >> 12 & 511] = from | what | 3;
                }
        }
}

static void ours(u64 from, u64 to, u64 what) { add(map[0], from, from, to, what); }

void draw_map(void)
{
        ours((u64)_start, (u64)text_end, CODE);
        ours((u64)text_end, (u64)image_end, CONSTANT);
        ours((u64)data, (u64)data_end, DATA);
        for (u64 i = 0, s = (u64)stacks; i < CORES; i++, s += ROOM)
                ours(s + 0x1000, s + ROOM, DATA);
        ours(SCREEN, SCREEN + LINE * LINES, PLAIN);
        ours(LOG, LOG + 0x100000, PLAIN);
        ours(0x06a00000, 0x06c00000, LOOK);
        for (u32 i = 0; i < sizeof devices / sizeof *devices; i++)
                ours(devices[i].from, (u64)devices[i].from + devices[i].size, DEVICE);

        ours((u64)rooms, (u64)rooms[PROGRAMS], DATA);
        for (u32 n = 0; n < PROGRAMS; n++) {            // the same, and its own parts
                u64 *top = fresh(), memory = (u64)rooms[n], code = memory + MOST_MEMORY, stack = code + CODE_ROOM;
                for (u32 i = 0; i < 4; i++)
                        top[i] = map[0][i];
                add(top, 0x1000000000, memory, code, ITS_DATA);
                add(top, 0x2000000000, code, stack, ITS_CODE);
                add(top, 0x3000001000, stack, stack + STACK_SIZE, ITS_DATA);
                map_of_program[n] = (u64)top | (u64)(n + 1) << 48;
        }
}
