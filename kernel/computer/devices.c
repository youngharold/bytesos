// SPDX-License-Identifier: GPL-2.0-only
// Devices that the loader or the firmware left running may still write into the memory, a
// network card for example when a packet comes. Nobody here speaks with them yet, so each
// loses that right (bit 2 of the command register, "bus master", PCI specification). It has
// it again after a restart. Nothing else about a device is changed. One of them may be a network
// card that we can drive: it gets the right back together with its driver, see ../core/card.c.
#include "pc.h"

static struct card card;
static u32 card_at, signal_at;                  // where it hangs on the bus, and its place for signals there
static u64 signals;                             // the table of its signals ("MSI-X")

static u32 look(u32 device, u32 at)
{
        out_long(0xcf8, 1U << 31 | device << 8 | at);
        return in_long(0xcfc);
}

static u64 room_of(u32 device, u32 i)           // where its memory number i lies. 0 = nowhere that we can use
{
        u32 low = i < 6 ? look(device, 0x10 + 4 * i) : 1;
        u64 at = low & ~15U;
        if (low & 1 || (i == 5 && low & 4))
                return 0;
        if (low & 4)
                at |= (u64)look(device, 0x14 + 4 * i) << 32;
        return at < 1UL << 46 ? at : 0;
}

// Is it a network card of a virtual computer? Then a list in its description says where its
// registers are ("Virtio Structure PCI Capabilities" in its specification)
static void look_closer(u32 device)
{
        static const u32 place[5] = { 3, 0, 2, 3, 1 };  // of the kinds 0 to 4 we need: 1 every card has, 2 calls it, 4 its own
        struct card c = { { 0 }, { 0 }, 0, 0 };
        u64 table = 0;
        u32 name = look(device, 0), at = 0;
        if (card_at || (name != 0x10001af4 && name != 0x10411af4) || !(look(device, 4) >> 20 & 1))
                return;
        for (u32 i = 0, next = look(device, 0x34) & 0xfc; next && i < 48; i++) {
                u32 first = look(device, next), kind = first >> 24 < 5 ? place[first >> 24] : 3;
                if ((first & 255) == 9 && kind < 3 && !c.part[kind]) {
                        u64 room = room_of(device, look(device, next + 4) & 255);
                        u32 from = look(device, next + 8), bytes = look(device, next + 12);
                        if (room && !(from & 3)) {
                                c.part[kind] = (volatile u8 *)(room + from);
                                c.length[kind] = bytes < 0x10000 ? bytes : 0x10000;     // we need only the beginning
                                if (kind == 2)
                                        c.step = look(device, next + 16);
                        }
                } else if ((first & 255) == 17) {
                        u32 t = look(device, next + 4);
                        u64 room = room_of(device, t & 7);
                        table = room ? room + (t & ~7U) : 0;
                        at = next;
                }
                next = first >> 8 & 0xfc;
        }
        print("network card ");
        if (!c.part[0] || c.length[0] < 56 || !c.part[1] || !c.part[2]) {
                print("of an older kind, we do not use it\n");
        } else if (!table) {
                print("without a signal of its own, we do not use it\n");
        } else {
                print("found\n");
                card = c;
                card_at = device;
                signals = table;
                signal_at = at;
        }
}

void card_map(void (*add)(const void *, const void *))
{
        for (u32 i = 0; card_at && i < 3; i++)
                add((void *)((u64)card.part[i] & ~(PAGE - 1)), (void *)(((u64)card.part[i] + card.length[i] + PAGE - 1) & ~(PAGE - 1)));
        if (card_at)
                add((void *)(signals & ~(PAGE - 1)), (void *)((signals & ~(PAGE - 1)) + PAGE));
}

static void command(u32 set, u32 clear)
{
        u16 word = (look(card_at, 4) | set) & ~clear;
        out_word(0xcfc, word);
        look(card_at, 4);                       // its answer comes after everything that it has written before
}

static void may_reach(int yes) { command(yes ? 4 : 0, yes ? 0 : 4); }

// card_ready: when the card calls, the processor gets the number CARD_CALLS. A signal of a card
// is a write to an address (Intel's manual for processors, volume 3, "Message Signalled
// Interrupts"). So the program never sees this table
void card_ready(void)
{
        if (!card_at)
                return;
        volatile u32 *t = (volatile u32 *)signals;
        command(1 << 1 | 1 << 10, 0);           // its registers can be reached, and it does not use the old line
        t[0] = 0xfee00000 | (my_number() & 255) << 12;
        t[1] = 0;
        t[2] = CARD_CALLS;
        t[3] = 0;
        u32 how = look(card_at, signal_at) >> 16;
        out_word(0xcfe, (how | 1 << 15) & ~(1 << 14));
        card.may_reach = may_reach;
        card_found(&card);
}

// devices_silent: the screen and the bridges stay as they are. With an old BIOS the USB ports do
// as well: it may use them, in memory of its own, to let a USB keyboard look like an old one
void devices_silent(int old)
{
        u32 all = 0, silent = 0, usb = 0, deaf = 0;
        for (u32 d = 0; d < 0x10000; d++) {             // 256 buses, 32 devices, 8 parts
                if (look(d, 0) == ~0U) {
                        d |= d & 7 ? 0 : 7;             // without a first part there are no others
                        continue;
                }
                all++;
                u32 kind = look(d, 8) >> 16, head = look(d, 12) >> 16 & 255;
                if (!(head & 127) && kind >> 8 != 3 && kind >> 8 != 6 && look(d, 4) & 4) {
                        if (old && kind == 0x0c03) {
                                usb++;
                        } else {
                                u16 word = look(d, 4) & ~4U;
                                out_word(0xcfc, word);  // the address is still the one of the command
                                silent++;
                                deaf += look(d, 4) >> 2 & 1;
                        }
                }
                if (!(head & 127))
                        look_closer(d);
                if (!(d & 7) && !(head & 128))
                        d |= 7;                         // it has one part only
        }
        print("devices      "); decimal(all); print(", "); decimal(silent); print(" may no longer write into the memory");
        if (usb) {
                print(", USB may, for the keyboard of the BIOS: "); decimal(usb);
        }
        if (deaf) {
                print(", DO NOT OBEY: "); decimal(deaf);
        }
        line();
}
