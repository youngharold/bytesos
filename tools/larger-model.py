#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-only
# A larger model for tests: the layers of a small one, several times behind each other. What it
# says makes no sense, but it says the same on every computer.
#   tools/larger-model.py SMALL.gguf LARGER.gguf TIMES
import struct, sys
small, larger, times = sys.argv[1], sys.argv[2], int(sys.argv[3])
f = open(small, "rb")
get = lambda how: struct.unpack("<" + how, f.read(struct.calcsize("<" + how)))[0]
word = lambda: f.read(get("Q"))
put = lambda b: struct.pack("<Q", len(b)) + b
size = {0: 1, 1: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 7: 1, 10: 8, 11: 8, 12: 8}
def value(kind):
    if kind == 8: return put(word())
    if kind != 9: return f.read(size[kind])
    of, n = get("I"), get("Q")
    return struct.pack("<IQ", of, n) + (b"".join(put(word()) for _ in range(n)) if of == 8 else f.read(n * size[of]))
assert f.read(4) == b"GGUF"; version, tensors, lines = get("I"), get("Q"), get("Q"); info = {}
for _ in range(lines): k = word(); kind = get("I"); info[k] = (kind, value(kind))
all = []
for _ in range(tensors): name, dims = word(), get("I"); all.append((name, struct.pack("<I", dims) + f.read(8 * dims + 4), get("Q")))
even = struct.unpack("<I", info[b"general.alignment"][1])[0] if b"general.alignment" in info else 32
begin = -(-f.tell() // even) * even; end = f.seek(0, 2) - begin
ends = {a[2]: b for a, b in zip(sorted(all, key=lambda t: t[2]), [t[2] for t in sorted(all, key=lambda t: t[2])][1:] + [end])}
kind = info[b"general.architecture"][1][8:]; number = lambda k: struct.unpack("<I", info[k][1])[0] if k in info else 0
count, extra = number(kind + b".block_count"), number(kind + b".nextn_predict_layers"); once = count - extra
info[kind + b".block_count"] = (4, struct.pack("<I", once * times + extra))
for k, (t, v) in info.items():    # a list with something for each layer
    if t == 9 and k.startswith(kind + b".") and struct.unpack("<Q", v[4:12])[0] == count and v[:4] != struct.pack("<I", 8):
        n = len(v[12:]) // count; info[k] = (9, v[:4] + struct.pack("<Q", once * times + extra) + v[12:12 + n * once] * times + v[12 + n * once:])
now = []
for name, shape, at in sorted(all, key=lambda t: t[2]):
    p = name.split(b".")
    if p[0] != b"blk": now.append((name, shape, at)); continue
    n = int(p[1])
    for i in [n + once * t for t in range(times)] if n < once else [n + once * (times - 1)]: now.append((b".".join([b"blk", b"%d" % i] + p[2:]), shape, at))
# As in the small file: first everything of one layer, then the next one
where = lambda t: (1, int(t[0].split(b".")[1])) if t[0].startswith(b"blk.") else (0 if t[2] < min(x[2] for x in all if x[0].startswith(b"blk.")) else 2, 0)
now.sort(key=lambda t: (where(t), t[2])); at = 0; heads = []
for name, shape, old in now: heads.append(put(name) + shape + struct.pack("<Q", at)); at += -(-(ends[old] - old) // even) * even
head = b"GGUF" + struct.pack("<IQQ", version, len(now), len(info)) + b"".join(put(k) + struct.pack("<I", t) + v for k, (t, v) in info.items()) + b"".join(heads)
with open(larger, "wb") as o:
    o.write(head + bytes(-len(head) % even))
    for _, _, old in now: f.seek(begin + old); b = f.read(ends[old] - old); o.write(b + bytes(-len(b) % even))
print(f"{once * times + extra} layers, {(len(head) + at) >> 20} MB")
