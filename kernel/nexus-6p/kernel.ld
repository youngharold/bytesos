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
                map = .; map_size = 40 * 4096; . += map_size;    /* on no page of the map */
                data = .; *(.bss*) *(COMMON)
                . = ALIGN(4096); data_end = .;
                stacks = .; . += 4 * 5 * 4096;          /* one for each core */
        }
        room_end = .;
        .rooms (NOLOAD) : { rooms = .; . += 3 * 0x90000; rooms_end = .; }        /* of the programs, cleared for each */
        ASSERT(rooms_end <= 0x1000000, "too much memory")
        /DISCARD/ : { *(.comment) *(.note*) *(.eh_frame*) }
}
