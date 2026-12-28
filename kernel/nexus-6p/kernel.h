// SPDX-License-Identifier: GPL-2.0-only
// What all parts share: addresses, small helpers, and what each part offers the others.
// Every address was tried on the real phone, README.md says where it comes from.

#define LOG       0x1fe70000            // survives a restart
#define LOG_ROOM  (0x100000 - 12)
#define CORES     4                     // the small ones
#define ROOM      (5 * 4096)            // a stack: one page of nothing, then 16 KB
#define TABLES    40                    // pages for the map
#define STACK_SIZE 0x4000               // of a program
#define ROOM_SIZE (0x40000 + 0x40000 + STACK_SIZE + 0xc000)     // memory, code, stack, places of its steps
#define WATCHDOG  0xf9017000            // counts at 32765 Hz
#define SCREEN    0x03400000            // 1440 x 2560 dots, blue green red
#define LINE      (1440 * 3)
#define LINES     2560
#define DISPLAY   0xfd901000            // the display chip
#define WAY       0xfd902000            // its way to the screen, as the start program left it
#define TICKS     19200000              // the clock, in a second

// what a core tells the others about itself. One line of the cache for each
#define HERE      0                     // when it arrived, 0 = it is off
#define WHO       8
#define STACK     16
#define LEVEL     24
#define RESULT    32
#define TOOK      40
#define ASLEEP    48                    // its stack while it is switched off
#define RECORD    64

#ifdef __ASSEMBLER__
        .macro  li reg, value
        movz    \reg, #((\value) & 0xffff)
        movk    \reg, #(((\value) >> 16) & 0xffff), lsl #16
        .endm
        .macro  at reg, name                    // the address of something of ours
        adrp    \reg, \name
        add     \reg, \reg, :lo12:\name
        .endm
        .macro  say text
        adr     x0, 70f
        bl      print
        b       71f
70:     .asciz  "\text"
        .balign 4
71:
        .endm
        .macro  number text, reg                // a text and a number in one line
        say     "\text"
        mov     x0, \reg
        bl      hex
        bl      line
        .endm
        .macro  show text, reg                  // the same for a register of the processor
        say     "\text"
        mrs     x0, \reg
        bl      hex
        bl      line
        .endm
        .macro  start name                      // a function
        .globl  \name
        .balign 16
\name:
        .endm
#else
typedef unsigned char u8;
typedef unsigned short u16;
typedef unsigned int u32;
typedef unsigned long u64;
#define register_of(address) (*(volatile u32 *)(u64)(address))

struct core { u64 here, who, stack, level, result, took, asleep, spare; };
extern struct core records[CORES];

static inline void arrived(void) { asm volatile("dsb sy" ::: "memory"); }       // all that was written
static inline u64 now(void) { u64 t; asm volatile("isb; mrs %0, cntpct_el0" : "=r"(t)); return t; }
static inline u32 me(void) { u64 m; asm volatile("mrs %0, mpidr_el1" : "=r"(m)); return m & 3; }

void print(const char *);               // log.S
void hex(u64);
void line(void);
void decimal(long);                     // ../core/words.c
void wait(u64 ticks);                   // start.S
void together(void);                    // cores.S
struct went { u64 off, answer; };
struct went off(u64 cache_too);         // sleep.S: off = 0 did not happen, something was waiting
extern const char awake[];
extern u32 stopped;                     // fault.S

enum rest { SPIN, EVENTS, CLOCK_OFF, SWITCHED_OFF };
extern volatile u32 how;                // time.c: how a core rests, for measuring
extern struct counts { u64 rests, offs, late, asleep, answer; } counts[CORES];
void time_on(void);
void core_time_on(void);
void alarm(u64 at);                     // of this core, 0 = none
void let_in(void);                      // the interrupts that wait
u32 run(void *frame, u64 map);          // enter.S
void rest(u64 until);                   // 0 = for ever. Comes back earlier when something happens
void rest_lightly(u64 until);
void everybody(void);                   // the others look up

void listen(u32 interrupt);             // it is heard once, then somebody must listen again
extern u32 heard;

void fill(int x, int y, int w, int h, u32 color);       // screen.c, as it is looked at: 2560 x 1440
void picture(const u8 *, int x, int y);
void show(void);
void draw_logo(void);
void bus_on(void);
int exchange(u8 chip, const u8 *out, u32 n, u8 *in, u32 m);
int touch_on(void);
void touch_listen(void);
int finger(int *x, int *y);             // 1 there is one, 0 there is none, below 0 nothing new

void guard_on(void);                    // power.c: the second watchdog. Comes back only when it runs
void guard_calm(void);
void guard_off(void);
void supply_words(u32 number);
int supply(u32 number);                 // is this supply of the first power chip on?
int touch_supply_on(void);              // order.c: supply 22 and no other, 0 = it is on
void touch_supply_off(void);
int meter(long *microvolts, long *microamperes);        // power.c, below 0: the battery is used
int switch_off(u32 core);               // 1 it was off, 0 something was waiting, below 0 not possible
void measure(void);
void race(void);
#endif
