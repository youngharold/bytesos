// SPDX-License-Identifier: GPL-2.0-only
// A computer starts us as a UEFI program. We ask its firmware three things, where the
// screen is, how fast the clock runs and what is in the memory, and send it away.
// From an old BIOS we come here through old-start.S and old.c, from begin_here() on it is the same.
#include "pc.h"
#ifndef SECONDS
#define SECONDS 5                               // then the computer starts again
#endif
#define CALL __attribute__((ms_abi))
typedef CALL u64 find(void *name, void *, void **);             // functions of the firmware
typedef CALL u64 stall(u64 microseconds);
typedef CALL u64 memory_list(u64 *size, void *, u64 *key, u64 *each, u32 *version);
typedef CALL u64 leave(void *me, u64 key);
typedef CALL u64 watch(u64 seconds, u64 code, u64 size, void *);
#define NOT_HERE (1UL << 63 | 3)                 // the firmware may start something else then
#define PART(of, at, type) (*(type *)((u8 *)(of) + (at)))       // places as the UEFI specification gives them

static void kernel(void)
{
        u32 x, y, over = 0;
        map_on();
        print("on our map   "); decimal(now_us()); print(" us\n");
        keys_on();
        button_place(&x, &y);
        card_ready();
        programs_start(x, y);
        programs_net();
        programs_speed();
        programs_harm();
        programs_walls();
#ifdef TRY
        print("Space, Enter or a click presses the button. Esc ends it, or "); decimal(SECONDS); print(" seconds do\n");
#endif

        u64 from = now_us(), next = from, before = asleep;
        for (u32 second = 0; second <= SECONDS && !over;) {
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
#ifdef PRESS                                    // for tests: a finger that nobody has
                        if (second == 2) finger_at(1, x + 200, y + 80);
                        if (second == PRESS) finger_at(0, 0, 0);
#endif
                }
                over = keys_look(x + 200, y + 80);
                u64 wake = turn(), nap = now_us() + keys_nap();
                if (wake > next)
                        wake = next;
                if (wake && !over && !keys_wait())
                        rest(wake < nap ? wake : nap);
        }
        if (over)
                print("Esc\n");
        print("asleep       "); decimal((asleep - before) * 1000000 / (now_us() - from)); print(" millionths of the time\n");
        print("rests "); decimal(rests); print(", latest alarm "); decimal(latest);
        print(" us, other interrupts "); decimal(strays); line();
        programs_report();
        for (u32 n = 0; n < PROGRAMS; n++)              // a card stops before the memory gets another use
                end(n);
        well = 1;
        restart();
}

void came(const char *how)
{
        u64 t = now();
        log_on();
        print("Bytes Kernel\ncame from    "); print(how); print("\nstarted at   "); hex(t);
        print("\nprocessor    "); hex(cpuid(1).a); print(" ");
        struct cpuid c = cpuid(0);
        u32 name[4] = { c.b, c.d, c.c, 0 };
        print((char *)name); line();
}

void begin_here(u64 ticks)
{
        asm volatile("cli");
        tables_on();                                    // from here on a fault ends in a report
        draw_map();
        time_on(ticks);
        go_on(stack_of_kernel + PAGE + STACK_SIZE, kernel);
}

static const u8 *acpi(void *system)                     // the first table of the firmware, or 0
{
        static const u64 newer[2] = { 0x11d3e4f18868e871, 0x81883cc7800022bc }, older[2] = { 0x11d32d88eb9d2d30, 0x4dc13f279000169a };
        const u64 *list = PART(system, 112, const u64 *);
        const u8 *found = 0;
        for (u64 i = 0; i < PART(system, 104, u64); i++, list += 3) {
                if (list[0] == newer[0] && list[1] == newer[1])
                        return (const u8 *)list[2];
                if (list[0] == older[0] && list[1] == older[1])
                        found = (const u8 *)list[2];
        }
        return found;
}

CALL u64 efi_main(void *me, void *system);
CALL u64 efi_main(void *me, void *system)
{
        static u8 list[0x10000];
        void *boot = PART(system, 96, void *), *gop = 0;
        struct { u32 a; u16 b, c; u8 d[8]; } name = { 0x9042a9de, 0x23dc, 0x4a38, { 0x96, 0xfb, 0x7a, 0xde, 0xd0, 0x80, 0x51, 0x6a } };
        came("UEFI");
        watch *watchdog = PART(boot, 256, watch *);     // if we hang while the firmware is there, it starts again.
        watchdog(FAULT == 5 ? 5 : 60, 0x10000, 0, 0);   // It ends when we send the firmware away
        if (PART(boot, 320, find *)(&name, 0, &gop) || !gop) {
                print("NO SCREEN\n");
                watchdog(0, 0x10000, 0, 0);
                return NOT_HERE;
        }
        void *mode = PART(gop, 24, void *), *what = PART(mode, 8, void *);
        u32 kind = PART(what, 12, u32), dots = PART(what, 32, u32);
        screen = (struct screen){ .at = PART(mode, 24, u8 *), .wide = PART(what, 4, u32), .high = PART(what, 8, u32),
                .line = dots * 4, .bytes = 4, .place = { kind ? 16 : 0, 8, kind ? 0 : 16 }, .bits = { 8, 8, 8 } };
        print("kind of dots "); decimal(kind); line();
        if (kind > 1 || !screen_on()) {                 // not one of the two usual ones, or not in the memory
                watchdog(0, 0x10000, 0, 0);
                return NOT_HERE;
        }
#if FAULT == 5
        for (;;) asm volatile("pause");
#endif
        tables_read(acpi(system), ~0UL);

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
        devices_silent(0);
        begin_here(ticks);
}
