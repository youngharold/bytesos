// SPDX-License-Identifier: GPL-2.0-only
// A computer starts us as a UEFI program. We ask its firmware three things, where the
// screen is, how fast the clock runs and what is in the memory, and send it away.
#include "pc.h"
#ifndef SECONDS
#define SECONDS 5                               // then the computer starts again
#endif
#define CALL __attribute__((ms_abi))
typedef CALL u64 find(void *name, void *, void **);             // functions of the firmware
typedef CALL u64 stall(u64 microseconds);
typedef CALL u64 memory_list(u64 *size, void *, u64 *key, u64 *each, u32 *version);
typedef CALL u64 leave(void *me, u64 key);
#define NOT_HERE (1UL << 63 | 3)                 // the firmware may start something else then
#define PART(of, at, type) (*(type *)((u8 *)(of) + (at)))       // places as the UEFI specification gives them

static void kernel(void)
{
        map_on();
        print("on our map   "); decimal(now_us()); print(" us\n");
        u32 x = (screen.wide - 400) / 2, y = screen.high * 25 / 36;
        programs_start(x, y);
        programs_speed();
        programs_harm();
        programs_walls();

        u64 from = now_us(), next = from, before = asleep;
        for (u32 second = 0; second < SECONDS;) {
                if (now_us() >= next) {
                        next += 1000000;
                        second++;
#if FAULT == 1                                  // for tests: each of these must end in a report
                        if (second == 2) (void)*(volatile u32 *)0;
#elif FAULT == 2
                        if (second == 2) *(volatile u32 *)kernel = 0;
#elif FAULT == 3
                        if (second == 2) ((void (*)(void))rooms)();
#elif FAULT == 4
                        if (second == 2) asm volatile("1: push %rax; jmp 1b");
#endif
#ifdef PRESS                                    // for tests: there is no way in for a finger yet
                        if (second == 2) finger_at(1, x + 200, y + 80);
                        if (second == PRESS) finger_at(0, 0, 0);
#endif
                }
                u64 wake = turn();
                if (wake)
                        rest(wake < next ? wake : next);
        }
        print("asleep       "); decimal((asleep - before) * 1000000 / (now_us() - from)); print(" millionths of the time\n");
        print("rests "); decimal(rests); print(", latest alarm "); decimal(latest);
        print(" us, other interrupts "); decimal(strays); line();
        programs_report();
        restart();
}

CALL u64 efi_main(void *me, void *system);
CALL u64 efi_main(void *me, void *system)
{
        static u8 list[0x10000];
        void *boot = PART(system, 96, void *), *gop = 0;
        struct { u32 a; u16 b, c; u8 d[8]; } name = { 0x9042a9de, 0x23dc, 0x4a38, { 0x96, 0xfb, 0x7a, 0xde, 0xd0, 0x80, 0x51, 0x6a } };
        u64 came = now();
        log_on();
        print("Bytes Kernel\nstarted at   "); hex(came); print("\nprocessor    "); hex(cpuid(1).a); line();
        u64 cr4;
        asm volatile("mov %%cr4, %0" : "=r"(cr4));
        if (cr4 >> 12 & 1 || !(cpuid(0x80000001).d >> 20 & 1)) {
                print("ITS MAP HAS FIVE LEVELS, OR IT CANNOT MARK DATA. We do not know how to live here\n");
                return NOT_HERE;
        }
        if (PART(boot, 320, find *)(&name, 0, &gop) || !gop) {
                print("NO SCREEN\n");
                return NOT_HERE;
        }
        void *mode = PART(gop, 24, void *), *what = PART(mode, 8, void *);
        u32 kind = PART(what, 12, u32);
        screen = (struct screen){ PART(mode, 24, u8 *), PART(what, 4, u32), PART(what, 8, u32), PART(what, 32, u32), !kind };
        print("screen       "); decimal(screen.wide); print(" x "); decimal(screen.high);
        print(" at "); hex((u64)screen.at); print(", kind "); decimal(kind); line();
        if (kind > 1)
                return NOT_HERE;                        // not 32 bits, or not in the memory
        draw_logo();
        print("logo at      "); hex(now()); line();

        u64 ticks = now(), no = 1;
        PART(boot, 248, stall *)(50000);      // wait 50 ms
        ticks = now() - ticks;
        for (u32 i = 0; i < 8 && no; i++) {             // the list must be fresh, or it says no
                u64 size = sizeof list, key, each;
                u32 version;
                no = PART(boot, 56, memory_list *)(&size, list, &key, &each, &version);
                if (!no)
                        no = PART(boot, 232, leave *)(me, key);
        }
        if (no) {
                print("THE FIRMWARE STAYS "); hex(no); line();
                restart();                              // half of it may be gone already
        }
        asm volatile("cli");
        tables_on();                                    // from here on a fault ends in a report
        draw_map();
        time_on(ticks);
        go_on(stack_of_kernel + PAGE + STACK_SIZE, kernel);
}
