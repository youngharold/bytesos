#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-only
"""efi.py OUT.efi PART.o ...   put compiled parts together into one program (x86-64) that
starts from UEFI, and also the old way: a loader that knows the documented start of a Linux
kernel ("boot protocol", 32 bits) can start it from an old BIOS, see old-start.S.

The parts are ordinary ELF object files, from GCC or Clang, compiled with -fpie. What is
code, what is constant and what can be written go to separate pages, so that the firmware
and later the kernel can protect each of them. A linker could do it as well, but for our
few cases this page is easier to have than a linker for another processor."""
import struct, sys

PAGE = 4096
up = lambda n, a: (n + a - 1) // a * a

class Part:
    def __init__(self, name):
        b = self.b = open(name, "rb").read(); self.name = name
        assert b[:6] == b"\x7fELF\x02\x01" and struct.unpack_from("<HH", b, 16) == (1, 62), f"{name} is no x86-64 object file"
        at, = struct.unpack_from("<Q", b, 40); size, n, names = struct.unpack_from("<HHH", b, 58)
        f = [struct.unpack_from("<IIQQQQIIQQ", b, at + i * size) for i in range(n)]
        text = lambda table, o: b[f[table][4] + o:b.index(b"\0", f[table][4] + o)].decode()
        self.sections = [dict(name=text(names, s[0]), kind=s[1], flags=s[2], at=s[4], size=s[5], link=s[6], info=s[7], align=max(s[8], 1), place=None) for s in f]
        self.symbols = []
        for s in self.sections:
            if s["kind"] == 2:
                for o in range(s["at"], s["at"] + s["size"], 24):
                    nm, info, _, sec, value, _ = struct.unpack_from("<IBBHQQ", b, o)
                    self.symbols.append((text(s["link"], nm), info >> 4, sec, value))

def link(names):
    parts = [Part(n) for n in names]; image = bytearray(PAGE); places = {}; fixes = []; sections = []
    def group(name, flags, want):
        start = filled = len(image)
        for p, s in sorted(((p, s) for p in parts for s in p.sections), key=lambda x: (x[1]["kind"] == 8, x[1]["name"] != ".text.first")):      # zeros last
                if s["flags"] & 2 and s["size"] and want(s):
                    assert s["align"] <= PAGE
                    image.extend(bytes(up(len(image), s["align"]) - len(image))); s["place"] = len(image)
                    image.extend(p.b[s["at"]:s["at"] + s["size"]] if s["kind"] != 8 else bytes(s["size"]))
                    if s["kind"] != 8: filled = len(image)
        end = len(image); image.extend(bytes(up(end, PAGE) - end))
        if len(image) == start: image.extend(bytes(PAGE))
        sections.append((name, start, len(image) - start, flags)); places["zero_begin"] = up(filled, PAGE); return start, len(image)
    places["text_begin"], places["text_end"] = group(b".text", 0x60000020, lambda s: s["flags"] & 4)
    places["const_begin"], places["const_end"] = group(b".rdata", 0x40000040, lambda s: not s["flags"] & 5)
    many = sum(struct.unpack_from("<Q", p.b, o + 8)[0] & 0xffffffff == 1 for p in parts for s in p.sections if s["kind"] == 4 for o in range(s["at"], s["at"] + s["size"], 24))
    r = places["fixes"] = len(image); image.extend(bytes(up(12 * many + 16, PAGE)))      # a list of zeros at its end
    sections.append((b".reloc", r, len(image) - r, 0x42000040))
    places["data_begin"], places["data_end"] = group(b".data", 0xC0000040, lambda s: s["flags"] & 1 and s["name"] != ".bss.map")
    zero = places["zero_begin"]
    places["map_begin"], places["map_end"] = group(b".map", 0xC0000040, lambda s: s["flags"] & 1 and s["name"] == ".bss.map")
    places["zero_begin"], places["zero_end"] = zero, len(image)      # what is not in the file
    for p in parts:
        for n, bind, sec, value in p.symbols:
            if bind and 0 < sec < 0xff00:
                assert n not in places, f"{n} is there twice"
                places[n] = p.sections[sec]["place"] + value
    for p in parts:
        for s in p.sections:
            if s["kind"] != 4 or p.sections[s["info"]]["place"] is None: continue
            for o in range(s["at"], s["at"] + s["size"], 24):
                off, info, add = struct.unpack_from("<QQq", p.b, o); kind = info & 0xffffffff
                n, bind, sec, value = p.symbols[info >> 32]
                if sec == 0 and n not in places: sys.exit(f"{p.name} needs {n}, nobody has it")
                to = (p.sections[sec]["place"] + value if sec and sec < 0xff00 else value if sec == 0xfff1 else places[n]) + add
                at = p.sections[s["info"]]["place"] + off
                if kind == 1: struct.pack_into("<Q", image, at, to); fixes.append(at)       # an address: the firmware corrects it
                elif kind in (2, 4): struct.pack_into("<i", image, at, to - at)             # a distance
                else: sys.exit(f"{p.name}: relocation {kind} for {n}, was it compiled with -fpie?")
    table = b""
    for page in sorted({f // PAGE for f in fixes}) or [1]:
        e = [f % PAGE | 0xA000 for f in sorted(fixes) if f // PAGE == page]; e += [0] * (len(e) % 2 or 2 * (not e))
        table += struct.pack("<II", page * PAGE, 8 + 2 * len(e)) + struct.pack(f"<{len(e)}H", *e)
    assert len(table) + 8 <= places["data_begin"] - r; image[r:r + len(table)] = table
    out = bytearray(PAGE); heads = b""
    for name, start, size, flags in sections:
        have = 0 if name == b".map" else zero - start if name == b".data" else size       # what comes after it is zero
        assert not have or len(out) == start    # the old way takes the file as it is
        heads += struct.pack("<8sIIIIIIHHI", name, size, start, have, len(out) if have else 0, 0, 0, 0, 0, flags)
        out += image[start:start + have]
    code = sections[0]
    out[:0x40] = b"MZ".ljust(0x3c, b"\0") + struct.pack("<I", 0x400)
    pe = b"PE\0\0" + struct.pack("<HHIIIHH", 0x8664, len(sections), 0, 0, 0, 240, 0x22)
    pe += struct.pack("<HBBIIIII", 0x20b, 1, 0, code[2], 0, 0, places["efi_main"], code[1])
    pe += struct.pack("<QIIHHHHHHIIIIHH", 0, PAGE, PAGE, 0, 0, 0, 0, 0, 0, 0, len(image), PAGE, 0, 10, 0x160)
    pe += struct.pack("<QQQQII", 0, 0, 0, 0, 0, 16) + bytes(40) + struct.pack("<II", r, len(table)) + bytes(80) + heads
    out[0x400:0x400 + len(pe)] = pe
    # The head for the old way. The loader puts everything from 0x1000 on somewhere below 4 GB
    # and jumps to its first byte
    for at, kind, value in ((0x1f1, "B", 7), (0x1f4, "I", (len(out) - PAGE) // 16), (0x1fe, "H", 0xaa55), (0x200, "H", 0x66eb), (0x202, "4s", b"HdrS"),
                            (0x206, "H", 0x20c), (0x211, "B", 1), (0x214, "I", 0x100000), (0x22c, "I", 0x7fffffff), (0x230, "I", PAGE),
                            (0x234, "B", 1), (0x235, "B", 12), (0x238, "I", 255), (0x258, "Q", 0x1000000), (0x260, "I", len(image) - PAGE)):
        struct.pack_into("<" + kind, out, at, value)
    return out, places

if __name__ == "__main__":
    out, places = link(sys.argv[2:]); open(sys.argv[1], "wb").write(out)
    open(sys.argv[1] + ".map", "w").write("".join(f"{v:08x} {k}\n" for k, v in sorted(places.items(), key=lambda x: x[1])))
    print(f"{sys.argv[1]}: {len(out)} bytes")
