// SPDX-License-Identifier: GPL-2.0-only
// What happens at a fault, an interrupt or a question of a program.
#include "pc.h"

struct { u32 none; u64 ring_0, ring_1, ring_2, none_2, spare[7], none_3; u16 none_4, ports; } __attribute__((packed)) tss;
static u64 gdt[7] __attribute__((aligned(16)));
static struct { u16 low, code; u8 stack, kind; u16 middle; u32 high, none; } idt[256] __attribute__((aligned(16)));
struct where { u16 length; u64 at; } __attribute__((packed));
void tables_load(const struct where *, const struct where *);
void in_kernel(u64 *);
extern u8 entries[], text_begin[];

void tables_on(void)
{
        u64 t = (u64)&tss;
        gdt[1] = 0x00af9b000000ffff;                    // our code, our data
        gdt[2] = 0x00cf93000000ffff;
        gdt[3] = 0x00cff3000000ffff;                    // the data of programs, their code
        gdt[4] = 0x00affb000000ffff;
        gdt[5] = 0x0000890000000000 | (sizeof tss - 1) | (t & 0xffffff) << 16 | (t >> 24 & 0xff) << 56;
        gdt[6] = t >> 32;
        tss.spare[0] = (u64)stack_for_faults + 2 * PAGE;
        tss.ports = sizeof tss;                         // no ports for programs
        for (u32 i = 0; i < 256; i++) {
                u64 a = (u64)entries + i * 16;
                idt[i].low = a;
                idt[i].middle = a >> 16;
                idt[i].high = a >> 32;
                idt[i].code = 8;
                idt[i].stack = i == 2 || i == 8 || i == 18;
                idt[i].kind = i == 0x40 || i == 0x41 ? 0xee : 0x8e;     // only these two can be called
        }
        struct where g = { sizeof gdt - 1, (u64)gdt }, d = { sizeof idt - 1, (u64)idt };
        tables_load(&g, &d);
}

void in_kernel(u64 *s)                          // 15 registers, number, word, rip, cs, flags, rsp, ss
{
        static u32 again;
        u64 number = s[15], word = s[16], at;
        if (number >= 0x20) {
                interrupt(number);
                return;
        }
        if (again++)                            // a fault in the report about a fault
                restart();
        asm volatile("mov %%cr2, %0" : "=r"(at));
        print("FAULT: it ");
        if (number == 8) {
                print("ran out of stack near "); hex(at);
        } else if (number == 14) {
                print(word & 16 ? "jumped to " : word & 2 ? "wrote to " : "read from ");
                hex(at);
                print(word & 1 ? ", which it may not" : ", where nothing is");
        } else {
                print("did something else");
        }
        print("\nin the code at   "); hex(s[17]);
        print(", from its begin "); hex(s[17] - (u64)text_begin);
        print("\nstack            "); hex(s[20]);
        print("\nprocessor's word "); hex(word);
        print("\nkind of entry    "); hex(number); line();
        restart();
}

u32 well;                                       // it came to its end as it should
void restart(void)
{
        static const struct where none;
        static u32 once;                        // a fault in print() must not bring us here again and again
        asm volatile("cli");
        if (!once++)
                print("restart\n");
#ifdef TRY
        if (!well)                              // time to read what went wrong
                for (u64 from = now(); now() - from < 40000000000;)     // 10 to 40 seconds
                        asm volatile("pause");
#endif
        out(0xcf9, 2);                          // the way most computers have
        out(0xcf9, 6);
        for (u32 i = 0; i < 1000000; i++)
                in(0x61);
        if (in(0x64) != 0xff)
                out(0x64, 0xfe);                // the old way, by the keyboard chip
        for (u32 i = 0; i < 1000000; i++)
                in(0x61);
        asm volatile("lidt %0; int3" :: "m"(none));     // the way every computer has: a fault without a table
        for (;;)
                asm volatile("hlt");
}
