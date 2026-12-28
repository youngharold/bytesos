// The Bytes Kernel on a Nexus 6P: it draws its own screen.
// Nothing runs underneath. The start program of the phone puts this code into
// memory, jumps to its first byte and is gone.
//
// x19 start of our code   x20 the clock's speed   x21 the watchdog   x22 device tree
// x23 when we started     x24 seconds awake       x25 the screen's memory
// x18 1 after a fault

        .equ    LOG,       0x1fe70000           // survives a restart
        .equ    LOG_ROOM,  0x100000 - 12
        .equ    WATCHDOG,  0xf9017000           // counts at 32765 Hz
        .equ    DISPLAY,   0xfd901000           // the display chip
        .equ    WAY,       0xfd902000           // its way to the screen, as the start program left it
        .equ    SENT,      0x300                // both halves of the picture have arrived
        .equ    SCREEN,    0x03400000           // 1440 x 2560 dots, blue green red
        .equ    LINE,      1440 * 3
        .equ    LINES,     2560
        .equ    SECONDS,   20                   // then the watchdog may bite
        .equ    TABLES,    4 * 4096             // the map of the memory, right behind our code
        .equ    ONLY_DATA, 3 << 53              // nothing in there is ever run
        .equ    PLAIN,     ONLY_DATA | 0x705    // others look at it as well, so no cache
        .equ    DEVICE,    ONLY_DATA | 0x409
        .equ    CODE,      1 << 54 | 0x783      // read and run, never write

        .macro  li reg, value
        movz    \reg, #((\value) & 0xffff)
        movk    \reg, #(((\value) >> 16) & 0xffff), lsl #16
        .endm
        .macro  say text
        adr     x0, 7f
        bl      print
        b       8f
7:      .asciz  "\text"
        .balign 4
8:
        .endm
        .macro  show text, reg
        say     "\text"
        mrs     x0, \reg
        bl      hex
        bl      line
        .endm
        .globl  _start
_start: b       begin                           // 64 bytes that the start program looks at
        .long   0
        .quad   0, _end - _start + TABLES, 0, 0, 0, 0
        .ascii  "ARM\x64"
        .long   0

begin:  msr     daifset, #15                    // nobody interrupts us
        mov     x22, x0
        adr     x19, _start
        mrs     x23, cntpct_el0
        mrs     x20, cntfrq_el0
        mov     x18, #0
        adr     x0, vectors                     // from here on a fault ends in a report
        msr     vbar_el1, x0
        mov     x0, #0xfc                       // wake a waiting processor every few milliseconds
        msr     cntkctl_el1, x0
        isb
        li      x21, WATCHDOG
        str     wzr, [x21, #8]                  // off, new times, on: 6 seconds from here
        li      x1, (32765 * 6)
        str     w1, [x21, #0x10]
        str     w1, [x21, #0x14]
        mov     w1, #1
        str     w1, [x21, #4]
        str     w1, [x21, #8]
        dsb     sy

        li      x0, LOG
        li      x1, 0x43474244                  // the sign by which the log is found again
        str     w1, [x0]
        str     wzr, [x0, #4]
        str     wzr, [x0, #8]
        say     "Bytes Kernel\n"
        say     "started at   "
        mov     x0, x23
        bl      hex
        bl      line
        show    "level        ", CurrentEL
        show    "processor    ", midr_el1
        bl      memory
        show    "memory at    ", cntpct_el0

        li      x25, SCREEN                     // black
        mov     x0, x25
        li      x1, (LINE * LINES)
1:      stp     xzr, xzr, [x0], #16
        subs    x1, x1, #16
        b.ne    1b
        show    "black at     ", cntpct_el0

        adrp    x0, logo
        add     x0, x0, :lo12:logo
        mov     x1, #((LINES - 1500) / 2)
        mov     x2, #((1440 - 324) / 2)
        bl      picture
        show    "logo at      ", cntpct_el0
        bl      push                            // the screen keeps its picture by itself
        show    "on screen at ", cntpct_el0

        mov     x24, #0                         // once a second the watchdog hears from us
2:      str     w24, [x21, #4]
        add     x24, x24, #1
        cmp     x24, #SECONDS
        b.hs    4f
        mul     x26, x24, x20
        add     x26, x26, x23
#if FAULT == 1                                   // for tests: each of these must end in a report
        mov     x1, #0
        ldr     x0, [x1]
#elif FAULT == 2
        adr     x1, _start
        str     x0, [x1]
#elif FAULT == 3
        br      x25
#endif
3:      wfe
        mrs     x0, cntpct_el0
        cmp     x0, x26
        b.lo    3b
        b       2b
4:      show    "end at       ", cntpct_el0
5:      wfe
        b       5b

// memory: only what we need is there at all, and each part only for its purpose.
// The map itself is on no page of it, so nobody can change it later.
memory: adrp    x0, _end
        add     x0, x0, :lo12:_end              // +0 the four GB, +1 the first, +2 the last, +3 our first 2 MB
        mov     x1, x0
        mov     x2, #TABLES
1:      stp     xzr, xzr, [x1], #16
        subs    x2, x2, #16
        b.ne    1b
        add     x1, x0, #0x1000
        add     x2, x0, #0x2000
        add     x3, x0, #0x3000
        orr     x4, x1, #3
        str     x4, [x0]
        orr     x4, x2, #3
        str     x4, [x0, #(3 * 8)]
        orr     x4, x3, #3
        str     x4, [x1]
        adr     x4, _start                      // our code, page by page
        adrp    x5, _end
        ldr     x6, =CODE
1:      orr     x7, x4, x6
        lsr     x8, x4, #12
        str     x7, [x3, x8, lsl #3]
        add     x4, x4, #0x1000
        cmp     x4, x5
        b.lo    1b
        ldr     x6, =(SCREEN | PLAIN)
        mov     x7, #((LINE * LINES + 0x1fffff) >> 21)
        add     x8, x1, #((SCREEN >> 21) * 8)
1:      str     x6, [x8], #8
        add     x6, x6, #0x200000
        subs    x7, x7, #1
        b.ne    1b
        ldr     x6, =((LOG & 0xffe00000) | PLAIN)
        str     x6, [x1, #((LOG >> 21) * 8)]
        ldr     x6, =((WATCHDOG & 0xffe00000) | DEVICE)
        str     x6, [x2, #(((WATCHDOG >> 21) & 511) * 8)]
        ldr     x6, =((DISPLAY & 0xffe00000) | DEVICE)
        str     x6, [x2, #(((DISPLAY >> 21) & 511) * 8)]

        dsb     sy                              // a cache may still remember what was there before
        mov     x1, x0
        mov     x2, #TABLES
1:      dc      ivac, x1
        add     x1, x1, #64
        subs    x2, x2, #64
        b.ne    1b
        dsb     sy
        ldr     x1, =0x0444ff                   // cached, plain, device
        msr     mair_el1, x1
        ldr     x1, =0x803520                   // 4 GB, pages of 4 KB, one map
        msr     tcr_el1, x1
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

// fault: the processor stopped at something that must not be
fault:  cbnz    x18, 9f                         // a fault in the report about a fault
        mov     x18, #1
        say     "FAULT: it "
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
        show    "processor's word ", esr_el1
        show    "kind of entry    ", contextidr_el1
9:      wfe                                     // the watchdog brings the phone back
        b       9b

push:   li      x0, WAY                         // hand the memory over to the screen once
        li      x1, DISPLAY
        mov     w2, #SENT
        str     w2, [x1, #0x18]                 // forget the last time
        mov     w2, #1
        dsb     sy
        str     w2, [x0, #0x1c]
        mrs     x3, cntpct_el0                  // and wait until both halves are through. A second
        add     x3, x3, x20, lsr #2             // picture on top of the first comes out slanted
1:      ldr     w2, [x1, #0x14]
        and     w2, w2, #SENT
        cmp     w2, #SENT
        b.eq    2f
        mrs     x2, cntpct_el0
        cmp     x2, x3
        b.lo    1b
        say     "THE SCREEN DOES NOT ANSWER\n"
        b       4f
2:      ret
4:      b       4b

// where: from the left x1 and the top x2 of the picture to its place in memory, x0
place:  mov     x5, #(LINES - 1)
        sub     x5, x5, x1
        mov     x6, #LINE
        mul     x5, x5, x6
        add     x5, x5, x2, lsl #1
        add     x5, x5, x2
        add     x5, x5, x25
        ret

picture:mov     x28, x30                        // x0 the picture, x1 left, x2 top
        bl      place
        mov     x17, #LINE
        ldp     w7, w8, [x0], #8                // wide, high
        add     w8, w8, w8, lsl #1
1:      mov     x9, x5
        mov     w10, w8
2:      ldrb    w11, [x0], #1
        strb    w11, [x9], #1
        subs    w10, w10, #1
        b.ne    2b
        sub     x5, x5, x17
        subs    w7, w7, #1
        b.ne    1b
        ret     x28

print:  mov     x9, x0                          // text at x0 into the log
        mov     x10, x30
1:      ldrb    w0, [x9], #1
        cbz     w0, 2f
        bl      put
        b       1b
2:      ret     x10

hex:    mov     x11, x0                         // x0 as a number, at least 8 digits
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

line:   mov     w0, #'\n'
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
1:      ret

        .balign 2048
vectors:
        .irp    n, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15
        .balign 128
        mov     x27, #\n
        msr     contextidr_el1, x27
        b       fault
        .endr
        .balign 128
        .ltorg

        .balign 8
logo:   .incbin "out/logo.bin"
        .balign 4096
_end:
