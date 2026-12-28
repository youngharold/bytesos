// SPDX-License-Identifier: GPL-2.0-only
// The map of the memory: only what we need is there at all, and each part only for its
// purpose. The map itself is on no page of it, so nobody can change it later.
#include "kernel.h"
        .equ    ONLY_DATA, 3 << 53              // nothing in there is ever run
        .equ    CODE,      1 << 54 | 0x783      // read and run, never write
        .equ    CONSTANT,  ONLY_DATA | 0x783    // read
        .equ    DATA,      ONLY_DATA | 0x703    // read and write
        .equ    PLAIN,     ONLY_DATA | 0x705    // others look at it as well, so no cache. 2 MB each
        .equ    DEVICE,    ONLY_DATA | 0x409    // 2 MB each

        .macro  big first, attributes, table    // one step of 2 MB
        ldr     x6, =((\first & 0xffe00000) | \attributes)
        str     x6, [\table, #(((\first >> 21) & 511) * 8)]
        .endm
        .macro  pages from, to, attributes      // steps of 4 KB
        at      x4, \from
        at      x5, \to
        ldr     x6, =\attributes
        bl      pages
        .endm

// clear: everything that can be written starts as zero. The caches are still off, and may
// remember what was there before
start   clear
        mov     x7, x30
        bl      forget
        at      x0, room
        at      x1, room_end
1:      stp     xzr, xzr, [x0], #16
        cmp     x0, x1
        b.lo    1b
        bl      forget
        ret     x7
forget: at      x0, room
        at      x1, room_end
        dsb     sy
1:      dc      ivac, x0
        add     x0, x0, #64
        cmp     x0, x1
        b.lo    1b
        dsb     sy
        ret

start   draw_map
        mov     x7, x30
        at      x0, map                         // +0 the four GB, +1 the first, +2 the last,
        add     x1, x0, #0x1000                 // +3 our code, +4 what we can write
        add     x2, x0, #0x2000
        add     x3, x0, #0x3000
        orr     x4, x1, #3
        str     x4, [x0]
        orr     x4, x2, #3
        str     x4, [x0, #(3 * 8)]
        orr     x4, x3, #3
        str     x4, [x1]
        add     x4, x4, #0x1000
        str     x4, [x1, #8]

        pages   _start, text_end, CODE
        pages   text_end, image_end, CONSTANT
        pages   data, data_end, DATA
        at      x4, stacks
        mov     w8, #CORES
1:      add     x4, x4, #0x1000                 // the page of nothing
        add     x5, x4, #0x4000
        bl      pages
        subs    w8, w8, #1
        b.ne    1b

        ldr     x6, =(SCREEN | PLAIN)
        mov     x5, #((LINE * LINES + 0x1fffff) >> 21)
        add     x4, x1, #((SCREEN >> 21) * 8)
2:      str     x6, [x4], #8
        add     x6, x6, #0x200000
        subs    x5, x5, #1
        b.ne    2b
        big     LOG, PLAIN, x1
        big     CHIP, DEVICE, x2
        big     DISPLAY, DEVICE, x2
        bl      forget                          // the map was written past the caches
        ret     x7

// pages: x4 to x5 in steps of 4 KB with the attributes x6, x3 is the table of the first 4 MB
pages:  orr     x9, x4, x6
        lsr     x10, x4, #12
        str     x9, [x3, x10, lsl #3]
        add     x4, x4, #0x1000
        cmp     x4, x5
        b.lo    pages
        ret

// map_on: from here on the map is valid for this core, and its caches work
start   map_on
        ldr     x1, =0x0444ff                   // cached, plain, device
        msr     mair_el1, x1
        ldr     x1, =0x803520                   // 4 GB, pages of 4 KB, one map
        msr     tcr_el1, x1
        at      x0, map
        msr     ttbr0_el1, x0
        isb
        tlbi    vmalle1
        ic      iallu
        dsb     sy
        isb
        mrs     x1, sctlr_el1
        ldr     x2, =0x8100d                    // the map, both caches, a straight stack, and
        orr     x1, x1, x2                      // what can be written can never be run
        msr     sctlr_el1, x1
        isb
        ret
        .ltorg
