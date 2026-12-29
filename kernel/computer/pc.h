// SPDX-License-Identifier: GPL-2.0-only
// What the parts of the kernel for a computer (x86-64) share.
#pragma once
#include "../core/machine.h"
#define PAGE       4096UL
#define STACK_SIZE 0x4000                       // of a program, and ours
#define ROOM_SIZE  (MOST_MEMORY + CODE_ROOM + STACK_SIZE + 0xc000)      // the last: places of its steps
// Where a program finds its parts, in the upper half. Behind its memory there is nothing for 16 TB
#define MEMORY     0xffff900000000000
#define CODE_AT    0xffffa00000000000
#define STACKS     0xffffb00000000000
#define ALARM      0xf0                         // the numbers of our interrupts. All below are held back
#define KEYS       0xf1
#define CARD_CALLS 0xf2
#define STRAY      0xff

struct screen { u8 *at; u32 wide, high, line, bytes; u8 place[3], bits[3]; };   // line: bytes from one line to the next,
extern struct screen screen;                    // bytes: for a dot. Then where red, green and blue are in it, and how many bits
struct call { u32 line; u16 how; };             // on which line a part of the computer calls us
extern struct computer { u32 processors, lines, clock, clock_mask; struct call key, mouse; } computer;  // from acpi.c
extern u64 map_of_program[PROGRAMS], map_of_kernel;
extern u8 stack_of_kernel[], stack_for_faults[], rooms[];
extern u64 rests, asleep, latest, strays;
extern u32 well;

static inline void out(u16 port, u8 v) { asm volatile("outb %0, %1" :: "a"(v), "Nd"(port)); }
static inline u8 in(u16 port) { u8 v; asm volatile("inb %1, %0" : "=a"(v) : "Nd"(port)); return v; }
static inline void out_word(u16 port, u16 v) { asm volatile("outw %0, %1" :: "a"(v), "Nd"(port)); }
static inline void out_long(u16 port, u32 v) { asm volatile("outl %0, %1" :: "a"(v), "Nd"(port)); }
static inline u32 in_long(u16 port) { u32 v; asm volatile("inl %1, %0" : "=a"(v) : "Nd"(port)); return v; }
static inline u64 msr(u32 n) { u32 a, d; asm volatile("rdmsr" : "=a"(a), "=d"(d) : "c"(n)); return a | (u64)d << 32; }
static inline void set_msr(u32 n, u64 v) { asm volatile("wrmsr" :: "a"((u32)v), "d"((u32)(v >> 32)), "c"(n)); }
static inline u64 now(void) { u32 a, d; asm volatile("lfence; rdtsc" : "=a"(a), "=d"(d)); return a | (u64)d << 32; }
#define FLAG_AC    (1UL << 18)                  // with it the kernel could read pages of programs
struct cpuid { u32 a, b, c, d; };
static inline struct cpuid cpuid(u32 leaf)
{
        struct cpuid r;
        asm volatile("cpuid" : "=a"(r.a), "=b"(r.b), "=c"(r.c), "=d"(r.d) : "a"(leaf), "c"(0));
        return r;
}

void came(const char *how);             // main.c: the first lines of the log
void begin_here(u64 ticks_in_50_ms) __attribute__((noreturn));  // nobody else is there any more
void log_on(void);                      // log.c
void log_shown(void);                   // from now on it is on the screen as well, if that was asked for
int screen_on(void);                    // screen.c: draws the logo. 0 = there is no screen for us
void button_place(u32 *x, u32 *y);
void arrow(int x, int y);
void letter(u32 x, u32 y, char);
int is_acpi(const u8 *);                // acpi.c
void tables_read(const u8 *first, u64 end);     // from there on we cannot read
void devices_silent(int old);           // devices.c. And it looks for a network card
void card_map(void (*)(const void *, const void *));    // its registers on our map
void card_ready(void);                  // it can call us
void keys_on(void);                     // keys.c
void keys_called(void);
int keys_wait(void);
u64 keys_nap(void);
int keys_look(int x, int y);
void draw_map(void);                    // map.c
void map_on(void);
void tables_on(void);                   // traps.c
void restart(void) __attribute__((noreturn));
void time_on(u64 ticks_in_50_ms);       // time.c
void line_on(struct call, u8 number);
u32 my_number(void);                    // of this processor
void alarm(u64 at);                     // microseconds since the start
void rest(u64 until);                   // comes back earlier when something happens
void interrupt(u32 vector);
u32 run(struct frame *, u64 map);       // entry.S: gives the number of the entry
void go_on(void *stack, void (*)(void)) __attribute__((noreturn));
