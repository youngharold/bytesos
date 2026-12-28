# SPDX-License-Identifier: GPL-2.0-only
# letters.py letters.png letters.json OUT   small letters for the log, 95 of them, 8 x 16 dots, a
# byte for each: how bright. Made from the letters of the start screen (Inter, SIL Open Font
# License, see start/OFL-Inter.txt). All get the same width, so that columns stay columns.
import json, struct, sys, zlib
b = open(sys.argv[1], "rb").read(); at, data = 8, b""
while at < len(b):
    n, kind = struct.unpack(">I4s", b[at:at + 8]); part = b[at + 8:at + 8 + n]; at += 12 + n
    if kind == b"IHDR": W, H, depth, color, _, _, inter = struct.unpack(">IIBBBBB", part)
    if kind == b"IDAT": data += part
assert (depth, color, inter) == (8, 0, 0), "not a simple grey PNG"
data = zlib.decompress(data); rows = [bytearray(W)]
for y in range(H):
    f = data[y * (W + 1)]; line = bytearray(data[y * (W + 1) + 1:(y + 1) * (W + 1)]); up = rows[-1]
    if f:
        for i in range(W):
            l = line[i - 1] if i else 0; u = up[i]; c = up[i - 1] if i else 0
            if f == 4: p = l + u - c; near = min((abs(p - l), 0, l), (abs(p - u), 1, u), (abs(p - c), 2, c))[2]
            line[i] = (line[i] + (0, l, u, (l + u) // 2, near if f == 4 else 0)[f]) & 255
    rows.append(line)
rows = rows[1:]; small = json.load(open(sys.argv[2]))["small"]; out = bytearray(); SIZE = 46 / 13.5
for c in map(chr, range(32, 127)):
    x, y, w, h, left, top, _ = small[c]
    wide = max(SIZE, w / 7.6); from_x = w / 2 - 4 * wide       # wide letters are pressed together
    for j in range(16):
        for i in range(8):
            x0, x1 = from_x + i * wide, from_x + (i + 1) * wide; y0, y1 = (j - 12) * SIZE + top, (j - 11) * SIZE + top; total = 0
            for v in range(max(0, int(y0)), min(h, int(y1) + 1)):
                for u in range(max(0, int(x0)), min(w, int(x1) + 1)):
                    total += rows[y + v][x + u] * max(0, min(x1, u + 1) - max(x0, u)) * max(0, min(y1, v + 1) - max(y0, v))
            out.append(min(255, int(total / (wide * SIZE) * 1.25)))
open(sys.argv[3], "wb").write(out)
