// SPDX-License-Identifier: GPL-2.0-only
// virtual: starts ../out/kernel.bin on a Mac with an Apple processor, without a phone. The
// code runs on the real processor, as fast as it is. Only the chips around it are played
// here, as far as the kernel talks to them: interrupts, alarms, the switches of the cores,
// the screen, a finger. It finds mistakes in the kernel's logic. What the real chips do is
// known only when the phone has done it.
//
//   virtual KERNEL.bin SECONDS LOG SCREEN.ppm [X Y]     a finger at X Y after half of the time,
//                                                     LIFT=1: later it goes again
// DEAF=1: the processor of the supplies says yes and does nothing. MUTE=1: no touch chip
#include <Hypervisor/Hypervisor.h>
#include <mach/mach_time.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <unistd.h>

#define MEMORY 0x20000000UL
#define LOG    0x1fe70000UL
#define SCREEN 0x03400000UL
#define CORES  4
typedef uint32_t u32; typedef uint64_t u64;

static char *memory;
static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t news = PTHREAD_COND_INITIALIZER;
static hv_vcpu_t cpu[CORES];
static int there[CORES], calls[CORES], shut[CORES], over;        // shut: no interrupt reaches this core
static u32 enabled[32], pin_status, pin_ctl;
static struct { u64 at; u32 on; } alarms[CORES];
static u64 cold, warm, off_count, too_late, shown, strange;
static int finger;
static int fx, fy;

static u64 now(void) { return mach_absolute_time(); }
static int on(u32 id) { return enabled[id / 32] >> id % 32 & 1; }

static u32 waiting(int n)                       // the interrupt for core n, 1023 = none. Under the lock
{
        if (calls[n]) return 0;
        if (alarms[n].on && now() >= alarms[n].at && on(41 + n)) return 41 + n;
        if (n == 0 && (finger & 4) && (pin_ctl & 1) && on(240)) return 240;
        return 1023;
}

static void wake(int n) { if (there[n]) hv_vcpus_exit(&cpu[n], 1); pthread_cond_broadcast(&news); }

static void *clock_thread(void *x)              // looks at the alarms, 5000 times a second
{
        while (!over) {
                usleep(200);
                pthread_mutex_lock(&lock);
                for (int n = 0; n < CORES; n++) if (waiting(n) != 1023) wake(n);
                pthread_mutex_unlock(&lock);
        }
        return x;
}

// The touch chip on its bus. It describes itself as the RMI4 rules say, with made-up places
static unsigned char list[256], reply[80], pointer;
static u32 in_list, in_reply, taken, bus_state;

static void chip_says(unsigned char at, unsigned char *to, u32 n)
{
        static const unsigned char table[][6] = { { 0x40, 0x30, 0x20, 0x05, 1, 0x01 }, { 0x50, 0, 0x28, 0x08, 1, 0x12 } };
        int px = fy, py = 2559 - fx;                    // it lies on its side
        unsigned char f[8] = { (finger & 3) == 1, px, px >> 8, py, py >> 8, 60, 5, 5 };
        memset(to, 0, n);
        if (at == 0xe9 || at == 0xe3) memcpy(to, table[at == 0xe3], n < 6 ? n : 6);
        if (at == 0x4b) memcpy(to, "S3718B", n < 6 ? n : 6);
        if (at == 0x54) to[0] = 3;                      // which settings there are: 0 and 8
        if (at == 0x55) memcpy(to, "\x05\x01\x01", 3);
        if (at == 0x57) to[0] = 3;                      // which data there is: 0, 1 and 15
        if (at == 0x58) memcpy(to, "\x05\x03\x80", 3);
        if (at == 0x29) memcpy(to, "\x9f\x05\xff\x09", 4);
        if (at == 0x09) memcpy(to, f, n < 8 ? n : 8);
        if (at == 0x06) finger &= 3;                    // it was heard
}

static void bus_runs(void)
{
        in_reply = taken = 0;
        for (u32 i = 0; i < in_list;) {
                if (list[i] == 0x81) { i += 2; }
                else if (list[i] == 0x82 || list[i] == 0x83) { pointer = list[i + 2]; i += 2 + list[i + 1]; }
                else if (list[i] == 0x87) {
                        reply[0] = 0x87; reply[1] = list[i + 1];
                        chip_says(pointer, reply + 2, list[i + 1]); in_reply = list[i + 1] + 2; i += 2;
                } else break;
        }
        in_list = 0;
}

// The processor of the supplies. It knows two wishes, written here a second time, so that a
// slip in the kernel is seen. Its mailbox is made as the shared memory of the phone says
static u32 ram[0x1000], asks, told, supply_22;
#define OURS (0x100 / 4)
#define ITS  (OURS + 11)
#define RING (0x400 / 4)
static void supplies_start(void)
{
        u32 *toc = (u32 *)(memory + 0x6a000d0), *t = (u32 *)(memory + 0x6a03000 + 2 * 32);
        memcpy(toc + 13 * 4, (u32[]){ 1, 0x3000, 2048, 0 }, 16);
        memcpy(toc + (14 + 5) * 4, (u32[]){ 1, 0x100, 88, 0xfc428000 }, 16);
        memcpy(toc + (338 + 5) * 4, (u32[]){ 1, 0x400, 2048, 0xfc428000 }, 16);
        memcpy(t, "rpm_requests\0\0\0\0\0\0\0", 20);
        t[5] = 5; t[6] = 15 | 1 << 9; t[7] = 1;
        ram[OURS + 9] = ram[OURS + 10] = ram[ITS + 9] = ram[ITS + 10] = 1000;           // the rings are not at their begin
}
static void supplies_run(void)
{
        static const unsigned char yes[] = "req\0\x2c\0\0\0\1\0\0\0\0\0\0\0ldoa\x16\0\0\0\x18\0\0\0swen\4\0\0\0\1\0\0\0uv\0\0\4\0\0\0\x60\x4d\x2f\0";
        static const unsigned char no[] = "req\0\x20\0\0\0\2\0\0\0\0\0\0\0ldoa\x16\0\0\0\x0c\0\0\0swen\4\0\0\0\0\0\0\0";
        u32 m[64], n, *o = ram + OURS, *i = ram + ITS;
        if (o[0] == 0) { i[0] = 0; i[9] = o[9] = 0; i[10] = 0; }
        if (o[0] == 1 && i[0] == 0) i[0] = 1;
        if (o[0] == 2) i[0] = 2;
        if (i[0] != 2 || o[10] == o[9]) return;
        n = ram[RING + o[9] / 4];
        for (u32 k = 0; k < 5 + n / 4 && k < 64; k++) { m[k] = ram[RING + o[9] / 4]; o[9] = (o[9] + 4) & 1023; }
        int wish = n == 52 && !memcmp(m + 5, yes, 52) ? 1 : n == 40 && !memcmp(m + 5, no, 40) ? 0 : -1;
        if (wish < 0) printf("A STRANGE WISH for the supplies, %u bytes\n", n);
        else { supply_22 = getenv("DEAF") ? 0 : wish; printf("supply 22: %s\n", wish ? "on" : "off"); }
        u32 back[10] = { 20, 0, 0, 0, 0, 0x00716572, 12, 0x2367736d, 4, m[7] };
        for (u32 k = 0; k < 10; k++) { ram[RING + 256 + i[10] / 4] = back[k]; i[10] = (i[10] + 4) & 1023; }
}

static void *core(void *);
static u64 begin[CORES];

// The watchdog of the chip stands still while all cores are off. So when no core has an alarm
// then, the real phone hangs until somebody holds two buttons. It happened once
static int gone_off[CORES];
static void nobody_wakes(void)
{
        for (int i = 0; i < CORES; i++)
                if ((there[i] || !i) && (!gone_off[i] || (alarms[i].on && !shut[i])))
                        return;
        printf("ALL CORES ARE OFF AND NOBODY WAKES THEM\n");
}

// The five registers of the second watchdog in the power chip, and nothing else may be written
static u32 guard[5];
static int guard_runs(void) { return guard[0] == 0x78 && !guard[1] && guard[2] == 1 && guard[3] == 0x80 && guard[4] == 1; }
static void power_chip(u32 what, u32 v)
{
        static const u32 may[] = { 0x85601, 0x85478, 0x85500, 0x85780, 0x85700, 0x85801 };
        u32 where = what >> 4 & 0xffff, chip = what >> 20 & 15, bytes = (what & 7) + 1, good = 0;
        if (what >> 27) return;                                 // it only looks
        for (int i = 0; i < 6; i++) good |= !chip && bytes == 1 && (where << 8 | v) == may[i];
        good |= chip == 2 && where >= 0x4440 && where + bytes <= 0x4444;        // the window of the gauge
        if (!good) printf("A STRANGE WRITE to the power chip, %x %x\n", what, v);
        if (good && !chip) {
                if (where != 0x858 || !guard_runs()) printf("power chip: %x %02x\n", where, v);
                if (!getenv("NOGUARD")) guard[where - 0x854] = v;
        }
}

// The registers of the bus do not answer before their clock runs, a moment after it was asked for.
// On the real phone an access before that comes back later, as an error without an address
static u64 clock_asked;
static int no_answer[CORES];
static u32 clock_runs(void) { return clock_asked && mach_absolute_time() - clock_asked > 24 * 20; }        // 20 us
static void answers(int n, u32 a, char way)
{
        static u32 seen[4096], all;
        if (a >> 12 == 0xf9924 && !clock_runs()) { printf("nobody answers at %x yet\n", a); no_answer[n] = 1; }
        if (!getenv("LIST")) return;
        a |= way == 'w';
        for (u32 i = 0; i < all; i++) if (seen[i] == a) return;
        if (all < 4096) seen[all++] = a;
        printf("first %c %08x core %d\n", way, a & ~3, n);
}

static u32 look(int n, u32 a)
{
        answers(n, a, 'r');
        if (a == 0xf901700c) return getenv("DEAD") ? 2 : (u32)(now() / 586) << 1 & 0x1fffff;      // the first watchdog counts
        if (a == 0xfc4005c4) return !clock_runs() << 31;
        if (a >= 0xfc428000 && a < 0xfc42c000) return ram[(a - 0xfc428000) / 4];
        if (a == 0xfc4cf808) { u32 w = asks >> 4 & 0xffff; return w >> 8 == 0x55 || w >> 8 == 0x5d || (w >= 0x854 && w <= 0x858); }
        if (a == 0xfc4cf818) { u32 w = asks >> 4 & 0xffff; return w == 0x854 ? guard[0] | guard[1] << 8 | guard[2] << 16 | guard[3] << 24 : w >> 8 == 0x55 ? supply_22 << 7 : 0x80; }
        if (a == 0xf900200c) { u32 id = waiting(n); if (!id) calls[n] = 0; return id; }
        if (a == 0xf900d014) return 1 << 28 | 1 << 9;
        if (a == 0xfd901014) return 0x300;
        if (a == 0xfd511000 + 77 * 16 + 4) return !(finger & 4);
        if (a == 0xfd484380) return 0x10 + n;
        if (a == 0xf9924004) return 4 | bus_state;
        if (a == 0xf9924404) return supply_22 && !getenv("MUTE") ? 0 : 8;       // without its supply the touch chip is silent
        if (a == 0xf9924018) return 0x700;
        if (a == 0xf9924218) { u32 w; memcpy(&w, reply + taken, 4); taken += 4; return w; }
        if (a >= 0xf9000100 && a < 0xf9000180) return enabled[(a - 0xf9000100) / 4];
        return 0;
}

static void change(int n, u32 a, u32 v)
{
        answers(n, a, 'w');
        if (a == 0xfc401484 && v >> 17 & 1 && !clock_asked) clock_asked = mach_absolute_time();
        if (a >= 0xf9000100 && a < 0xf9000180) enabled[(a - 0xf9000100) / 4] |= v;
        else if (a >= 0xf9000180 && a < 0xf9000200) enabled[(a - 0xf9000180) / 4] &= ~v;
        else if (a >= 0xfc428000 && a < 0xfc42c000) ram[(a - 0xfc428000) / 4] = v;
        else if (a == 0xf900d008 && v == 1) supplies_run();
        else if (a == 0xfc4cf810) told = v;
        else if (a == 0xfc4cf800) { asks = v; power_chip(v, told); }
        else if (a == 0xf9002000) shut[n] = !(v & 1);
        else if (a == 0xf9000f00) { for (int i = 0; i < CORES; i++) if (i != n) { calls[i] = 1; wake(i); } }
        else if (a == 0xf992400c) bus_state = in_list = 0;
        else if (a == 0xf9924004) { bus_state = v; if (v == 1 && in_list) bus_runs(); }
        else if (a == 0xf9924150) in_reply = 0;
        else if (a == 0xf9924110 && in_list < 250) { memcpy(list + in_list, &v, 4); in_list += 4; }
        else if (a == 0xfd90201c) shown++;
        else if (a == 0xfd511000 + 77 * 16 + 8) pin_ctl = v;
        else if (a == 0xfd511000 + 77 * 16 + 12) pin_status = v;
        for (int i = 0; i < CORES; i++) {
                u32 f = 0xf9021000 + (i ? 0x1000 + i * 0x1000 : 0);
                if (a == f + 0x20) alarms[i].at = (alarms[i].at & ~0xffffffffUL) | v;
                if (a == f + 0x24) alarms[i].at = (alarms[i].at & 0xffffffffUL) | (u64)v << 32;
                if (a == f + 0x2c) alarms[i].on = v & 1;
                if (i && a == 0xf908b004 + i * 0x10000 && v == 0x8c && !there[i]) {
                        pthread_t t;
                        begin[i] = cold;
                        pthread_create(&t, 0, core, (void *)(long)i);
                }
        }
}

static void fresh(int n, u64 pc)                // a core as the firmware hands it over
{
        shut[n] = 1;
        for (int i = 0; i < 31; i++) hv_vcpu_set_reg(cpu[n], HV_REG_X0 + i, 0xdead0000 + i);
        hv_vcpu_set_reg(cpu[n], HV_REG_PC, pc);
        hv_vcpu_set_reg(cpu[n], HV_REG_CPSR, 0x3c5);
        hv_vcpu_set_sys_reg(cpu[n], HV_SYS_REG_SCTLR_EL1, 0x30c50830);
        hv_vcpu_set_sys_reg(cpu[n], HV_SYS_REG_MPIDR_EL1, 0x80000000 | n);
        hv_vcpu_set_sys_reg(cpu[n], HV_SYS_REG_TTBR0_EL1, 0xbad000);
}

static void *core(void *x)
{
        int n = (int)(long)x;
        hv_vcpu_exit_t *e;
        hv_vcpu_create(&cpu[n], &e, 0);
        hv_vcpu_set_trap_debug_exceptions(cpu[n], false);
        fresh(n, begin[n]);
        there[n] = 1;
        while (!over) {
                pthread_mutex_lock(&lock);
                hv_vcpu_set_pending_interrupt(cpu[n], HV_INTERRUPT_TYPE_IRQ, waiting(n) != 1023 && !shut[n]);
                pthread_mutex_unlock(&lock);
                hv_vcpu_run(cpu[n]);
                if (e->reason == HV_EXIT_REASON_VTIMER_ACTIVATED) { hv_vcpu_set_vtimer_mask(cpu[n], true); continue; }
                if (e->reason != HV_EXIT_REASON_EXCEPTION) continue;
                u64 s = e->exception.syndrome, pc, v = 0;
                u32 ec = s >> 26, r = s >> 16 & 31;
                hv_vcpu_get_reg(cpu[n], HV_REG_PC, &pc);
                pthread_mutex_lock(&lock);
                u32 word = pc < MEMORY - 4 ? *(u32 *)(memory + pc) : 0;
                if (ec == 0x24 && !(s >> 24 & 1) && (word & 0xffa00400) == 0xb8000400) {
                        // the same, and the address moves on: the processor leaves that to us
                        u64 to; u32 b = word >> 5 & 31;
                        hv_vcpu_get_reg(cpu[n], HV_REG_X0 + b, &to);
                        hv_vcpu_set_reg(cpu[n], HV_REG_X0 + b, to + ((int)(word << 11) >> 23));
                        s |= 1 << 24; r = word & 31;
                }
                if (ec == 0x24 && s >> 24 & 1) {                        // a register of some chip
                        u64 a = e->exception.physical_address;
                        if (s & 64) { if (r != 31) hv_vcpu_get_reg(cpu[n], HV_REG_X0 + r, &v); change(n, a, v); }
                        else { v = look(n, a); if (r != 31) hv_vcpu_set_reg(cpu[n], HV_REG_X0 + r, v); }
                        pc += 4;
                } else if (ec == 0x17) {                                // the firmware
                        u64 f, a2; uint32_t more[3];
                        hv_vcpu_get_reg(cpu[n], HV_REG_X0, &f); hv_vcpu_get_reg(cpu[n], HV_REG_X2, &a2);
                        pc += 4; v = 0;
                        if (f == 0x02000111) {
                                u64 p; hv_vcpu_get_reg(cpu[n], HV_REG_X5, &p); memcpy(more, memory + p, 12);
                                if (more[2] == 3) cold = a2; else if (more[2] == 5) warm = a2; else v = -1;
                        } else if (f == 0x82000102) {                   // off, until there is an interrupt
                                off_count++;
                                if (!guard_runs()) printf("STRANGE: a core goes off and the second watchdog does not run\n");
                                if (waiting(n) != 1023) {               // too late: it comes back at once, and leaves a mess
                                        too_late++; shut[n] = 1;
                                        for (int i = 1; i < 19; i++) hv_vcpu_set_reg(cpu[n], HV_REG_X0 + i, 0xdead0000 + i);
                                        hv_vcpu_set_reg(cpu[n], HV_REG_X0, 1); hv_vcpu_set_reg(cpu[n], HV_REG_PC, pc);
                                        hv_vcpu_set_sys_reg(cpu[n], HV_SYS_REG_SCTLR_EL1, 0x30c50830);
                                        pthread_mutex_unlock(&lock);
                                        continue;
                                }
                                gone_off[n] = 1;
                                nobody_wakes();
                                while (!over && waiting(n) == 1023) pthread_cond_wait(&news, &lock);
                                gone_off[n] = 0;
                                fresh(n, warm);
                                pthread_mutex_unlock(&lock);
                                continue;
                        }
                        hv_vcpu_set_reg(cpu[n], HV_REG_X0, v); hv_vcpu_set_reg(cpu[n], HV_REG_X1, 0);
                } else if (ec == 1) {                                   // it waits
                        if (!(s & 1)) while (!over && (waiting(n) == 1023 || shut[n])) pthread_cond_wait(&news, &lock);
                        pc += 4;
                } else if (ec == 0x18 && (hv_vcpu_get_reg(cpu[n], HV_REG_CPSR, &v), !(v & 15))) {
                        u64 to;                                         // a program asked for it: the kernel hears of that
                        hv_vcpu_get_sys_reg(cpu[n], HV_SYS_REG_VBAR_EL1, &to);
                        hv_vcpu_set_sys_reg(cpu[n], HV_SYS_REG_ELR_EL1, pc); hv_vcpu_set_sys_reg(cpu[n], HV_SYS_REG_SPSR_EL1, v);
                        hv_vcpu_set_sys_reg(cpu[n], HV_SYS_REG_ESR_EL1, s); hv_vcpu_set_reg(cpu[n], HV_REG_CPSR, 0x3c5);
                        pc = to + 0x400;
                } else if (ec == 0x18) {                                // a register of the processor: the clock
                        if (s & 1 && (s >> 5 & 31) != 31) hv_vcpu_set_reg(cpu[n], HV_REG_X0 + (s >> 5 & 31), now());
                        pc += 4;
                } else {
                        printf("core %d: strange exit %llx at %llx, address %llx\n", n, s, pc, e->exception.physical_address);
                        if (++strange > 5) over = 1;
                        pc += 4;
                }
                hv_vcpu_get_reg(cpu[n], HV_REG_CPSR, &v);
                if (no_answer[n] && !(v & 0x100)) {                     // the error comes in as soon as the door is open
                        u64 to;
                        no_answer[n] = 0;
                        hv_vcpu_get_sys_reg(cpu[n], HV_SYS_REG_VBAR_EL1, &to);
                        hv_vcpu_set_sys_reg(cpu[n], HV_SYS_REG_ELR_EL1, pc); hv_vcpu_set_sys_reg(cpu[n], HV_SYS_REG_SPSR_EL1, v);
                        hv_vcpu_set_sys_reg(cpu[n], HV_SYS_REG_ESR_EL1, 0xbf000000); hv_vcpu_set_reg(cpu[n], HV_REG_CPSR, 0x3c5);
                        pc = to + (v & 15 ? 0x380 : 0x580);
                }
                hv_vcpu_set_reg(cpu[n], HV_REG_PC, pc);
                pthread_mutex_unlock(&lock);
        }
        return x;
}

int main(int argc, char **argv)
{
        if (argc < 5) return puts("virtual KERNEL.bin SECONDS LOG SCREEN.ppm [X Y]"), 1;
        double seconds = atof(argv[2]);
        FILE *f = fopen(argv[1], "rb");
        memory = mmap(0, MEMORY, PROT_READ | PROT_WRITE, MAP_ANON | MAP_PRIVATE, -1, 0);
        if (!f || hv_vm_create(0) || hv_vm_map(memory, 0, MEMORY, HV_MEMORY_READ | HV_MEMORY_WRITE | HV_MEMORY_EXEC))
                return puts("no virtual machine here"), 1;
        size_t size = fread(memory + 0x80000, 1, 0x1000000, f); fclose(f);
        memset(memory + 0x80000 + size, 0xa5, 0x1000000);       // old rubbish, as on a real start
        begin[0] = 0x80000;
        supplies_start();
        pthread_t a, b;
        pthread_create(&a, 0, core, 0); pthread_create(&b, 0, clock_thread, 0);
        if (argc > 6) { fx = atoi(argv[5]); fy = atoi(argv[6]); }
        for (int i = 0; i < seconds * 10 && !over; i++) {
                usleep(100000);
                if (argc > 6 && i == (int)(seconds * 5)) finger = 1 | 4;        // it comes
                if (argc > 6 && getenv("LIFT") && i == (int)(seconds * 7)) finger = 2 | 4;      // it goes
        }
        over = 1;
        usleep(20000);
        for (int n = 0; n < CORES; n++) if (there[n]) hv_vcpus_exit(&cpu[n], 1);
        u32 n = *(u32 *)(memory + LOG + 8);
        f = fopen(argv[3], "wb"); fwrite(memory + LOG + 12, 1, n < 0x100000 ? n : 0, f); fclose(f);
        f = fopen(argv[4], "wb"); fprintf(f, "P6\n640 360\n255\n");     // every fourth dot, as it is looked at
        for (int y = 0; y < 360; y++) for (int x = 0; x < 640; x++) {
                unsigned char *p = (unsigned char *)memory + SCREEN + (2559 - x * 4) * 4320L + y * 12;
                putc(p[2], f); putc(p[1], f); putc(p[0], f);
        }
        fclose(f);
        printf("%llu pictures, a core went off %llu times, %llu times too late\n", shown, off_count, too_late);
        fflush(stdout);
        _exit(0);
}
