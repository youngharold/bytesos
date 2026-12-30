# Calculator
# a calculator with large keys
errors = ("Error", "Too large", "Too small")
deep = 20    # digits after the point that it goes on with

def start():
    return {"n": "0", "exact": "", "first": "", "op": "", "new": True}

def ten(k):
    return int("1" + "0" * k)

# A number is a whole one and how many of its digits are after the point, so nothing is lost
def parse(t):
    a, _, b = t.lstrip("-").partition(".")
    m = int((a or "0") + b)
    return (-m if t.startswith("-") else m), len(b)

def shorter(m, k, keep):
    if k <= keep:
        return m, k
    p = ten(k - keep)
    q = (2 * abs(m) + p) // (2 * p)
    return (-q if m < 0 else q), keep

def write(m, k):
    d = str(abs(m))
    d = "0" * (k + 1 - len(d)) + d
    if k:
        d = (d[:len(d) - k] + "." + d[len(d) - k:]).rstrip("0").rstrip(".")
    return "-" + d if m < 0 else d

def work(a, op, b):
    m, k = parse(a)
    n, l = parse(b)
    if op == "x":
        m, k = m * n, k + l
    elif op == ":":
        if n == 0:
            return "Error"
        p, q = abs(m) * ten(l + deep), abs(n) * ten(k)
        p = (2 * p + q) // (2 * q)
        m, k = (-p if (m < 0) != (n < 0) else p), deep
    else:
        both = max(k, l)
        m, n, k = m * ten(both - k), n * ten(both - l), both
        m = m + n if op == "+" else m - n
    m, k = shorter(m, k, deep)
    return write(m, k)

# On the screen there are ten digits, or twelve before the point
def shown(t):
    if t in errors:
        return t
    m, k = parse(t)
    whole = len(str(abs(m) // ten(k)))
    m, k = shorter(m, k, max(10 - whole, 0))
    if abs(m) >= ten(12 + k):
        return "Too large"
    return "Too small" if m == 0 and parse(t)[0] else write(m, k)

def show(s):
    keys = ["7", "8", "9", ":", "4", "5", "6", "x", "1", "2", "3", "-", "0", ".", "=", "+"]
    above = shown(s["first"]) + " " + s["op"] if s["op"] else ""
    return [title("Calculator"), row(above, ""), big(s["n"]), grid(4, [(k, k) for k in keys]), grid(3, [("C", "C"), ("+/-", "+/-"), ("Del", "Del")])]

def tap(s, id, said):
    if id == "C" or s["n"] in errors:
        s.update(start())
        if id not in "0123456789.":
            return
    if id in "0123456789.":
        if s["new"]:
            s["n"] = "0"
            s["new"] = False
        if id == "." and "." in s["n"] or len(s["n"]) >= 12:
            return
        if id != "." and s["n"] in ("0", "-0"):
            s["n"] = s["n"][:-1]
        s["n"] += id
    elif id == "Del" and s["new"] and s["op"]:    # it takes the sign back
        s["op"], s["first"] = "", ""
    elif id == "Del":
        s["n"] = s["n"][:-1] if len(s["n"].lstrip("-")) > 1 and not s["new"] else "0"
        s["exact"] = ""
        if s["n"] == "-0":
            s["n"] = "0"
    elif id == "+/-":
        if s["new"] and s["op"]:    # it belongs to the number that comes now
            s["n"] = "-0"
            s["new"] = False
        elif s["n"] != "0":
            s["n"] = s["n"][1:] if s["n"].startswith("-") else "-" + s["n"]
            if s["exact"]:
                s["exact"] = s["exact"][1:] if s["exact"].startswith("-") else "-" + s["exact"]
    else:
        x = s["exact"] if s["new"] and s["exact"] else s["n"]
        if s["op"] and not s["new"]:
            x = work(s["first"], s["op"], x)
        s["n"], s["exact"], s["new"] = shown(x), x, True
        s["op"] = "" if id == "=" or s["n"] in errors else id
        s["first"] = x if s["op"] else ""
