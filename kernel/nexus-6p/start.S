// SPDX-License-Identifier: GPL-2.0-only
// The Bytes Kernel on a Nexus 6P: the first instructions, then what core 0 does.
// Nothing runs underneath. The start program of the phone puts this code into
// memory, jumps to its first byte and is gone.
//
// x18 1 after a fault     x20 the clock's speed   x21 the watchdog
// x23 when we started     x24 seconds awake
#include "kernel.h"
        .globl  _start
_start: b       begin                           // 64 bytes that the start program looks at
        .long   0
        .quad   0, room_end - _start, 0, 0, 0, 0
        .ascii  "ARM\x64"
        .long   0

begin:  msr     daifset, #15                    // nobody interrupts us
        mrs     x23, cntpct_el0
        mrs     x20, cntfrq_el0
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
        bl      core_on

        li      x0, LOG
        li      x1, 0x43474244                  // the sign by which the log is found again
        str     w1, [x0]
        str     wzr, [x0, #4]
        str     wzr, [x0, #8]
        say     "Bytes Kernel\n"
        number  "started at   ", x23
        show    "level        ", CurrentEL
        show    "processor    ", midr_el1
        bl      clear
        bl      draw_map
        bl      map_on
        at      x0, stacks
        add     x0, x0, #(5 * 4096)
        mov     sp, x0
        show    "memory at    ", cntpct_el0

        bl      logo
        bl      cores
        bl      together

        mov     x24, #0                         // once a second the watchdog hears from us
1:      at      x0, stopped                     // unless one of us has stopped
        ldr     w0, [x0]
        cbnz    w0, 4f
        str     w24, [x21, #4]
        add     x24, x24, #1
        cmp     x24, #SECONDS
        b.hs    3f
        madd    x26, x24, x20, x23
#if FAULT == 1                                  // for tests: each of these must end in a report
        mov     x1, #0
        ldr     x0, [x1]
#elif FAULT == 2
        adr     x1, _start
        str     x0, [x1]
#elif FAULT == 3
        li      x1, SCREEN
        br      x1
#elif FAULT == 4
5:      str     x0, [sp, #-16]!
        b       5b
#endif
2:      wfe
        mrs     x0, cntpct_el0
        cmp     x0, x26
        b.lo    2b
        b       1b
3:      show    "end at       ", cntpct_el0
4:      wfe
        b       4b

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
