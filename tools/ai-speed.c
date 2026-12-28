// SPDX-License-Identifier: GPL-2.0-only
// ai-speed [SECONDS] [THREADS ...]   What this processor can do for a language model:
// how fast it reads weights from memory, and how fast it multiplies 8-bit numbers.
// Needs only what every 64-bit ARM processor has (NEON).
#define _GNU_SOURCE
#include <arm_neon.h>
#include <pthread.h>
#include <sched.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>
#define MEM (192u << 20)
static unsigned char *mem;
static volatile int go, stop;
static double seconds = 3;
struct job { pthread_t t; int cpu, of, n, kind; double units; };
static double now(void) { struct timespec t; clock_gettime(CLOCK_MONOTONIC, &t); return t.tv_sec + t.tv_nsec / 1e9; }

// Read a stretch of memory, 64 bytes at a time
static uint64_t readall(const unsigned char *p, size_t n)
{
	uint64x2_t a = vdupq_n_u64(0), b = a, c = a, d = a;
	for (const unsigned char *e = p + n; p < e; p += 64) {
		a = veorq_u64(a, vld1q_u64((const uint64_t *)p)); b = veorq_u64(b, vld1q_u64((const uint64_t *)(p + 16)));
		c = veorq_u64(c, vld1q_u64((const uint64_t *)(p + 32))); d = veorq_u64(d, vld1q_u64((const uint64_t *)(p + 48)));
	}
	a = veorq_u64(veorq_u64(a, b), veorq_u64(c, d));
	return vgetq_lane_u64(a, 0) ^ vgetq_lane_u64(a, 1);
}
// 4-bit weights times 8-bit values, the inner loop of a language model: two rows of
// 32 weights in 16 bytes each. Returns something so that nothing is left out.
static int32_t nibbles(const uint8_t *w, const int8_t *x, size_t blocks)
{
	const uint8x16_t low = vdupq_n_u8(15); const int8x16_t mid = vdupq_n_s8(8);
	int32x4_t sum = vdupq_n_s32(0);
	for (size_t i = 0; i < blocks; i++) {
		uint8x16_t v = vld1q_u8(w + 16 * i);
		int8x16_t a = vsubq_s8(vreinterpretq_s8_u8(vandq_u8(v, low)), mid), b = vsubq_s8(vreinterpretq_s8_u8(vshrq_n_u8(v, 4)), mid);
		int8x16_t p = vld1q_s8(x + 32 * (i & 31)), q = vld1q_s8(x + 32 * (i & 31) + 16);
		int16x8_t m = vmull_s8(vget_low_s8(a), vget_low_s8(p)), n = vmull_high_s8(a, p);
		m = vmlal_s8(m, vget_low_s8(b), vget_low_s8(q)); n = vmlal_high_s8(n, b, q);
		sum = vpadalq_s16(vpadalq_s16(sum, m), n);
	}
	return vaddvq_s32(sum);
}
static volatile uint64_t sink;
static void *work(void *arg)
{
	struct job *j = arg; cpu_set_t s; CPU_ZERO(&s); CPU_SET(j->cpu, &s); sched_setaffinity(0, sizeof s, &s);
	size_t part = MEM / j->of & ~(size_t)4095; unsigned char *p = mem + part * j->n;
	int8_t x[1024]; for (int i = 0; i < 1024; i++) x[i] = i * 7;
	while (!go) usleep(500);
	double u = 0; uint64_t k = 0;
	while (!stop) {
		if (j->kind == 0) for (size_t o = 0; o < part && !stop; o += 1 << 20) { k ^= readall(p + o, 1 << 20); u += 1 << 20; }
		else if (j->kind == 1) { for (int r = 0; r < 64; r++) k += nibbles(p, x, 512); u += 64.0 * 512 * 32; } // stays in the first cache
		else for (size_t o = 0; o < part && !stop; o += 1 << 18) { k += nibbles(p + o, x, 1 << 14); u += 1 << 18; } // from memory, as a model does
	}
	sink ^= k; j->units = u; return 0;
}
int main(int c, char **v)
{
	if (c > 1) seconds = atof(v[1]);
	if (posix_memalign((void **)&mem, 4096, MEM)) return 1;
	for (size_t i = 0; i < MEM; i += 8) *(uint64_t *)(mem + i) = i * 0x9E3779B97F4A7C15ull;
	const char *name[] = { "read memory", "multiply, in cache", "4-bit weights from memory" };
	for (int a = 2; a < (c > 2 ? c : 3); a++) for (int kind = 0; kind < 3; kind++) {
		if (getenv("ONLY") && atoi(getenv("ONLY")) != kind) continue;
		int n = c > 2 ? atoi(v[a]) : 1; struct job j[8]; go = stop = 0;
		for (int i = 0; i < n; i++) { j[i] = (struct job){ .cpu = i, .of = n, .n = i, .kind = kind }; pthread_create(&j[i].t, 0, work, &j[i]); }
		usleep(20000); double t = now(); go = 1; usleep(seconds * 1e6); stop = 1;
		double u = 0; for (int i = 0; i < n; i++) { pthread_join(j[i].t, 0); u += j[i].units; }
		t = now() - t; printf("%d core%s  %-27s %6.2f %s\n", n, n > 1 ? "s" : " ", name[kind], u / t / 1e9, kind == 1 ? "billion multiply-adds/s" : "GB/s"); fflush(stdout);
	}
	return 0;
}
