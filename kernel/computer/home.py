# SPDX-License-Identifier: GPL-2.0-only
# home.py SOCKET WHAT...   the other end of the cable, for tests: it knows IPv6 by itself, so
# that a mistake in ../programs/talk.txt does not find the same mistake here. QEMU gives and
# takes packets through the socket, each with its length before it (4 bytes).
#   ping=N    N echoes of all lengths, 8 on their way at once, each must come back as it was
#   quiet=N   nothing for N seconds: the computer should sleep
#   odd       packets that must not be answered, and the kernel must live on
#   send=N    a file of N pieces of 1024 bytes, 8 at once, sent again until all have arrived
import random, select, socket, struct, sys, time

ME, HERE = b"\x02\0\0\0\0\x01", bytes.fromhex("fe80000000000000") + bytes.fromhex("00000000000000aa")
def total(b): return sum(struct.unpack(f">{(len(b) + 1) // 2}H", b + b"\0" * (len(b) % 2)))
def check(a, b, kind, body):
    n = total(a + b + struct.pack(">II", len(body), kind) + body)
    while n >> 16: n = (n & 0xffff) + (n >> 16)
    return ~n & 0xffff
def packet(kind, body, to, card, at, limit=255, a=HERE):
    s = check(a, to, kind, body) or 0xffff
    body = body[:at] + struct.pack(">H", s) + body[at + 2:]
    return card + ME + b"\x86\xdd" + struct.pack(">IHBB", 6 << 28, len(body), kind, limit) + a + to + body

class Cable:
    def __init__(self, path):
        l = socket.socket(socket.AF_UNIX); l.bind(path); l.listen(1); l.settimeout(20); self.s = l.accept()[0]; self.rest = b""; self.wrong = self.sent = self.got = 0
    def send(self, p): self.s.sendall(struct.pack(">I", len(p)) + p); self.sent += 1
    def get(self, until):                       # the next one for us, taken apart: kind, body, from, card
        while True:
            while len(self.rest) < 4 or len(self.rest) < 4 + struct.unpack(">I", self.rest[:4])[0]:
                if not select.select([self.s], [], [], max(0, until - time.time()))[0]: return None
                more = self.s.recv(1 << 16)
                if not more: sys.exit("the computer is gone")
                self.rest += more
            n = 4 + struct.unpack(">I", self.rest[:4])[0]; p, self.rest = self.rest[4:n], self.rest[n:]
            if p[:6] != ME: continue            # the firmware asks around when it starts
            self.got += 1; length, kind, limit = struct.unpack(">HBB", p[18:22]); body = p[54:54 + length]
            if p[12:14] != b"\x86\xdd" or p[14] != 0x60 or limit != 255 or p[38:54] != HERE or len(body) != length or check(p[22:38], HERE, kind, body): self.wrong += 1; continue
            return kind, body, p[22:38], p[6:12]

c = Cable(sys.argv[1]); us = card = None; bad = 0; begin = time.time()
def say(*a): print("home:", *a, flush=True)
def fail(*a): global bad; bad = 1; say("WRONG:", *a)
want = bytes.fromhex("fe80000000000000505400fffe123457")          # made from 52:54:00:12:34:57, see run.sh
while not us:                                   # "who has this address?"
    if time.time() > begin + 40: sys.exit("home: WRONG: nobody is there")
    c.send(packet(58, b"\x87\0\0\0\0\0\0\0" + want + b"\x01\x01" + ME, bytes.fromhex("ff0200000000000000000001ff123457"), b"\x33\x33\xff\x12\x34\x57", 2))
    a = c.get(time.time() + 0.2)
    if a and a[0] == 58 and a[1][:1] == b"\x88" and a[1][8:24] == want:
        us, card = a[2], a[1][26:32]
        if a[1][4] != 0x60 or a[1][24:26] != b"\x02\x01" or card != a[3] or us != want: fail("a strange answer", a)
say("it is there")

def window(n, make, is_it, again=0.25):         # n numbered ones, 8 at once. Returns how many had to be sent again
    done, first, open_, repeat = 0, 0, {}, 0; r = {}
    while first < n:
        while done < n and done < first + 8: c.send(make(done)); open_[done] = time.time(); done += 1
        a = c.get(time.time() + again)
        k = is_it(a) if a else None
        if k is not None and k in open_: del open_[k]
        while first < done and first not in open_: first += 1
        for k, t in open_.items():
            if time.time() > t + again: c.send(make(k)); open_[k] = time.time(); repeat += 1
        if time.time() > begin + 100: sys.exit("home: WRONG: it takes too long")
    return repeat

for what in sys.argv[2:]:
    what, _, n = what.partition("="); n = int(n or 0); t = time.time()
    if what == "ping":
        data = random.Random(1).randbytes(4000); body = lambda k: struct.pack(">I", k) + data[k % 997:k % 997 + k * 7 % 1449]
        def back(a):
            if a[0] != 58 or a[1][:2] != b"\x81\0": return None
            k = struct.unpack(">I", a[1][8:12])[0] if len(a[1]) >= 12 else -1
            if not 0 <= k < n or a[1][4:] != struct.pack(">HH", 7, k & 0xffff) + body(k): fail("an echo that nobody has sent", k); return None
            return k
        r = window(n, lambda k: packet(58, b"\x80\0\0\0" + struct.pack(">HH", 7, k & 0xffff) + body(k), us, card, 2), back)
        say(f"{n} echoes came back as they were, {r} asked for again, {(time.time() - t) / n * 1e6:.0f} us each")
    if what == "quiet": time.sleep(n); say(f"{n} seconds of nothing")
    if what == "odd":
        ok = packet(58, b"\x80\0\0\0\0\1\0\1abcd", us, card, 2); more = random.Random(2)
        odd = [ok[:-1] + b"x", ok[:20] + b"\x3b" + ok[21:], ok[:14] + b"\x40" + ok[15:], ok[:18] + b"\xff\xff" + ok[20:], ok[:18] + b"\0\0" + ok[20:], ok[:12] + b"\x08\0" + ok[14:],
               ok[:40], ok[:14], packet(58, b"\x80\0\0\0\0\1\0\1abcd", HERE, card, 2), packet(58, b"\x82\0\0\0\0\1\0\1abcd", us, card, 2),
               packet(17, struct.pack(">HHHH", 9, 7007, 24, 0) + b"\0" * 15, us, card, 6), packet(17, struct.pack(">HHHH", 9, 7007, 40, 0) + struct.pack("<4I", 5, 0, 9, 99) + b"\0" * 16, us, card, 6),
               packet(17, struct.pack(">HHHH", 9, 7008, 40, 0) + struct.pack("<4I", 5, 0, 9, 16) + b"\0" * 16, us, card, 6), packet(58, b"\x87\0\0\0\0\0\0\0" + us + b"\x01\x01" + ME, us, card, 2, 64)]
        for i in range(2000): b = bytearray(ok + bytes(60)); b[more.randrange(12, 58)] ^= 1 << more.randrange(8); odd.append(bytes(b[:more.randrange(14, len(b))]))
        for i in range(2000): odd.append(card + ME + b"\x86\xdd\x60" + more.randbytes(more.randrange(0, 1499)))
        for i, p in enumerate(odd):
            c.send(p)
            if i % 8 == 7 and (a := c.get(time.time() + 0.002)) and not (a[0] == 58 and a[1][8:12] == b"abcd"): fail("it answered", i, a)
        while a := c.get(time.time() + 0.3):    # what a turned bit does not touch may be answered, if the sum is right
            if not (a[0] == 58 and a[1][8:12] == b"abcd"): fail("it answered", a)
        say(f"{len(odd)} odd packets")
    if what == "send":
        data = random.Random(3).randbytes(n * 1024); mark = more = int(time.time()) & 0xffffffff; h, w, r, last = 0, 0, 0, None
        for x in struct.unpack(f"<{n * 128}Q", data): h = (h ^ x) * 0x9e3779b97f4a7c15 & 2**64 - 1; h ^= h >> 29
        made = lambda k: packet(17, struct.pack(">HHHH", 9, 7007, 1048, 0) + struct.pack("<4I", mark, k, n, 1024) + data[k * 1024:k * 1024 + 1024], us, card, 6)
        ahead = 0
        while w < n:
            while ahead < min(n, w + 8): c.send(made(ahead)); ahead += 1
            a = c.get(time.time() + 0.05)
            if not a: r += ahead - w; ahead = w     # nothing for a while: again from the one that it wants
            elif a[0] == 17 and a[1][:4] == struct.pack(">HH", 7007, 9) and len(a[1]) == 24:
                m, k, s = struct.unpack("<IIQ", a[1][8:]);
                if m == mark and w < k <= n: w = k; last = s; ahead = max(ahead, w)
            if time.time() > begin + 100: sys.exit(f"home: WRONG: it takes too long, {w} of {n}")
        if last != h: fail("the sum is", hex(last), "and not", hex(h))
        say(f"{n} pieces arrived whole, {r} sent again, in {time.time() - t:.1f} s")
if c.wrong: fail(c.wrong, "packets were wrong in themselves")
say("done" if not bad else "SOMETHING IS WRONG"); sys.exit(bad)
