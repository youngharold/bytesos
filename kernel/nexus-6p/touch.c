// SPDX-License-Identifier: GPL-2.0-only
// Fingers. The touch chip (Synaptics, RMI4) describes itself: a table says which functions
// it has and where, so only the way of reading the table is fixed here.
#include "kernel.h"

#define CHIP     0x70
#define PIN(n)   (0xfd511000 + 0x10 * (n))
#define POWER    38                             // switches its 1.8 V on
#define HOLD     96                             // low: it starts anew
#define CALL     77                             // low: it has something to say
#define PINS     240                            // the interrupt of all pins

static u32 data, control, news;                 // addresses in the chip
static u16 wide, high;

static int get(u32 address, u8 *to, u32 n) { u8 a = address; return exchange(CHIP, &a, 1, to, n); }

static void nap(u64 ticks) { for (u64 end = now() + ticks; now() < end;) rest(end); }

static u32 before(const u8 *map, u32 n)         // how many registers exist before register n
{
        u32 c = 0;
        for (u32 i = 0; i < n; i++)
                c += map[i / 8] >> i % 8 & 1;
        return c;
}

static int registers(u32 at, u32 n, u32 *where) // where is register n of this kind?
{
        u8 size, map[36];
        if (get(at, &size, 1) || size < 3 || size > 35 || get(at + 1, map, size))
                return -1;
        const u8 *m = map[0] ? map + 1 : map + 3;
        if (m + n / 8 >= map + size || !(m[n / 8] >> n % 8 & 1))
                return -1;
        *where += before(m, n);
        return 0;
}

int touch_on(void)
{
        u8 row[6];
        u32 query = 0, about = 0;
        char name[11] = { 0 };
        register_of(PIN(POWER) + 4) = 2; register_of(PIN(POWER)) = 1 << 9;
        register_of(PIN(HOLD) + 4) = 0; register_of(PIN(HOLD)) = 1 << 9;
        register_of(PIN(CALL)) = 3;                             // pulled up
        nap(TICKS / 5);
        register_of(PIN(HOLD) + 4) = 2;
        nap(TICKS / 5);
        u8 select[2] = { 0xff, 0 };             // the first page
        if (exchange(CHIP, select, 2, 0, 0))
                return -1;
        for (u32 at = 0xe9; at > 0x80; at -= 6) {               // the table, from its end
                if (get(at, row, 6))
                        return -1;
                if (!row[5])
                        break;
                print("touch chip: function "); hex(row[5]); print(" data at "); hex(row[3]); line();
                if (row[5] == 0x01) { news = row[3] + 1; about = row[0]; }
                if (row[5] == 0x12) { query = row[0]; control = row[2]; data = row[3]; }
        }
        if (!about || get(about + 11, (u8 *)name, 10))
                return -1;
        print("its name     "); print(name); line();
        for (u32 i = 0; i < 5; i++)
                if (name[i] != "S3718"[i])
                        return -1;                      // not the chip of this phone
        u8 size[4];
        if (!query || !news || registers(query + 7, 1, &data) || registers(query + 4, 8, &control) || get(control, size, 4))
                return -1;
        wide = size[0] | size[1] << 8;
        high = size[2] | size[3] << 8;
        print("touch field  "); decimal(wide); print(" x "); decimal(high); line();
        return wide && high ? 0 : -1;
}

void touch_listen(void)
{
        register_of(PIN(CALL) + 12) = 0;
        register_of(PIN(CALL) + 8) = 4 << 5 | 1 << 4 | 1;       // for us, as long as it is low
        listen(PINS);
}

int finger(int *x, int *y)                      // 1: there is one. On the screen as it is looked at
{
        u8 f[8], why;
        if (register_of(PIN(CALL) + 4) & 1)
                return -1;                      // nothing new
        if (get(data, f, 8) || get(news, &why, 1))              // this ends the call
                return -1;
        *x = LINES - 1 - (f[3] | f[4] << 8) * LINES / high;
        *y = (f[1] | f[2] << 8) * (LINE / 3) / wide;
        return f[0] == 1 || f[0] == 2;          // a finger or a pen
}
