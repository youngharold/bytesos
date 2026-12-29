#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-2.0-only
"""make.py TEXT PROGRAM   turn a program from its readable form into the one the kernel reads.

    right words 400            a right it asks for: words LETTERS, time, window WIDE HIGH, mail, post TO,
                               card NUMBER, net
    let W = 400                a name for a number
    text hello "Hello\\n"       constants; `hello` is the address, `hello.length` the length
    memory 4096                how much it needs, constants included
    again:                     a place
        r1 = 5                 r1 = r2          r1 = r2 + r3     r1 = r2 * 10
        r1 = load4 r2 + 8      store4 r2 + 8 = r1        (1, 2, 4 or 8 bytes)
        if r1 < r2 go again    also == != <= > >=, and s< s<= s> s>= with a sign
        go again               call again       back             end
        ask window fill        the answer is in r0
Operators: + - * / % & | ^ << >> s>>. Everything after ; is for people."""
import re, struct, sys

KINDS = {"words": 1, "time": 2, "window": 3, "mail": 4, "post": 5, "card": 6, "net": 7}
ASK = {"words": ["write"], "time": ["now", "rest"], "window": ["fill", "show"], "mail": ["wait"], "post": ["send"],
       "card": ["look", "set", "ring", "offer", "call", "wait", "up", "down"], "net": ["send", "wait"]}
W = {n: i for i, n in enumerate("END SET HIGH COPY + - * / % & | ^ << >> s>> K+ K* K& K| K^ K<< K>> Ks>> load1 load2 load4 load8 "
     "store1 store2 store4 store8 go == != < <= s< s<= call back ask".split())}
OPS = r"(s>>|<<|>>|[-+*/%&|^])"

def fail(n, why): sys.exit(f"line {n}: {why}")

def build(text):
    names, rights, constants, steps, places, later, memory = {}, [], b"", [], {}, [], 0
    def number(x, n):
        if x in names: return names[x]
        try: return int(x, 0)
        except ValueError: fail(n, f"what is {x}?")
    def reg(x, n):
        m = re.fullmatch(r"r(\d+)", x)
        if not m or int(m[1]) > 11: fail(n, f"{x} is no register, there are r0 to r11")
        return int(m[1])
    def small(k, n):
        if not -2**31 <= k < 2**31: fail(n, f"{k} is too large here")
        return k
    def step(what, a=0, b=0, c=0, k=0): steps.append((W[what], a, b, c, k))
    for n, l in enumerate(text.splitlines(), 1):
        l = re.sub(r';(?=(?:[^"]*"[^"]*")*[^"]*$).*', "", l).strip()
        if m := re.match(r"(\w+):\s*", l): places[m[1]] = len(steps); l = l[m.end():]
        if not l: continue
        w = l.split()
        if w[0] == "right":
            if w[1] not in KINDS: fail(n, "no such right")
            rights.append((w[1], [number(x, n) for x in w[2:]]))
        elif w[0] == "let": names[w[1]] = number(w[3], n)
        elif w[0] == "memory": memory = number(w[1], n)
        elif w[0] == "text":
            s = l.split('"', 1)[1].rsplit('"', 1)[0].encode().decode("unicode_escape").encode()
            names[w[1]] = len(constants); names[w[1] + ".length"] = len(s); constants += s + bytes(-len(s) % 8)
        elif l in ("back", "end"): step("back" if l == "back" else "END")
        elif w[0] in ("go", "call"): later.append((len(steps), w[1], n)); step(w[0])
        elif w[0] == "ask":
            at = [i for i, r in enumerate(rights) if r[0] == w[1]]
            if not at or w[2] not in ASK[w[1]]: fail(n, "it did not ask for that right")
            step("ask", b=at[0], c=ASK[w[1]].index(w[2]))
        elif m := re.fullmatch(r"if (\w+) (s?[<>]=?|==|!=) (\w+) go (\w+)", l):
            a, op, b, to = reg(m[1], n), m[2], reg(m[3], n), m[4]
            if ">" in op: a, b, op = b, a, op.replace(">", "<")
            later.append((len(steps), to, n)); step(op, a, b)
        elif m := re.fullmatch(r"store([1248]) (\w+)(?: \+ (\S+))? = (\w+)", l):
            step("store" + m[1], reg(m[4], n), reg(m[2], n), k=small(number(m[3] or "0", n), n))
        elif m := re.fullmatch(r"(\w+) = load([1248]) (\w+)(?: \+ (\S+))?", l):
            step("load" + m[2], reg(m[1], n), reg(m[3], n), k=small(number(m[4] or "0", n), n))
        elif m := re.fullmatch(r"(\w+) = (r\d+) " + OPS + r" (\S+)", l):
            a, b, op, c = reg(m[1], n), reg(m[2], n), m[3], m[4]
            if re.fullmatch(r"r\d+", c): step(op, a, b, reg(c, n))
            else:
                k = small(number(c, n), n)
                if op == "-": op, k = "+", small(-k, n)
                if "K" + op not in W: fail(n, f"{op} needs a register")
                step("K" + op, a, b, k=k)
        elif m := re.fullmatch(r"(\w+) = (\S+)", l):
            a = reg(m[1], n)
            if re.fullmatch(r"r\d+", m[2]): step("COPY", a, reg(m[2], n))
            else:
                k = number(m[2], n) & 2**64 - 1; low = (k & 0xffffffff) - (k >> 31 & 1) * 2**32
                step("SET", a, k=low)
                if k != low & 2**64 - 1: step("HIGH", a, k=(k >> 32) - (k >> 63) * 2**32)
        else: fail(n, f"I do not understand: {l}")
    for i, to, n in later:
        if to not in places: fail(n, f"there is no place {to}")
        steps[i] = steps[i][:4] + (places[to],)
    out = struct.pack("<6I", 0x31505942, len(rights), len(constants), len(steps), max(memory, len(constants)), 0)
    for kind, x in rights: out += struct.pack("<4I", KINDS[kind], *(x + [0, 0, 0])[:3])
    return out + constants + b"".join(struct.pack("<4Bi", *s) for s in steps)

if __name__ == "__main__":
    if len(sys.argv) != 3: sys.exit(__doc__)
    p = build(open(sys.argv[1]).read()); open(sys.argv[2], "wb").write(p); print(f"{sys.argv[2]}: {len(p)} bytes")
