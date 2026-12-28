// SPDX-License-Identifier: GPL-2.0-only
// Names, addresses and small helpers that all parts share. Every address was found
// on the real phone, README.md says how.

        .equ    LOG,       0x1fe70000           // survives a restart
        .equ    LOG_ROOM,  0x100000 - 12
        .equ    CORES,     4                    // the small ones
        .equ    CHIP,      0xf9000000           // what belongs to the processors: interrupts, clocks, power
        .equ    L2_POWER,  0xf900d014
        .equ    WATCHDOG,  0xf9017000           // counts at 32765 Hz
        .equ    CORE_0,    0xf908b000           // the power switches of a core, 0x10000 from one to the next
        .equ    DISPLAY,   0xfd901000           // the display chip
        .equ    WAY,       0xfd902000           // its way to the screen, as the start program left it
        .equ    SCREEN,    0x03400000           // 1440 x 2560 dots, blue green red
        .equ    LINE,      1440 * 3
        .equ    LINES,     2560
        .equ    SECONDS,   20                   // then the watchdog may bite

// what a core tells the others about itself, one line of the cache for each
        .equ    HERE,      0                    // when it arrived, 0 = it is off
        .equ    WHO,       8
        .equ    STACK,     16
        .equ    LEVEL,     24
        .equ    RESULT,    32
        .equ    TOOK,      40
        .equ    RECORD,    64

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
