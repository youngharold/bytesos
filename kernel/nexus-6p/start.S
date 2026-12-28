// SPDX-License-Identifier: GPL-2.0-only
// The Bytes Kernel on a Nexus 6P: the first instructions, until C can take over.
// Nothing runs underneath. The start program of the phone puts this code into
// memory, jumps to its first byte and is gone. x18 is 1 after a fault, C leaves it alone.
#include "kernel.h"
        .globl  _start
_start: b       begin                           // 64 bytes that the start program looks at
        .long   0
        .quad   0, rooms_end - _start, 0, 0, 0, 0
        .ascii  "ARM\x64"
        .long   0

begin:  msr     daifset, #15                    // nobody interrupts us
        msr     spsel, #1
        mrs     x23, cntpct_el0
        li      x21, WATCHDOG
        str     wzr, [x21, #8]                  // off, new times, on: 6 seconds from here
        li      x1, (32765 * 6)
        str     w1, [x21, #0x10]
        str     w1, [x21, #0x14]
        mov     w1, #1
        str     w1, [x21, #4]
        str     w1, [x21, #8]
        dsb     sy
        adr     x0, _start                      // somewhere else than planned: wait for the watchdog
        ldr     x1, =_start
        cmp     x0, x1
        b.ne    .
        li      x0, LOG
        li      x1, 0x43474244                  // the sign by which the log is found again
        str     w1, [x0]
        str     wzr, [x0, #4]
        str     wzr, [x0, #8]
        say     "Bytes Kernel\n"
        mrs     x1, CurrentEL                   // on another level nothing of what follows is true
        cmp     x1, #4
        b.eq    1f
        show    "WE NEED LEVEL 4, THIS IS ", CurrentEL
        b       .                               // the watchdog
1:
        adr     x0, vectors                     // the start program may have left an error behind. It
        msr     vbar_el1, x0                    // is not ours, so it is only noted: x24 = 0
        mov     x18, #2
        isb
        msr     daifclr, #4
        isb
        nop
        msr     daifset, #4
        mov     x24, x18
        bl      core_on
        number  "started at   ", x23
        show    "level        ", CurrentEL
        number  "old errors   ", x24            // 2 = none
        show    "processor    ", midr_el1
        bl      clear
        at      x0, stacks
        add     x0, x0, #ROOM
        mov     sp, x0
        bl      draw_map
        bl      forget                          // the map was written past the caches
        bl      map_on
        show    "memory at    ", cntpct_el0
        bl      draw_logo                       // screen.c
        show    "logo sent at ", cntpct_el0
        bl      guard_on                        // power.c: nothing new before the second watchdog runs
        bl      cores
        bl      together
        bl      kernel                          // main.c, it does not come back
        b       .

// clear: everything that can be written starts as zero. The caches are still off, and may
// remember what was there before
clear:  mov     x7, x30
        bl      forget
        at      x0, room
        at      x1, room_end
1:      stp     xzr, xzr, [x0], #16
        cmp     x0, x1
        b.lo    1b
        bl      forget
        ret     x7
forget: at      x0, room
        at      x1, room_end
        dsb     sy
1:      dc      ivac, x0
        add     x0, x0, #64
        cmp     x0, x1
        b.lo    1b
        dsb     sy
        ret

// core_on: what every core sets for itself first
start   core_on
        mov     x18, #0
        adr     x0, vectors                     // from here on a fault ends in a report
        msr     vbar_el1, x0
        isb
        msr     daifclr, #4                     // an access that nobody answers is told at once
        mov     x0, #0xfc                       // wake a waiting processor every few milliseconds
        msr     cntkctl_el1, x0                 // and no program looks at the clock by itself,
        msr     cpacr_el1, xzr                  // uses the registers for numbers with a point,
        msr     pmuserenr_el0, xzr              // counts what others do,
        mov     x0, #0x1000
        msr     mdscr_el1, x0                   // or talks to a debugger
        isb
        ret

// map_on: from here on the map is valid for this core, and its caches work
start   map_on
        mrs     x1, CurrentEL                   // on another level nothing of this would be true
        cmp     x1, #4
        b.ne    .
        ldr     x1, =0x0444ff                   // kinds of memory: cached, plain, device
        msr     mair_el1, x1
        ldr     x1, =0x803519                   // 512 GB of addresses, pages of 4 KB, one map
        msr     tcr_el1, x1
        at      x0, map
        msr     ttbr0_el1, x0
        isb
        tlbi    vmalle1
        ic      iallu
        dsb     sy
        isb
        ldr     x1, =0x30d8181d                 // the map, both caches, straight stacks. What can be
        msr     sctlr_el1, x1                   // written can never be run. A program can neither
                                                // stop the processor nor touch its caches
        isb
        ret

// wait x0 ticks of the clock, 19.2 in a microsecond
start   wait
        isb
        mrs     x1, cntpct_el0
        add     x1, x1, x0
1:      isb
        mrs     x0, cntpct_el0
        cmp     x0, x1
        b.lo    1b
        ret
        .ltorg
