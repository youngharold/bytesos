// SPDX-License-Identifier: GPL-2.0-only
// The small letters for the log on the screen, see letters.py
#ifdef TRY
        .section .rodata
        .globl  letters
letters: .incbin "letters.bin"
#endif
        .section .note.GNU-stack, "", @progbits
