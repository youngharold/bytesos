// SPDX-License-Identifier: GPL-2.0-only
// A core stopped at something that must not be: say what and where, in words. This part
// uses no stack, because the stack may be what is broken.
#include "kernel.h"
fault:  cbnz    x18, 9f                         // a fault in the report about a fault
        mov     x18, #1
        mov     x28, x30
        say     "FAULT on core "
        mrs     x0, mpidr_el1
        and     x0, x0, #0xff
        bl      hex
        say     ": it "
        mrs     x26, esr_el1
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
6:      say     "\n"
        show    "in the code at   ", elr_el1
        number  "called from      ", x28
        number  "stack            ", sp
        show    "processor's word ", esr_el1
        number  "kind of entry    ", x27
        at      x19, stopped                    // core 0 no longer calms the watchdog
        mov     w0, #1
        str     w0, [x19]
9:      wfe                                     // the watchdog brings the phone back
        b       9b

        .balign 2048
        .globl  vectors
vectors:
        .irp    n, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15
        .balign 128
        mov     x27, #\n
        b       fault
        .endr
        .balign 128
        .bss
        .balign 64
        .globl  stopped
stopped:.skip   64
