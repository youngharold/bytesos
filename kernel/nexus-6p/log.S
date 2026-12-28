// SPDX-License-Identifier: GPL-2.0-only
// The log. It lies in memory that survives a restart, the next system reads it. A line
// belongs to the core that began it, the others wait until it is finished.
#include "kernel.h"
start   print                                   // text at x0
        mov     x9, x0
        mov     x10, x30
        mrs     x0, sctlr_el1                   // before the map is on there is only one core
        tbz     x0, #0, 1f
        mrs     x11, mpidr_el1
        and     w11, w11, #3
        add     w11, w11, #1
        mrs     x13, cntpct_el0                 // a core that stopped in the middle of a line
        ldr     x14, =192000                    // does not finish it: 10 ms at most
        add     x13, x13, x14
        at      x12, pen
3:      ldaxr   w0, [x12]
        cbz     w0, 4f
        cmp     w0, w11
        b.eq    1f
        mrs     x0, cntpct_el0
        cmp     x0, x13
        b.lo    3b
4:      stxr    w0, w11, [x12]
        cbnz    w0, 3b
1:      ldrb    w0, [x9], #1
        cbz     w0, 2f
        bl      put
        b       1b
2:      ret     x10

start   hex                                     // x0 as a number, at least 8 digits
        mov     x11, x0
        mov     x12, x30
        mov     w13, #60
        lsr     x14, x11, #32
        cbnz    x14, 1f
        mov     w13, #28
1:      lsr     x0, x11, x13
        and     w0, w0, #15
        cmp     w0, #10
        add     w14, w0, #'0'
        add     w0, w0, #('a' - 10)
        csel    w0, w14, w0, lo
        bl      put
        subs    w13, w13, #4
        b.pl    1b
        ret     x12

start   line
        mov     w0, #'\n'
put:    li      x15, LOG                        // one letter, and the new length
        ldr     w16, [x15, #8]
        li      x17, LOG_ROOM
        cmp     w16, w17
        b.hs    1f
        add     x17, x15, #12
        strb    w0, [x17, w16, uxtw]
        add     w16, w16, #1
        str     w16, [x15, #4]
        str     w16, [x15, #8]
        dsb     sy
1:      cmp     w0, #'\n'
        b.ne    2f
        mrs     x15, sctlr_el1
        tbz     x15, #0, 2f
        at      x15, pen
        stlr    wzr, [x15]
2:      ret
        .ltorg

        .bss
        .balign 64
pen:    .skip   64                              // the core that is writing, plus 1
