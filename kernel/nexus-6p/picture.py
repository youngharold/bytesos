# SPDX-License-Identifier: GPL-2.0-only
# picture.py IN.png OUT   a picture for the kernel: its width and height, then the dots, blue
# green red. It lies on its side, because the screen is read from the short edge.
# Reads simple PNG files only: 8 bits, red green blue, not interlaced.
import struct, sys, zlib
b = open(sys.argv[1], "rb").read(); at, data = 8, b""
while at < len(b):
    n, kind = struct.unpack(">I4s", b[at:at + 8]); part = b[at + 8:at + 8 + n]; at += 12 + n
    if kind == b"IHDR": W, H, depth, color, _, _, inter = struct.unpack(">IIBBBBB", part)
    if kind == b"IDAT": data += part
assert (depth, color, inter) == (8, 2, 0), "not a simple PNG"
data = zlib.decompress(data); size = W * 3; rows = [bytearray(size)]
for y in range(H):
    f = data[y * (size + 1)]; line = bytearray(data[y * (size + 1) + 1:(y + 1) * (size + 1)]); up = rows[-1]
    for i in range(size):
        l = line[i - 3] if i > 2 else 0; u = up[i]; c = up[i - 3] if i > 2 else 0
        if f == 4:
            p = l + u - c; near = min((abs(p - l), 0, l), (abs(p - u), 1, u), (abs(p - c), 2, c))[2]
        line[i] = (line[i] + (0, l, u, (l + u) // 2, near if f == 4 else 0)[f]) & 255
    rows.append(line)
out = bytearray(struct.pack("<II", W, H))
for x in range(W):
    for y in range(1, H + 1):
        r, g, bl = rows[y][x * 3:x * 3 + 3]; out += bytes((bl, g, r))
open(sys.argv[2], "wb").write(out)
