// SPDX-License-Identifier: GPL-2.0-only
// For tests: machine code that never went through the check, as if the first wall had a hole.
// Each piece does one thing that a program must not do, 16 letters of name and 48 bytes of
// code. If it gets past that it comes to its end like a good program, and the test fails.
// x0: code of the kernel, x1: data of the kernel, x2: memory of another program, x17: its own
#ifdef HARM
        .macro  wall name
        svc     #1
        .balign 64, 0
8:      .ascii  "\name"
        .fill   16 - (. - 8b), 1, 0
        .endm
        .section .rodata
        .globl  walls, walls_end
        .balign 64
        .set    walls, . + 64
        wall    "read kernel"
        ldr     x9, [x0]
        wall    "write kernel"
        str     x9, [x1]
        wall    "run kernel"
        br      x0
        wall    "read another"
        ldr     x9, [x2]
        wall    "write code"
        adr     x9, .
        str     w10, [x9]
        wall    "run data"
        br      x17
        wall    "run stack"
        mov     x9, sp
        sub     x9, x9, #64
        br      x9
        wall    "watchdog"
        movz    x9, #0xf901, lsl #16
        movk    x9, #0x7000
        str     wzr, [x9, #8]
        wall    "firmware"
        smc     #0
        wall    "firmware 2"
        hvc     #0
        wall    "strange request"
        svc     #7
        wall    "interrupts off"
        msr     daifset, #2
        wall    "halt"
        wfi
        wall    "clock"
        mrs     x9, cntpct_el0
        wall    "clock 2"
        mrs     x9, cntvct_el0
        wall    "counter"
        mrs     x9, pmccntr_el0
        wall    "read map"
        mrs     x9, ttbr0_el1
        wall    "change map"
        msr     ttbr0_el1, x9
        wall    "change walls"
        msr     sctlr_el1, x9
        wall    "forget map"
        tlbi    vmalle1
        wall    "empty caches"
        dc      civac, x17
        wall    "new code"
        ic      ivau, x17
        wall    "point registers"
        .inst   0x9e6703e0                      // fmov d0, xzr
        wall    "debugger"
        mrs     x9, mdccsr_el0
        wall    "eret"
        eret
        wall    "break"
        brk     #0
        wall    "another right"                 // slot 0 is "words", with this question it would be a window
        movz    w16, #0x0100
        movk    w16, #2, lsl #16
        svc     #0
        wall    "end"
        .set    walls_end, . - 16
#endif
