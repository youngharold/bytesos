// SPDX-License-Identifier: GPL-2.0-only
// The lowest layer on a computer: where faults, interrupts and questions arrive, and the
// way into a program and back. A program runs in ring 3 with a map of its own.
        .macro  strict                          // a program can switch off that we never touch its pages
        pushfq
        andl    $~0x40000, (%rsp)
        popfq
        .endm

        .text
        .globl  entries
        .balign 16
entries:                                        // 256 of them, 16 bytes each
        .set    n, 0
        .rept   256
        .balign 16
        .if     (n == 8) || ((n >= 10) && (n <= 14)) || (n == 17) || (n == 21) || (n == 29) || (n == 30)
        .else
        push    $0                              // the processor gives no word for this one
        .endif
        push    $n
        .if     (n == 2) || (n == 8) || (n == 18)
        jmp     ours                            // these come on a stack of their own, see traps.c
        .else
        jmp     arrived
        .endif
        .set    n, n + 1
        .endr

// on the stack: number, word, rip, cs, flags, rsp, ss
arrived:
        testb   $3, 24(%rsp)
        jnz     left
ours:   strict
        push    %rax
        push    %rcx
        push    %rdx
        push    %rbx
        push    %rbp
        push    %rsi
        push    %rdi
        push    %r8
        push    %r9
        push    %r10
        push    %r11
        push    %r12
        push    %r13
        push    %r14
        push    %r15
        cld
        mov     %rsp, %rdi
        mov     %rsp, %rbp
        and     $-16, %rsp
        call    in_kernel                       // traps.c: an interrupt, or it does not come back
        mov     %rbp, %rsp
        pop     %r15
        pop     %r14
        pop     %r13
        pop     %r12
        pop     %r11
        pop     %r10
        pop     %r9
        pop     %r8
        pop     %rdi
        pop     %rsi
        pop     %rbp
        pop     %rbx
        pop     %rdx
        pop     %rcx
        pop     %rax
        add     $16, %rsp
        iretq

// run(frame, map): the program runs until something happens. Gives the number of the entry
        .globl  run
        .balign 16
run:    push    %rbx
        push    %rbp
        push    %r12
        push    %r13
        push    %r14
        push    %r15
        push    %rdi
        mov     %rsp, tss+4(%rip)               // here an entry from ring 3 begins to write
        mov     %rsi, %cr3
        pushq   $0x1b                           // ss
        pushq   104(%rdi)                       // rsp
        mov     136(%rdi), %rax                 // what it compared last
        and     $0x8d5, %eax
        or      $0x202, %eax                    // interrupts can come
        push    %rax
        pushq   $0x23                           // cs
        pushq   112(%rdi)                       // rip
        mov     120(%rdi), %rax
        mov     128(%rdi), %rcx
        mov     96(%rdi), %r15
        mov     88(%rdi), %r14
        mov     80(%rdi), %r13
        mov     72(%rdi), %r12
        mov     64(%rdi), %r11
        mov     56(%rdi), %r10
        mov     48(%rdi), %r9
        mov     40(%rdi), %r8
        mov     32(%rdi), %rbp
        mov     24(%rdi), %rbx
        mov     16(%rdi), %rdx
        mov     8(%rdi), %rsi
        mov     0(%rdi), %rdi
        iretq

left:   strict
        push    %rdi                            // 0 rdi, 8 number, 16 word, 24 rip, 32 cs, 40 flags, 48 rsp, 56 ss, 64 frame
        mov     64(%rsp), %rdi
        mov     %rsi, 8(%rdi)
        mov     %rdx, 16(%rdi)
        mov     %rbx, 24(%rdi)
        mov     %rbp, 32(%rdi)
        mov     %r8, 40(%rdi)
        mov     %r9, 48(%rdi)
        mov     %r10, 56(%rdi)
        mov     %r11, 64(%rdi)
        mov     %r12, 72(%rdi)
        mov     %r13, 80(%rdi)
        mov     %r14, 88(%rdi)
        mov     %rax, 120(%rdi)
        mov     %rcx, 128(%rdi)
        pop     %rax
        mov     %rax, 0(%rdi)
        pop     %rax                            // the number, which run() gives back
        mov     0(%rsp), %rcx
        mov     %rcx, 144(%rdi)
        mov     8(%rsp), %rcx
        mov     %rcx, 112(%rdi)
        mov     24(%rsp), %rcx
        mov     %rcx, 136(%rdi)
        mov     32(%rsp), %rcx
        mov     %rcx, 104(%rdi)
        add     $56, %rsp
        cld
        pop     %r15
        pop     %r14
        pop     %r13
        pop     %r12
        pop     %rbp
        pop     %rbx
        ret

        .globl  tables_load                     // rdi: gdt, rsi: idt (each with its length before)
tables_load:
        lgdt    (%rdi)
        lidt    (%rsi)
        mov     $0x10, %eax
        mov     %eax, %ds
        mov     %eax, %es
        mov     %eax, %ss
        xor     %eax, %eax
        mov     %eax, %fs
        mov     %eax, %gs
        mov     $0x28, %eax
        ltr     %ax
        pop     %rax
        pushq   $0x08
        push    %rax
        lretq

        .globl  go_on                           // rdi: the new stack, rsi: where to
go_on:  mov     %rdi, %rsp
        xor     %ebp, %ebp
        push    %rbp
        jmp     *%rsi

        .section .note.GNU-stack, "", @progbits
