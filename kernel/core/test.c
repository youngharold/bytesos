// SPDX-License-Identifier: GPL-2.0-only
// test: does the machine code do what the steps say? Random programs run twice, step by
// step in C and translated, and must end the same: registers, memory, and the way of
// ending. Runs as an ordinary program on Linux (ARM) or on a Mac (x86).
#define _GNU_SOURCE
#define _XOPEN_SOURCE 700
#define _DARWIN_C_SOURCE
#define u64 linux_u64
#include <setjmp.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <time.h>
#include <ucontext.h>
#include <unistd.h>
#undef u64
#include "program.h"

#define ROOM 0x40000UL
#define NOTHING 0x200000000UL
static u8 *memory, *code, *stack;
static u8 mirror[ROOM];
static u32 at[MOST_STEPS + 1];
static u64 result[REGISTERS];
static volatile int ending;             // 1 END, 2 memory that is not there, 3 too long, 4 anything else
static ucontext_t home;
static volatile int running;
static volatile u64 bad_address;

static u64 answer(u64 r0, u64 r1, u32 slot, u32 q) { return r0 * 31 + r1 + slot * 7 + q; }

#ifdef __aarch64__
#define R(u, n) (u)->uc_mcontext.regs[n]
#define PC(u) (u)->uc_mcontext.pc
#define STEP_ASK 0xd4200000
static void prepare(u32 bytes)          // questions become traps that this test can catch
{
        u32 *w = (u32 *)code;
        for (u32 i = 0; i < bytes / 4; i++)
                if (w[i] == 0xd4000001 || w[i] == 0xd4000021)
                        w[i] = 0xd4200000 | (w[i] & 0x20);
        __builtin___clear_cache((char *)code, (char *)code + bytes);
}
static void enter(ucontext_t *u)
{
        for (int i = 0; i < REGISTERS; i++) R(u, i) = 0;
        R(u, 17) = (u64)memory; R(u, 30) = (u64)code; u->uc_mcontext.sp = (u64)stack + 0x10000;
        PC(u) = (u64)code + 4;
}
static int trapped(ucontext_t *u)       // 1 = END
{
        u32 w = *(u32 *)PC(u);
        if (w & 0x20) return 1;
        R(u, 0) = answer(R(u, 0), R(u, 1), R(u, 16) & 0xff, R(u, 16) >> 8 & 0xff);
        PC(u) += 4;
        return 0;
}
#else
#define S(u) (u)->uc_mcontext->__ss
static u64 *reg_of(ucontext_t *u, int n)
{
        u64 *r[] = { (u64 *)&S(u).__rdi, (u64 *)&S(u).__rsi, (u64 *)&S(u).__rdx, (u64 *)&S(u).__rbx, (u64 *)&S(u).__rbp, (u64 *)&S(u).__r8,
                     (u64 *)&S(u).__r9, (u64 *)&S(u).__r10, (u64 *)&S(u).__r11, (u64 *)&S(u).__r12, (u64 *)&S(u).__r13, (u64 *)&S(u).__r14 };
        return r[n];
}
#define R(u, n) *reg_of(u, n)
#define PC(u) S(u).__rip
static u32 marks[MOST_STEPS * 2], n_marks;
static const struct head *now_testing;
static void prepare(u32 bytes)
{
        code[0] = 0xcc;
        const struct step *s = steps_of(now_testing);
        (void)bytes; (void)marks; (void)n_marks;
        for (u32 i = 0; i < now_testing->steps; i++)
                if (s[i].what == END) code[at[i]] = 0xcc;
                else if (s[i].what == ASK) code[at[i] + 5] = 0xcc;
}
static void enter(ucontext_t *u)
{
        for (int i = 0; i < REGISTERS; i++) R(u, i) = 0;
        S(u).__r15 = (u64)memory; S(u).__rsp = (u64)stack + 0x10000 - 8; *(u64 *)(stack + 0x10000 - 8) = (u64)code;
        PC(u) = (u64)code + 2;
}
static int trapped(ucontext_t *u)
{
        u8 *w = (u8 *)PC(u) - 1;        // the trap leaves us behind itself
        if (w[1] == 0x41) return 1;
        R(u, 0) = answer(R(u, 0), R(u, 1), S(u).__rax & 0xff, S(u).__rax >> 8 & 0xff);
        PC(u) += 1;
        return 0;
}
#endif

// On ARM an alarm ends what runs without end. On x86 none is needed, because the slow version has
// told before that the program ends, and none is wanted: when an alarm comes while the Mac's
// translator hands over another signal, it jumps to a wrong place of its own, the more often the
// busier the Mac is, and that looks like a program that got out. There 20 seconds mean a mistake
#ifdef __aarch64__
#define ENDS_AFTER(us) ualarm(us, us)
#else
#define ENDS_AFTER(us) alarm((us) ? 20 : 0)
#endif

static void leave(ucontext_t *u, int how)
{
        for (int i = 0; i < REGISTERS; i++) result[i] = R(u, i);
        ending = how; running = 0;
#ifdef __aarch64__
        u->uc_mcontext = home.uc_mcontext;
#else
        *u->uc_mcontext = *home.uc_mcontext;
#endif
}
static void on(int sig, siginfo_t *info, void *context)
{
        ucontext_t *u = context;
        if (sig == SIGUSR1) {
                home = *u;
#ifndef __aarch64__
                static __typeof__(*u->uc_mcontext) copy; copy = *u->uc_mcontext; home.uc_mcontext = &copy;
#endif
                running = 1; ending = 0;
                sigemptyset(&u->uc_sigmask);            // raise() had closed all doors
                enter(u);
        } else if (!running) {
                if (sig != SIGALRM) signal(sig, SIG_DFL);
        } else if (sig == SIGTRAP) {
                if (trapped(u)) leave(u, 1);
        } else if (sig == SIGALRM) {
                leave(u, 3);
        } else {
                u64 a = (u64)info->si_addr;
                bad_address = a;
                leave(u, a >= (u64)memory + ROOM && a < (u64)memory + NOTHING ? 2 : a < (u64)stack && a >= (u64)stack - 0x10000 ? 5 : 4);
        }
}

// the same step by step
static int slowly(const struct head *h, u64 *r, u64 *fuel)
{
        const struct step *s = steps_of(h);
        u32 way[5000], depth = 0;
        for (u32 pc = 0;; pc++) {
                const struct step *p = s + pc;
                u64 b = r[p->b], c = r[p->c], *a = &r[p->a], k = (u64)(long)p->k;
                if (!(*fuel)--) return 3;
                switch (p->what) {
                case END: return 1;
                case SET: *a = k; break;
                case HIGH: *a = (u32)*a | k << 32; break;
                case COPY: *a = b; break;
                case ADD: *a = b + c; break;
                case SUB: *a = b - c; break;
                case MUL: *a = b * c; break;
                case DIV: *a = c ? b / c : 0; break;
                case REST: *a = c ? b % c : b; break;
                case AND: *a = b & c; break;
                case OR: *a = b | c; break;
                case XOR: *a = b ^ c; break;
                case SHL: *a = b << (c & 63); break;
                case SHR: *a = b >> (c & 63); break;
                case SAR: *a = (long)b >> (c & 63); break;
                case ADDK: *a = b + k; break;
                case MULK: *a = b * k; break;
                case ANDK: *a = b & k; break;
                case ORK: *a = b | k; break;
                case XORK: *a = b ^ k; break;
                case SHLK: *a = b << k; break;
                case SHRK: *a = b >> k; break;
                case SARK: *a = (long)b >> k; break;
                case LOAD1 ... STORE8: {
                        u64 where = (u32)b + k; u32 size = 1 << (p->what - (p->what < STORE1 ? LOAD1 : STORE1));
                        if (where + size > ROOM) return 2;
                        if (p->what < STORE1) { *a = 0; memcpy(a, mirror + where, size); } else memcpy(mirror + where, a, size);
                        break;
                }
                case GO: pc = k - 1; break;
                case IF_EQ: if (*a == b) pc = k - 1; break;
                case IF_NE: if (*a != b) pc = k - 1; break;
                case IF_LO: if (*a < b) pc = k - 1; break;
                case IF_LS: if (*a <= b) pc = k - 1; break;
                case IF_LT: if ((long)*a < (long)b) pc = k - 1; break;
                case IF_LE: if ((long)*a <= (long)b) pc = k - 1; break;
                case CALL: if (depth == 4000) return 5; way[depth++] = pc; pc = k - 1; break;
                case BACK: if (!depth) return 1; pc = way[--depth]; break;
                case ASK: r[0] = answer(r[0], r[1], p->b, p->c); break;
                }
        }
}

static u64 seed = 1;
static u32 any(u32 n) { seed ^= seed << 13; seed ^= seed >> 7; seed ^= seed << 17; return (seed >> 11) % n; }
static s32 some(void)
{
        static const s32 odd[] = { 0, 1, -1, 2, 7, 8, 255, 256, 4095, 4096, -4095, -4096, 65535, 65536, -65536, 0x7fffffff, -0x7fffffff - 1, 0x3fff8, 0x3ffff, 0x40000 };
        return any(3) ? (s32)any(64) : any(2) ? odd[any(sizeof odd / sizeof *odd)] : (s32)seed;
}

static u32 invent(u8 *to)               // a program that passes the check
{
        struct head *h = (struct head *)to;
        u32 n = 4 + any(60);
        *h = (struct head){ SIGN, 2, 16, n, ROOM, 0 };
        struct right *r = (struct right *)(h + 1);
        r[0] = (struct right){ WORDS, 5, 0, 0 }; r[1] = (struct right){ TIME, 0, 0, 0 };
        for (int i = 0; i < 16; i++) ((u8 *)(r + 2))[i] = any(256);
        struct step *s = (struct step *)((u8 *)(r + 2) + 16);
        for (u32 i = 0; i < n; i++, s++) {
                *s = (struct step){ any(WHATS), any(12), any(12), any(12), some() };
                if (i == n - 1) { *s = (struct step){ END, 0, 0, 0, 0 }; break; }
                if (s->what == END && any(4)) s->what = SET;
                if (i < 12) *s = (struct step){ SET, i, 0, 0, some() };         // something to work with
                switch (s->what) {
                case END: case BACK: *s = (struct step){ s->what, 0, 0, 0, 0 }; break;
                case SET: case HIGH: s->b = s->c = 0; break;
                case COPY: s->c = 0; s->k = 0; break;
                case ADD ... SAR: s->k = 0; break;
                case SHLK ... SARK: s->k &= 63; s->c = 0; break;
                case ADDK ... XORK: s->c = 0; break;
                case LOAD1 ... STORE8: s->c = 0; s->k &= any(8) ? 0xffff : 0x7fffffff; break;
                case GO: case CALL: s->a = s->b = 0; /* fall through */
                case IF_EQ ... IF_LE: s->c = 0; s->k = any(5) ? i + any(n - i) : any(n); break;
                case ASK: s->a = 0; s->b = any(2); s->c = s->b ? any(2) : 0; s->k = 0; break;
                }
        }
        return (u8 *)s + 8 - to;
}

int main(int argc, char **argv)
{
        u32 rounds = argc > 1 ? atoi(argv[1]) : 100000, how[6] = { 0 }, refused = 0, passed = 0, left_out = 0, w;
        if (argc > 2) seed = atoi(argv[2]);
        int anon = MAP_PRIVATE | MAP_ANON | MAP_NORESERVE;
        memory = mmap(0, NOTHING, PROT_NONE, anon, -1, 0); mprotect(memory, ROOM, PROT_READ | PROT_WRITE);
        code = mmap(0, 0x40000, PROT_READ | PROT_WRITE | PROT_EXEC, anon, -1, 0);
        stack = (u8 *)mmap(0, 0x20000, PROT_READ | PROT_WRITE, anon, -1, 0) + 0x10000; mprotect(stack - 0x10000, 0x10000, PROT_NONE);
        if (memory == MAP_FAILED || code == MAP_FAILED) return puts("no memory"), 1;
        stack_t other = { .ss_sp = malloc(1 << 16), .ss_size = 1 << 16 }; sigaltstack(&other, 0);
        struct sigaction act = { .sa_sigaction = on, .sa_flags = SA_SIGINFO | SA_ONSTACK };
        int sigs[] = { SIGUSR1, SIGTRAP, SIGSEGV, SIGBUS, SIGILL, SIGALRM, SIGFPE };
        for (int i = 0; i < 7; i++) sigaction(sigs[i], &act, 0);
        static u8 program[4096];
        time_t end = time(0) + 25;
        for (u32 i = 0; i < rounds; i++) {
                if (time(0) > end) rounds = i + 1;      // a slow computer tests fewer
                u32 bytes = invent(program);
                const struct head *h = (void *)program;
                const char *no = check(program, bytes, &w);
                if (no) return printf("round %u: refused at step %u: %s\n", i, w, no), 1;
                u64 r[REGISTERS] = { 0 }, fuel = 20000;
                memset(mirror, 0, 0x4000); memcpy(mirror, constants_of(h), h->constants);
                int a = slowly(h, r, &fuel);
                if (a == 3 || a == 5) { how[a]++; memset(mirror, 0, ROOM); continue; }  // it does not end, or goes too deep
                memcpy(memory, constants_of(h), h->constants);
#ifndef __aarch64__
                now_testing = h;
#endif
                u32 size = translate(h, code, 0x40000, at);
                if (!size) return puts("no room"), 1;
                prepare(size);
                ENDS_AFTER(200000);                     // again and again: one may come too early
                raise(SIGUSR1);
                ENDS_AFTER(0);
                how[a]++;
                if (ending != a || memcmp(result, r, sizeof r) || memcmp(memory, mirror, ROOM)) {
                        printf("round %u: ends %d instead of %d (address %lx)\n", i, ending, a, bad_address - (u64)memory);
                        for (int k = 0; k < REGISTERS; k++) if (r[k] != result[k]) printf("r%d %lx instead of %lx\n", k, result[k], r[k]);
                        for (u32 k = 0; k < h->steps; k++) { const struct step *s = steps_of(h) + k; printf("%u: %u a%u b%u c%u %d  @%x\n", k, s->what, s->a, s->b, s->c, s->k, at[k]); }
                        return 1;
                }
                memset(memory, 0, ROOM); memset(mirror, 0, ROOM);
        }
        printf("%u programs, all the same both ways: %u ended, %u reached for memory they do not have, %u ran too long, %u went too deep\n", rounds, how[1], how[2], how[3], how[5]);

        // harmful ones: change single bits of good programs. Whatever still passes must stay inside
        end = time(0) + 25;
        for (u32 i = 0; i < rounds; i++) {
                if (time(0) > end) rounds = i + 1;
                u32 bytes = invent(program);
                for (u32 k = 0, n = 1 + any(4); k < n; k++) program[any(bytes)] ^= 1 << any(8);
                const struct head *h = (void *)program;
                if (check(program, any(20) ? bytes : any(bytes), &w)) { refused++; continue; }
#ifndef __aarch64__
                // the Mac's translator for x86 programs never comes back from a program that calls
                // itself without end, no signal reaches it. Those are left to the test in QEMU
                u64 r[REGISTERS] = { 0 }, fuel = 20000;
                memcpy(mirror, constants_of(h), h->constants);
                int a = slowly(h, r, &fuel);
                memset(mirror, 0, ROOM);
                if (a == 3 || a == 5) { left_out++; continue; }
#endif
                passed++;
                u32 size = translate(h, code, 0x40000, at);
                memcpy(memory, constants_of(h), h->constants);
#ifndef __aarch64__
                now_testing = h;
#endif
                prepare(size);
                ENDS_AFTER(20000);
                raise(SIGUSR1);
                ENDS_AFTER(0);
                if (ending == 4 || !ending) return printf("round %u: it got OUT, address %lx\n", i, bad_address), 1;
#ifndef __aarch64__
                if (ending != a) return printf("round %u: a damaged one ends %d instead of %d\n", i, ending, a), 1;
#endif
                memset(memory, 0, ROOM);
        }
        printf("%u damaged programs: %u refused, %u still made sense and stayed inside, %u without end were left out\n", rounds, refused, passed, left_out);
        return 0;
}
