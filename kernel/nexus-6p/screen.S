// SPDX-License-Identifier: GPL-2.0-only
// The screen: 1440 x 2560 dots, three bytes each. It is read from its short edge, so
// pictures lie on their side.
#include "kernel.h"
        .equ    SENT, 0x300                     // both halves of the picture have arrived

start   logo                                    // black, the logo in the middle, on the screen
        stp     x29, x30, [sp, #-16]!
        li      x0, SCREEN
        ldr     x1, =(LINE * LINES)
1:      stp     xzr, xzr, [x0]
        stp     xzr, xzr, [x0, #16]
        stp     xzr, xzr, [x0, #32]
        stp     xzr, xzr, [x0, #48]
        add     x0, x0, #64
        subs    x1, x1, #64
        b.ne    1b
        show    "black at     ", cntpct_el0
        at      x0, logo_picture
        mov     x1, #((LINES - 1500) / 2)
        mov     x2, #((1440 - 324) / 2)
        bl      picture
        show    "logo at      ", cntpct_el0
        bl      push
        show    "on screen at ", cntpct_el0
        ldp     x29, x30, [sp], #16
        ret

start   push                                    // hand the memory over to the screen once, it
        li      x0, WAY                         // keeps its picture by itself
        li      x1, DISPLAY
        mov     w2, #SENT
        str     w2, [x1, #0x18]                 // forget the last time
        mov     w2, #1
        dsb     sy
        str     w2, [x0, #0x1c]
        mrs     x3, cntpct_el0                  // and wait until both halves are through. A second
        mrs     x4, cntfrq_el0                  // picture on top of the first comes out slanted
        add     x3, x3, x4, lsr #2
1:      ldr     w2, [x1, #0x14]
        and     w2, w2, #SENT
        cmp     w2, #SENT
        b.eq    2f
        mrs     x2, cntpct_el0
        cmp     x2, x3
        b.lo    1b
        say     "THE SCREEN DOES NOT ANSWER\n"
        b       .
2:      ret

start   picture                                 // x0 the picture, x1 dots from the left, x2 from the top
        li      x4, SCREEN
        mov     x5, #(LINES - 1)
        sub     x5, x5, x1
        mov     x6, #LINE
        madd    x5, x5, x6, x4
        add     x5, x5, x2, lsl #1
        add     x5, x5, x2
        ldp     w7, w8, [x0], #8                // wide, high
        add     w8, w8, w8, lsl #1
1:      mov     x9, x5
        subs    w10, w8, #32
        b.lo    3f
2:      ldp     x11, x12, [x0], #16
        ldp     x13, x14, [x0], #16
        stp     x11, x12, [x9], #16
        stp     x13, x14, [x9], #16
        subs    w10, w10, #32
        b.hs    2b
3:      adds    w10, w10, #32
        b.eq    5f
4:      ldrb    w11, [x0], #1
        strb    w11, [x9], #1
        subs    w10, w10, #1
        b.ne    4b
5:      sub     x5, x5, x6
        subs    w7, w7, #1
        b.ne    1b
        ret
        .ltorg

        .section .pictures, "a"
        .balign 16
logo_picture:
        .incbin "out/logo.bin"
