// SPDX-License-Identifier: GPL-2.0-only
// A core stopped at something that must not be: say what and where, in words. This part
// uses no stack, because the stack may be what is broken.
#include "kernel.h"
fault:  mov     x28, x30
        cmp     x18, #1
        mov     x18, #1
        b.eq    9f                              // a fault in the report about a fault
        at      x19, stopped                    // core 0 no longer calms the watchdog
        mov     w26, #1
        str     w26, [x19]
        mrs     x26, sctlr_el1                  // a core without its map: the others may not see what it wrote,
        tbnz    x26, #0, 1f                     // so the watchdog gets half a second and nobody can calm it
        li      x19, WATCHDOG
        mov     w26, #16384
        str     wzr, [x19, #8]
        str     w26, [x19, #0x10]
        str     w26, [x19, #0x14]
        mov     w26, #1
        str     w26, [x19, #4]
        str     w26, [x19, #8]
1:
        say     "FAULT on core "
        mrs     x0, mpidr_el1
        and     x0, x0, #0xff
        bl      hex
        say     ": it "
        mrs     x26, esr_el1
        and     x0, x27, #3
        cmp     x0, #3
        b.eq    8f
        lsr     x0, x26, #26
        cmp     x0, #0x21
        b.eq    2f
        cmp     x0, #0x25
        b.ne    5f
        tbnz    x26, #6, 1f
        say     "read from "
        b       3f
1:      say     "wrote to "
        b       3f
2:      say     "jumped to "
3:      mrs     x0, far_el1
        bl      hex
        ubfx    x0, x26, #2, #4
        cmp     x0, #1
        b.eq    4f
        cmp     x0, #3
        b.ne    6f
        say     ", which it may not"
        b       6f
4:      say     ", where nothing is"
        b       6f
5:      say     "did something else"
        b       6f
8:      say     "got no answer from an address it used shortly before"
6:      say     "\n"
        show    "in the code at   ", elr_el1
        number  "called from      ", x28
        number  "stack            ", sp
        show    "processor's word ", esr_el1
        number  "kind of entry    ", x27
9:      b       9b                              // awake, so that the watchdog counts. It brings the phone back

#ifdef NOTE                                     // for tests: write down who got no answer, and go on
noted:  stp     x0, x1, [sp, #-192]!
        stp     x2, x3, [sp, #16]
        stp     x4, x5, [sp, #32]
        stp     x6, x7, [sp, #48]
        stp     x8, x9, [sp, #64]
        stp     x10, x11, [sp, #80]
        stp     x12, x13, [sp, #96]
        stp     x14, x15, [sp, #112]
        stp     x16, x17, [sp, #128]
        stp     x29, x30, [sp, #144]
        mrs     x0, elr_el1
        mrs     x1, spsr_el1
        stp     x0, x1, [sp, #160]
        bl      note                            // main.c
        ldp     x0, x1, [sp, #160]
        msr     elr_el1, x0
        msr     spsr_el1, x1
        ldp     x29, x30, [sp, #144]
        ldp     x2, x3, [sp, #16]
        ldp     x4, x5, [sp, #32]
        ldp     x6, x7, [sp, #48]
        ldp     x8, x9, [sp, #64]
        ldp     x10, x11, [sp, #80]
        ldp     x12, x13, [sp, #96]
        ldp     x14, x15, [sp, #112]
        ldp     x16, x17, [sp, #128]
        ldp     x0, x1, [sp], #192
        eret
#endif

        .balign 2048
        .globl  vectors
vectors:
        .irp    n, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15
        .balign 128
.if     \n == 5                                 // an interrupt, see sleep.S
        b       interrupted
.elseif \n == 8 || \n == 9                       // from a program, see enter.S
        mov     x18, #\n
        b       left
.else
.if     \n == 7                                 // at the very begin: see start.S
        cmp     x18, #2
        b.ne    1f
        mov     x18, #0
        eret
1:
#ifdef NOTE
        mrs     x18, sctlr_el1                  // without a map there may be no stack yet
        tbz     x18, #0, 2f
        mov     x18, #0
        b       noted
2:      mov     x18, #0
#endif
.elseif \n > 9                                  // what a program left in x18 says nothing
        mov     x18, #0
.endif
        mov     x27, #\n
        b       fault
.endif
        .endr
        .balign 128
        .bss
        .balign 64
        .globl  stopped
stopped:.skip   64
