/* SPDX-License-Identifier: GPL-2.0-only */
/* Where everything is. The start program of the phone puts us at 0x80000. */
ENTRY(_start)
SECTIONS
{
        . = 0x80000;
        .text : { *start.o(.text) *(.text*) }           /* read and run */
        . = ALIGN(4096); text_end = .;
        .rodata : { *(.rodata*) *(.pictures) }          /* only read */
        . = ALIGN(4096); image_end = .;
        ASSERT(image_end <= 0x200000, "the image no longer fits into the first 2 MB")
        .data : { *(.data*) }
        ASSERT(SIZEOF(.data) == 0, "memory that can be written always starts as zero")

        /* What can be written, never run. It is not in the image, start.S clears it. */
        . = 0x200000; room = .;
        .bss (NOLOAD) : {
                map = .; . += 5 * 4096; map_end = .;    /* on no page of the map */
                data = .; *(.bss*) *(COMMON)
                . = ALIGN(4096); data_end = .;
                stacks = .; . += 4 * 5 * 4096;          /* for each core one page of nothing, then 16 KB */
        }
        room_end = .;
        ASSERT(room_end <= 0x400000, "too much memory")
        /DISCARD/ : { *(.comment) *(.note*) *(.eh_frame*) }
}
