// SPDX-License-Identifier: GPL-2.0-only
// Devices that the loader or the firmware left running may still write into the memory, a
// network card for example when a packet comes. Nobody here speaks with them yet, so each
// loses that right (bit 2 of the command register, "bus master", PCI specification). It has
// it again after a restart. Nothing else about a device is changed.
#include "pc.h"

static u32 look(u32 device, u32 at)
{
        out_long(0xcf8, 1U << 31 | device << 8 | at);
        return in_long(0xcfc);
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
