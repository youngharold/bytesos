// SPDX-License-Identifier: GPL-2.0-only
// The start from an old BIOS. The loader has put us somewhere below 4 GB, the processor works
// with 32 bits and without a map. esi: a table with what the loader knows, see old.c. We clear
// what was not in the file, draw a first map of 4 GB and go on with 64 bits.
#define PAGE_  4096
#define STACK_ 0x4000
        .section .text.first, "ax", @progbits
        .code32
        .globl  old_start
old_start:
.Lhere:
        cli
        cld
        lea     0x1e8(%esi), %esp               // four bytes of the table are meant for this
        call    1f
1:      pop     %ebp
        sub     $(1b - .Lhere), %ebp            // where we are
        mov     $0x80000000, %eax
        cpuid
        cmp     $0x80000001, %eax
        jb      9f
        mov     $0x80000001, %eax
        cpuid
        bt      $29, %edx
        jnc     9f                              // a processor with 32 bits only

        lea     zero_begin - .Lhere(%ebp), %edi
        lea     zero_end - .Lhere(%ebp), %ecx
        sub     %edi, %ecx
        shr     $2, %ecx
        xor     %eax, %eax
        rep stosl
        lea     stack_of_kernel - .Lhere + PAGE_ + STACK_(%ebp), %esp

        lea     first_map - .Lhere(%ebp), %ebx  // one page points to the next, the last four hold 2048
        lea     0x1003(%ebx), %eax              // pieces of 2 MB
        mov     %eax, (%ebx)
        lea     0x2003(%ebx), %eax
        mov     $4, %ecx
        lea     0x1000(%ebx), %edi
2:      mov     %eax, (%edi)
        add     $0x1000, %eax
        add     $8, %edi
        loop    2b
        lea     0x2000(%ebx), %edi
        mov     $0x83, %eax
        mov     $2048, %ecx
3:      mov     %eax, (%edi)
        add     $0x200000, %eax
        add     $8, %edi
        loop    3b

        mov     %cr4, %eax
        or      $0x20, %eax
#ifdef FIVE                                     // for tests: a map with five levels
        lea     0x6000(%ebx), %edx
        lea     3(%ebx), %ecx
        mov     %ecx, (%edx)
        mov     %edx, %ebx
        or      $0x1000, %eax
#endif
        mov     %eax, %cr4
        mov     %ebx, %cr3
        mov     $0xc0000080, %ecx
        rdmsr
        or      $0x100, %eax
        wrmsr
        lea     first_table - .Lhere(%ebp), %eax
        mov     %eax, first_where + 2 - .Lhere(%ebp)
        lgdt    first_where - .Lhere(%ebp)
        lea     4f - .Lhere(%ebp), %eax
        push    $8
        push    %eax
        mov     %cr0, %eax
        or      $0x80000001, %eax
        mov     %eax, %cr0
        lret
9:      movl    $0, -4(%esp)                    // nothing we can do here: the computer starts again
        movl    $0, -8(%esp)
        lidt    -8(%esp)
        int3

        .code64
4:      mov     %esp, %esp                      // the upper half was not defined
        mov     $0x10, %eax
        mov     %eax, %ds
        mov     %eax, %es
        mov     %eax, %ss
        mov     %esi, %edi
        xor     %ebp, %ebp
        call    old_main                        // it does not come back

        .balign 8
first_table:
        .quad   0, 0x00af9b000000ffff, 0x00cf93000000ffff
first_where:
        .word   23
        .long   0

        .bss
        .balign 4096
first_map:
        .skip   7 * 4096
        .section .note.GNU-stack, "", @progbits
