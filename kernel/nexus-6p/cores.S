// SPDX-License-Identifier: GPL-2.0-only
// The four small cores. The phone's own firmware does not answer the usual call (PSCI)
// for this, so we close the power switches of each core ourselves. The order of the steps
// is a fact about this chip, see README.md.
#include "kernel.h"

// core_on: what every core sets for itself first
start   core_on
        mov     x18, #0
        adr     x0, vectors                     // from here on a fault ends in a report
        msr     vbar_el1, x0
        mov     x0, #0xfc                       // wake a waiting processor every few milliseconds
        msr     cntkctl_el1, x0
        isb
        ret

// cores: start cores 1 to 3 and wait until each has told that it is there
start   cores
        stp     x29, x30, [sp, #-64]!
        stp     x19, x20, [sp, #16]
        stp     x21, x22, [sp, #32]
        stp     x23, x24, [sp, #48]
        at      x21, records
        mov     x0, #0
        mov     x1, sp
        bl      arrive
        li      x0, L2_POWER                    // the cache they share must have power
        ldr     w19, [x0]
        number  "shared cache ", x19
        li      x1, (1 << 28 | 1 << 9)
        and     w0, w19, w1
        cmp     w0, w1
        b.ne    8f

        at      x5, more                        // where a core begins is known to the firmware only
        mov     w1, #1                          // the fourth to sixth word: which group of groups,
        mov     w2, #-1                         // no limit, 64 bits and a cold start. The firmware
        mov     w3, #3                          // of this phone speaks 32 bits
        stp     w1, w2, [x5]
        str     w3, [x5, #8]
        dc      cvac, x5
        dsb     sy
        li      x0, 0x02000111
        mov     x1, #6
        adr     x2, small
        mov     x3, #0xe                        // cores 1, 2 and 3
        mov     x4, #1                          // of the first group
        mov     x6, #0
        smc     #0
        mov     w19, w0
        number  "firmware says", x19
        cbnz    x19, 8f

        mov     x22, #1
1:      li      x19, CORE_0
        add     x19, x19, x22, lsl #16
        adr     x23, steps                      // where, what, microseconds to wait
2:      ldrb    w0, [x23], #1
        cbz     w0, 3f
        ldrb    w1, [x23], #1
        str     w1, [x19, x0]
        dsb     sy
        ldrb    w0, [x23], #1
        cbz     w0, 2b
        mov     w1, #20
        mul     w0, w0, w1
        bl      wait
        b       2b
3:      add     x20, x21, x22, lsl #6           // its record
        mrs     x24, cntpct_el0
        ldr     x0, =1920000                    // a tenth of a second
        add     x24, x24, x0
4:      ldr     x0, [x20, #HERE]
        cbnz    x0, 5f
        wfe
        mrs     x0, cntpct_el0
        cmp     x0, x24
        b.lo    4b
        number  "MISSING: core ", x22
        b       6f
5:      dmb     ish
        say     "core at      "
        ldr     x0, [x20, #HERE]
        bl      hex
        say     "  who "
        ldr     x0, [x20, #WHO]
        bl      hex
        say     "  stack "
        ldr     x0, [x20, #STACK]
        bl      hex
        say     "  level "
        ldr     x0, [x20, #LEVEL]
        bl      hex
        bl      line
6:      add     x22, x22, #1
        cmp     x22, #CORES
        b.lo    1b

        li      x19, 0xf911210c                 // the shared cache was held awake for this. Only the
        li      x0, 0x02000501                  // firmware can reach the switch
        mov     x1, #1
        mov     x2, x19
        mov     x6, #0
        smc     #0
        cbnz    x0, 7f
        tbz     w1, #0, 7f
        and     w3, w1, #~1
        li      x0, 0x02000502
        mov     x1, #2
        mov     x2, x19
        mov     x6, #0
        smc     #0
7:      ldp     x23, x24, [sp, #48]
        ldp     x21, x22, [sp, #32]
        ldp     x19, x20, [sp, #16]
        ldp     x29, x30, [sp], #64
        ret
8:      say     "THE OTHER CORES STAY OFF\n"
        b       7b

steps:  .byte   0x14, 0x01, 1,  0x14, 0x03, 1   // a few switches first, then the rest
        .byte   0x04, 0x79, 2,  0x04, 0x7d, 2   // its memory: connected, on
        .byte   0x04, 0x3d, 0,  0x04, 0x3c, 1   // the core: connected
        .byte   0x04, 0x0c, 0,  0x04, 0x8c, 0   // no longer held, has power
        .byte   0
        .balign 4

// small: here cores 1 to 3 begin, without map, caches or stack
small:  msr     daifset, #15
        bl      core_on
        bl      map_on
        mrs     x19, mpidr_el1
        and     x19, x19, #3
        at      x0, stacks
        mov     x1, #(5 * 4096)
        madd    x0, x19, x1, x0
        add     x1, x0, x1
        mov     sp, x1
        mov     x0, x19
        bl      arrive
#if FAULT == 5
        cmp     x19, #2
        b.ne    1f
        mov     x0, #0
        str     x0, [x0]
1:
#endif
        bl      together
2:      wfe
        b       2b

// arrive: core x0 with the stack x1 is there
arrive: at      x2, records
        add     x2, x2, x0, lsl #6
        mrs     x3, mpidr_el1
        str     x3, [x2, #WHO]
        str     x1, [x2, #STACK]
        mrs     x3, CurrentEL
        str     x3, [x2, #LEVEL]
        mrs     x3, cntpct_el0
        dmb     ish
        str     x3, [x2, #HERE]
        dsb     ish
        sev
        ret

// together: the test. All cores add up the same memory and count on the same counter. If
// one of them saw old memory, a sum or the count would be wrong
        .equ    ROUNDS, 100000
start   together
        stp     x29, x30, [sp, #-32]!
        stp     x19, x20, [sp, #16]
        mrs     x19, mpidr_el1
        and     x19, x19, #3
        at      x20, records
        at      x3, gate                        // wait for the others, a tenth of a second at most
1:      ldaxr   w0, [x3]
        add     w0, w0, #1
        stlxr   w1, w0, [x3]
        cbnz    w1, 1b
        dsb     ish
        sev
        mrs     x4, cntpct_el0
        ldr     x5, =1920000
        add     x4, x4, x5
2:      ldar    w0, [x3]
        cmp     w0, #CORES
        b.hs    3f
        wfe
        mrs     x0, cntpct_el0
        cmp     x0, x4
        b.lo    2b
3:      mrs     x4, cntpct_el0
        at      x0, _start
        at      x1, image_end
        mov     x2, #0
4:      ldp     x5, x6, [x0], #16
        add     x2, x2, x5
        eor     x2, x6, x2, ror #7
        cmp     x0, x1
        b.lo    4b
        at      x3, count
        ldr     w5, =ROUNDS
5:      ldaxr   w0, [x3]
        add     w0, w0, #1
        stlxr   w1, w0, [x3]
        cbnz    w1, 5b
        subs    w5, w5, #1
        b.ne    5b
        mrs     x5, cntpct_el0
        sub     x5, x5, x4
        add     x1, x20, x19, lsl #6
        str     x2, [x1, #RESULT]
        dmb     ish
        str     x5, [x1, #TOOK]
        dsb     ish
        sev
        cbnz    x19, 9f

        mov     x19, #0                         // core 0 tells what came out
6:      add     x5, x20, x19, lsl #6
        ldr     x0, [x5, #HERE]
        cbz     x0, 8f
        mrs     x4, cntpct_el0
        ldr     x0, =1920000 * 5
        add     x4, x4, x0
7:      ldr     x0, [x5, #TOOK]
        cbnz    x0, 1f
        wfe
        mrs     x0, cntpct_el0
        cmp     x0, x4
        b.lo    7b
1:      say     "sum          "
        add     x5, x20, x19, lsl #6
        ldr     x0, [x5, #RESULT]
        bl      hex
        say     "  in "
        add     x5, x20, x19, lsl #6
        ldr     x0, [x5, #TOOK]
        bl      hex
        bl      line
8:      add     x19, x19, #1
        cmp     x19, #CORES
        b.lo    6b
        at      x3, count
        ldar    w19, [x3]
        number  "counted to   ", x19
9:      ldp     x19, x20, [sp, #16]
        ldp     x29, x30, [sp], #32
        ret
        .ltorg

        .bss
        .balign 64
        .globl  records
records:.skip   RECORD * CORES
more:   .skip   64
gate:   .skip   64
count:  .skip   64
