// SPDX-License-Identifier: GPL-2.0-only
// The way into a program and back. A program runs at the lowest level of the processor
// (EL0), with a map of its own: its memory, its code, its stack. That is the second wall.
// The first one is the check, see ../core/check.c.
#include "kernel.h"

// run: x0 its registers, x1 its map. Comes back when something happens, with the number of
// the entry in the vectors: 8 = the program did something, 9 = an interrupt. Errors wait until
// the caller has read why, see enter() in programs.c
start   run
        stp     x29, x30, [sp, #-96]!
        stp     x19, x20, [sp, #16]
        stp     x21, x22, [sp, #32]
        stp     x23, x24, [sp, #48]
        stp     x25, x26, [sp, #64]
        stp     x27, x28, [sp, #80]
        msr     tpidr_el1, x0
        msr     ttbr0_el1, x1
        msr     tpidr_el0, xzr                  // two more places where something could be left
        msr     tpidrro_el0, xzr
        msr     daifset, #4                     // no error between here and the program
        ldp     x2, x3, [x0, #248]
        msr     sp_el0, x2
        msr     elr_el1, x3
        ldr     x2, [x0, #264]                  // what it compared last
        and     x2, x2, #0xf0000000
        mov     x4, #0x240                      // EL0, interrupts can come
        orr     x2, x2, x4
        msr     spsr_el1, x2
        isb
        ldp     x16, x17, [x0, #128]
        ldr     x30, [x0, #240]
        .irp    n, 12, 13, 14, 15, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29
        mov     x\n, #0                         // it cannot name them, and finds nothing of ours
        .endr
        ldp     x10, x11, [x0, #80]
        ldp     x8, x9, [x0, #64]
        ldp     x6, x7, [x0, #48]
        ldp     x4, x5, [x0, #32]
        ldp     x2, x3, [x0, #16]
        ldp     x0, x1, [x0]
        eret

start   left                                    // from the vectors, x18 is the number of the entry
        str     x0, [sp, #-16]!
        mrs     x0, tpidr_el1
        stp     x2, x3, [x0, #16]
        stp     x4, x5, [x0, #32]
        stp     x6, x7, [x0, #48]
        stp     x8, x9, [x0, #64]
        stp     x10, x11, [x0, #80]
        stp     x16, x17, [x0, #128]
        str     x30, [x0, #240]
        ldr     x2, [sp], #16
        stp     x2, x1, [x0]
        mrs     x2, sp_el0
        mrs     x3, elr_el1
        stp     x2, x3, [x0, #248]
        mrs     x2, spsr_el1
        str     x2, [x0, #264]
        mov     x0, x18
        mov     x18, #0
        ldp     x27, x28, [sp, #80]
        ldp     x25, x26, [sp, #64]
        ldp     x23, x24, [sp, #48]
        ldp     x21, x22, [sp, #32]
        ldp     x19, x20, [sp, #16]
        ldp     x29, x30, [sp], #96
        ret
