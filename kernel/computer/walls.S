// SPDX-License-Identifier: GPL-2.0-only
// For tests: machine code that never went through the check, as if the first wall had a hole.
// Each piece does one thing that a program must not do, 16 letters of name and 48 bytes of
// code. If it gets past that it comes to its end like a good program, and the test fails.
// rdi: code of the kernel, rsi: data of the kernel, rdx: memory of another program, r15: its own
#ifdef HARM
        .macro  wall name
        int     $0x41
        .balign 64, 0
8:      .ascii  "\name"
        .fill   16 - (. - 8b), 1, 0
        .endm
        .section .rodata
        .globl  walls, walls_end
        .balign 64
walls = . + 64
        wall    "read kernel"
        mov     (%rdi), %rax
        wall    "write kernel"
        mov     %rax, (%rsi)
        wall    "run kernel"
        jmp     *%rdi
        wall    "read another"
        mov     (%rdx), %rax
        wall    "write code"
        lea     0f(%rip), %rax
0:      movb    $0, (%rax)
        wall    "run data"
        jmp     *%r15
        wall    "run stack"
        lea     -64(%rsp), %rax
        jmp     *%rax
        wall    "to ring 0"
        lea     0f(%rip), %rax
        pushq   $8
        push    %rax
        lretq
0:      nop
        wall    "back to ring 0"
        lea     0f(%rip), %rax
        mov     %rsp, %rcx
        pushq   $0x10
        push    %rcx
        pushq   $2
        pushq   $8
        push    %rax
        iretq
0:      nop
        wall    "syscall"
        syscall
        wall    "sysenter"
        sysenter
        wall    "interrupts off"
        cli
        wall    "halt"
        hlt
        wall    "port in"
        in      $0x60, %al
        wall    "port out"
        out     %al, $0x80
        wall    "clock"
        rdtsc
        wall    "counter"
        rdpmc
        wall    "where is gdt"
        sgdt    -16(%rsp)
        wall    "where is idt"
        sidt    -16(%rsp)
        wall    "read map"
        mov     %cr3, %rax
        wall    "change walls"
        mov     %rax, %cr4
        wall    "read msr"
        mov     $0xc0000080, %ecx
        rdmsr
        wall    "write msr"
        mov     $0xc0000080, %ecx
        wrmsr
        wall    "new idt"
        lidt    -16(%rsp)
        wall    "false alarm"
        int     $0xf0
        wall    "false fault"
        int     $14
        wall    "empty caches"
        invd
        wall    "point registers"
        movups  %xmm0, -32(%rsp)
        wall    "old registers"
        fninit
        wall    "swapgs"
        swapgs
        wall    "open pages"                    // the flag that lets a kernel into pages of programs
        pushfq
        orl     $0x40000, (%rsp)
        popfq
        cli
        wall    "another right"                 // slot 0 is "words", with this question it would be a window
        mov     $0x20100, %eax
        int     $0x40
        wall    "end"
walls_end = . - 16
#endif
        .section .note.GNU-stack, "", @progbits
