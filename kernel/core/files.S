// SPDX-License-Identifier: GPL-2.0-only
// What the kernel carries with it: the first programs and the logo. build.sh says where they are.
        .section .rodata
        .macro  file name
        .globl  \name, \name\()_end
        .balign 8
\name:  .incbin "\name\().bin"
\name\()_end:
        .endm
        file    button
        file    counter
        file    sums
#if PROGRAMS > 3
        file    network
        file    talk
#endif
#ifdef HARM
        .globl  bad, bad_end
        .balign 8
bad:    .incbin "bad.bin"                       // all of them: name, length, program
bad_end:
#if PROGRAMS > 3
        file    vain
        file    claims
#endif
#endif

        .section .pictures, "a"
        file    logo                            // width, height, dots: see picture.py
