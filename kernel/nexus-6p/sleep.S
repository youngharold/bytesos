// SPDX-License-Identifier: GPL-2.0-only
// Interrupts reach us here, and here a core goes off and comes back.
#include "kernel.h"

start   interrupted                             // keep what C may change, everything else it keeps
        sub     sp, sp, #192
        stp     x0, x1, [sp]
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
        bl      interrupt                       // time.c
        ldp     x0, x1, [sp, #160]
        msr     elr_el1, x0
        msr     spsr_el1, x1
        ldp     x29, x30, [sp, #144]
        ldp     x16, x17, [sp, #128]
        ldp     x14, x15, [sp, #112]
        ldp     x12, x13, [sp, #96]
        ldp     x10, x11, [sp, #80]
        ldp     x8, x9, [sp, #64]
        ldp     x6, x7, [sp, #48]
        ldp     x4, x5, [sp, #32]
        ldp     x2, x3, [sp, #16]
        ldp     x0, x1, [sp]
        add     sp, sp, #192
        eret

// off: the firmware switches this core off. An interrupt switches it on again, then it
// begins at `awake` with nothing but its number. x0: 1 = the shared cache may go as well.
// The firmware may also come back at once, because something was waiting already. We do not
// know how much it had taken down by then, so both ways set up everything again.
// Back: x0 1 = it was off, x1 the firmware's answer if it was not
start   off
        stp     x29, x30, [sp, #-96]!
        stp     x19, x20, [sp, #16]
        stp     x21, x22, [sp, #32]
        stp     x23, x24, [sp, #48]
        stp     x25, x26, [sp, #64]
        stp     x27, x28, [sp, #80]
        mrs     x2, mpidr_el1
        and     x2, x2, #3
        at      x1, records
        add     x1, x1, x2, lsl #6
        mov     x3, sp
        str     x3, [x1, #ASLEEP]
        msr     daifset, #4                     // no error while half of it is gone, core_on lets them in
        mov     x2, x0
        li      x0, 0x82000102
        mov     x1, #1
        mov     x6, #0
        smc     #0
        mov     x19, x0
        bl      core_on
        bl      map_on
        mov     x0, #0
        mov     x1, x19
        b       1f
start   awake
        msr     daifset, #15
        msr     spsel, #1
        bl      core_on
        bl      map_on
        mrs     x2, mpidr_el1
        and     x2, x2, #3
        at      x1, records
        add     x1, x1, x2, lsl #6
        ldr     x3, [x1, #ASLEEP]
        mov     sp, x3
        mov     x0, #1
        mov     x1, #0
1:      ldp     x27, x28, [sp, #80]
        ldp     x25, x26, [sp, #64]
        ldp     x23, x24, [sp, #48]
        ldp     x21, x22, [sp, #32]
        ldp     x19, x20, [sp, #16]
        ldp     x29, x30, [sp], #96
        ret
